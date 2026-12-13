#include "warp.inc"

// The editing canvas follows liquify's own distort_paths_raw_to_piece:
// transform every handle through the pipeline except the warp being edited.
static gboolean _warp_space(dt_iop_module_t *m, dt_agent_warp_t *node, gboolean inverse)
{
  float *xy = &node->xy[0][0];
  const int n = node->segment == 3 ? 5 : 3;
  return _full_transform(_cur,inverse,m->iop_order,
                        inverse ? DT_DEV_TRANSFORM_DIR_FORW_EXCL : DT_DEV_TRANSFORM_DIR_BACK_EXCL,xy,n)
      && _full_transform(_cur,inverse,m->iop_order,
                        inverse ? DT_DEV_TRANSFORM_DIR_BACK_EXCL : DT_DEV_TRANSFORM_DIR_FORW_EXCL,xy,n);
}

static const char *const _segments[] = { "move","line","curve",NULL };
static const char *const _modes[] = { "linear","grow","shrink",NULL };
static const char *const _handles[] = { "cusp","smooth","symmetrical","autosmooth",NULL };
static const char *const _tips[] = { "center","strength","radius","ctrl1","ctrl2" };

static gboolean _read_warp(JsonObject *o, dt_agent_warp_t *w, const float bound)
{
  w->segment = 1 + _choice(json_object_get_string_member_with_default(o,"segment","move"),_segments);
  w->mode = _choice(json_object_get_string_member_with_default(o,"mode","linear"),_modes);
  w->node_type = _choice(json_object_get_string_member_with_default(o,"handle","cusp"),_handles);
  w->falloff[0] = .5f;
  w->falloff[1] = .75f;
  if(w->segment < 1 || w->mode < 0 || w->node_type < 0) return FALSE;
  if(json_object_has_member(o,"falloff") && (!_read_vector(_arr(o,"falloff"),w->falloff,2,0,1)
                                           || w->falloff[0] > w->falloff[1])) return FALSE;
  if(w->segment != 3 && (json_object_has_member(o,"ctrl1") || json_object_has_member(o,"ctrl2"))) return FALSE;
  for(int k = 0; k < (w->segment == 3 ? 5 : 3); k++)
    if(!_read_vector(_arr(o,_tips[k]),w->xy[k],2,-bound,bound)) return FALSE;
  return TRUE;
}

static gboolean _liquify(JsonObject *params, JsonBuilder *b, gchar **err, gboolean write)
{
  const int instance = json_object_get_int_member_with_default(params,"instance",0);
  dt_iop_module_t *m = dt_iop_get_module_by_op_priority(_cur->dev->iop,"liquify",instance);
  int (*exchange)(dt_iop_module_t *,dt_agent_warp_t *,int) = NULL;
  if(!m || !g_module_symbol(m->so->module, "dt_agent_liquify", (gpointer *)&exchange))
  {
    *err = _ERR(API_E_UNAVAILABLE,"instance","liquify instance or native adapter unavailable");
    return FALSE;
  }
  const char *space = json_object_get_string_member_with_default(params,"space","pixels");
  const gboolean raw = !strcmp(space,"rawpixels");
  if(!raw && strcmp(space, "pixels"))
  {
    *err = _ERR(API_E_PARAMS,"space","use pixels or rawpixels");
    return FALSE;
  }
  _pipe_sync(_cur);
  const int bound = 4 * MAX(_cur->pipe.iwidth,_cur->pipe.iheight);
  dt_agent_warp_t data[100] = { 0 };
  if(write)
  {
    JsonArray *nodes = _arr(params,"nodes");
    const int count = nodes ? json_array_get_length(nodes) : -1;
    if(count < 0 || count > G_N_ELEMENTS(data))
    {
      *err = _ERR(API_E_PARAMS,"nodes","liquify needs an array of up to 100 nodes");
      return FALSE;
    }
    gboolean used[100] = { FALSE };
    for(int i = 0; i < count; i++)
    {
      JsonNode *n = json_array_get_element(nodes,i);
      JsonObject *o = JSON_NODE_HOLDS_OBJECT(n) ? json_node_get_object(n) : NULL;
      if(!o || !_check_keys(o,"id segment mode handle center strength radius ctrl1 ctrl2 falloff",err)
         || !_read_warp(o,data+i,bound) || (!raw && !_warp_space(m,data+i,TRUE)))
      {
        if(!*err) *err = _ERRF(API_E_PARAMS,"nodes","node %d requires center, strength, radius and curve controls as [x,y] endpoints",i);
        return FALSE;
      }
      const int id = json_object_get_int_member_with_default(o,"id",-1);
      if(id >= 100 || id < -1 || (id >= 0 && used[id]))
      {
        *err = _ERR(API_E_PARAMS,"nodes","node ids must be unique and in 0..99");
        return FALSE;
      }
      if(id >= 0) used[id] = TRUE;
      data[i].id = id < count ? id : -1;
    }
    // Native slots are dense. Keep every id still in range. Only an
    // insertion or deletion can require filling a gap.
    int next = 0;
    for(int i = 0; i < count; i++)
      if(data[i].id < 0)
      {
        while(next < count && used[next]) next++;
        data[i].id = next++;
      }
    if(exchange(m,data,count) < 0)
    {
      *err = _ERR(API_E_PARAMS,"nodes","start each path with move. Use distinct centers and a radius of at least one raw pixel");
      return FALSE;
    }
    _record(m, TRUE);
    _pipe_sync(_cur);
  }
  const int count = exchange(m,data,-1);
  if(count < 0)
  {
    *err = _ERR(API_E_FAILED,"nodes","invalid links in liquify history");
    return FALSE;
  }
  _key_int(b,"instance",instance);
  _key_str(b,"space",space);
  _key_bool(b,"enabled",m->enabled);
  json_builder_set_member_name(b,"nodes");
  json_builder_begin_array(b);
  for(int i = 0; i < count; i++)
  {
    dt_agent_warp_t *w = data+i;
    if(w->segment < 1 || w->segment > 3 || w->mode < 0 || w->mode > 2 || w->node_type < 0 || w->node_type > 3
       || (!raw && !_warp_space(m,w,FALSE)))
    {
      *err = _ERR(API_E_FAILED,"nodes","invalid node or failed transformation");
      return FALSE;
    }
    json_builder_begin_object(b);
    _key_int(b,"id",w->id);
    _key_str(b,"segment",_segments[w->segment-1]);
    _key_str(b,"mode",_modes[w->mode]);
    _key_str(b,"handle",_handles[w->node_type]);
    _add_xy(b,"falloff",w->falloff);
    for(int k = 0; k < (w->segment == 3 ? 5 : 3); k++) _add_xy(b,_tips[k],w->xy[k]);
    json_builder_end_object(b);
  }
  json_builder_end_array(b);
  return TRUE;
}
static gboolean _liquify_get(JsonObject *p, JsonBuilder *b, gchar **err) { return _liquify(p,b,err,FALSE); }
static gboolean _liquify_set(JsonObject *p, JsonBuilder *b, gchar **err) { return _liquify(p,b,err,TRUE); }
