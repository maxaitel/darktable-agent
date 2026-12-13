#include "position.inc"

// Work on a private copy until all dependent values have been checked.
// Pure measurements never touch history, even on a disabled instance.
static gboolean _module_action(JsonObject *p, JsonBuilder *b, gchar **err)
{
  dt_iop_module_t *m = _find_module(p,err);
  if(!m || !_require_applicable(m, err)) return FALSE;
  const char *action = json_object_get_string_member_with_default(p,"action","");
  JsonObject *args = _obj(p,"options");
  if(!args || !*action || !strcmp(action,"assets") || !strcmp(action,"validate"))
  {
    *err = _ERR(API_E_PARAMS,"action","choose an action and options from module_get");
    return FALSE;
  }
  g_autofree void *proposed = g_malloc(m->params_size);
  memcpy(proposed,m->params,m->params_size);
  _pipe_sync(_cur);
  if(!strcmp(m->op,"agx") && !strcmp(action,"read_exposure"))
  {
    // The desktop exposure proxy reads the window's develop object.
    // Use the same preference in the current headless session.
    dt_iop_module_t *exp=NULL;
    const int wanted=json_object_get_int_member_with_default(args,"instance",-1);
    for(GList *l=m->dev->iop;l;l=l->next)
    {
      dt_iop_module_t *candidate=l->data;
      if(strcmp(candidate->op,"exposure") || !candidate->enabled || candidate->iop_order==INT_MAX
         || (wanted>=0 && candidate->multi_priority!=wanted)) continue;
      if(!exp) exp=candidate;
      if(candidate->blend_params->mask_mode<=DEVELOP_MASK_ENABLED) { exp=candidate; break; }
    }
    float ev=0;
    if(exp)
    {
      g_autoptr(JsonBuilder) meter=json_builder_new();
      json_builder_begin_object(meter);
      if(!_plugin_call(exp,"effective",exp->params,args,meter,err)) return FALSE;
      json_builder_end_object(meter);
      g_autoptr(JsonNode) result=json_builder_get_root(meter);
      ev=json_object_get_double_member(json_node_get_object(result),"effective_ev");
      _key_int(b,"exposure_instance",exp->multi_priority);
    }
    else if(wanted>=0) { *err=g_strdup("no enabled exposure with that instance"); return FALSE; }
    else _key_str(b,"warning","no active exposure, using zero EV");
    _key_float(b,"effective_ev",ev);
    json_object_set_double_member(args,"effective_ev",ev);
  }
  if(!strcmp(m->op,"colormapping") && (!strcmp(action,"source") || !strcmp(action,"transfer")))
  {
    // Only the destination's proposed settings change. Reuse a loaded
    // reference or release its temporary session immediately after metering.
    const dt_imgid_t id=json_object_get_int_member_with_default(args,"source",m->dev->image_storage.id);
    const int instance=json_object_get_int_member_with_default(args,"instance",id==m->dev->image_storage.id ? m->multi_priority:0);
    if(!_image_exists(id)) { *err=g_strdup("unknown reference image"); return FALSE; }
    _session_t *ref=_session_find(id);
    const gboolean temporary=!ref;
    if(!ref && !(ref=_session_load(id,err))) return FALSE;
    dt_iop_module_t *src=dt_iop_get_module_by_op_priority(ref->dev->iop,m->op,instance);
    const gboolean ok=src && _plugin_call(src,"acquire_source",proposed,args,b,err);
    if(!src) *err=g_strdup("unknown reference colormapping instance");
    if(temporary) _session_close(ref);
    if(!ok) return FALSE;
    _key_int(b,"source_imgid",id);
    action=!strcmp(action,"transfer") ? "target":"stats";
  }
  if((!strcmp(m->op,"graduatednd") && !strcmp(action,"line"))
     || (!strcmp(m->op,"vignette") && !strcmp(action,"center")))
  {
    if(!_position_action(m,proposed,args,b,err)) return FALSE;
  }
  else if(!_plugin_call(m,action,proposed,args,b,err)) return FALSE;
  if(!strcmp(action,"download") && !strcmp(m->op,"spektrafilm"))
    for(GList *l=_sessions;l;l=l->next)
    {
      // Pack installation does not affect the cache key. Invalidate the
      // previously cached passthrough for all open edits.
      _session_t *s=l->data;
      if(s->pipe.nodes) dt_dev_pixelpipe_cache_flush(&s->pipe);
    }
  const gboolean change = memcmp(proposed,m->params,m->params_size) != 0;
  _key_bool(b,"applied",change);
  if(change)
  {
    dt_iop_module_t result = *m;
    result.params = proposed;
    if(m->so->have_introspection)
    {
      JsonNode *summary = _changed_settings(&result,m->params);
      json_builder_set_member_name(b,"changed");
      json_builder_add_value(b,json_node_copy(json_object_get_member(json_node_get_object(summary),"changed")));
      json_node_unref(summary);
    }
    memcpy(m->params,proposed,m->params_size);
    _record(m,TRUE);
  }
  return TRUE;
}
