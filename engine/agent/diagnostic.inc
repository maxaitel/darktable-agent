// Display requests never record edits. The previous diagnostic state
// and histogram profile are restored even on a failed render.
static const dt_colorspaces_color_profile_t *_scope_profile(JsonObject *p);
static dt_dev_pixelpipe_iop_t *_piece_in(dt_dev_pixelpipe_t *pipe, const dt_iop_module_t *m);

static gboolean _diagnostic_number(JsonObject *o,const char *name,float lo,float hi)
{
  JsonNode *v=json_object_get_member(o,name);
  return !v || _in_range(v,lo,hi);
}

static gboolean _with_display(JsonObject *p,JsonBuilder *b,gchar **err,_agent_render_fn render)
{
  if(!p || !json_object_has_member(p,"diagnostic")) return _with_proof(p,b,err,render);
  JsonObject *q=_obj(p,"diagnostic");
  if(!_cur || !q || json_object_has_member(p,"show_mask"))
  {
    *err=_ERR(API_E_PARAMS,"diagnostic","use {operation,instance,view} without show_mask");
    return FALSE;
  }
  dt_iop_module_t *m=_find_module(q,err);
  if(!m) return FALSE;
  const _display_t *spec=_display_spec(m->op);
  const char *view=json_object_get_string_member_with_default(q,"view","");
  const int mode=spec ? _word_index(spec->views,view) : -1;
  if(!spec || mode<0)
  {
    *err=_ERRF(API_E_PARAMS,"diagnostic","%s views: %s",m->op,spec ? spec->views : "none");
    return FALSE;
  }
  g_autofree gchar *keys=g_strconcat("operation instance view ",spec->options,NULL);
  if(!_check_keys(q,keys,err)) return FALSE;
  dt_develop_t *dev=_cur->dev;
  dt_colorspaces_t *cp=darktable.color_profiles;
  const int hist_type=cp->histogram_type;
  gchar filename[sizeof(cp->histogram_filename)];
  memcpy(filename,cp->histogram_filename,sizeof(filename));
  const __typeof__(dev->overexposed) before=dev->overexposed;
  const __typeof__(dev->rawoverexposed) raw=dev->rawoverexposed;
  dt_agent_probe_t probe={.module=m,.view=view,.mode=mode+1,.stage=-1};
  _pipe_sync(_cur);
  const gboolean over=!strcmp(m->op,"overexposed");
  const gboolean sensor=!strcmp(m->op,"rawoverexposed");
  if(!_applicable(m))
  {
    *err=g_strdup_printf("%s is unavailable for this input",m->op); return FALSE;
  }
  if(!strcmp(m->op,"zonesystem"))
  {
    int size=CLAMP((int)_param(m,"size"),2,24);
    if(!_diagnostic_number(q,"zone",0,size-2))
    {
      *err=g_strdup(spec->help); return FALSE;
    }
    probe.args[0]=json_object_get_int_member_with_default(q,"zone",-1);
  }
  if(!strcmp(m->op,"retouch"))
  {
    const int scale=json_object_get_int_member_with_default(q,"scale",(int)_param(m,"curr_scale"));
    const int max_scale=_rt_num_scales(m)+1;
    if(scale<0 || scale>max_scale || (mode==0 && scale==0))
    {
      *err=_ERRF(API_E_PARAMS,"scale","choose a wavelet scale up to %d (residual)",max_scale);
      return FALSE;
    }
    probe.args[0]=scale;
    probe.args[6]=json_object_get_boolean_member_with_default(q,"suppress",FALSE);
    JsonNode *levels=json_object_get_member(q,"levels");
    if(levels)
    {
      if(json_node_get_value_type(levels)==G_TYPE_STRING && !strcmp(json_node_get_string(levels),"auto"))
        probe.args[1]=1;
      else if(_read_vector(_arr(q,"levels"),probe.args+2,3,-3,3) && probe.args[2]<probe.args[3] && probe.args[3]<probe.args[4])
        probe.args[5]=1;
      else { *err=g_strdup(spec->help); return FALSE; }
    }
  }
  if(over)
  {
    const dt_colorspaces_color_profile_t *prof=_scope_profile(q);
    const int color=_word_index("blackwhite redblue purplegreen",
                         json_object_get_string_member_with_default(q,"color","redblue"));
    if(color<0 || !_diagnostic_number(q,"lower",-32,-4) || !_diagnostic_number(q,"upper",0,100)
       || !prof || !prof->profile || cmsGetColorSpace(prof->profile)!=cmsSigRgbData)
    {
      *err=g_strdup(spec->help);
      return FALSE;
    }
    cp->histogram_type=prof->type;
    g_strlcpy(cp->histogram_filename,prof->filename,sizeof(cp->histogram_filename));
    dev->overexposed.enabled=TRUE;
    dev->overexposed.colorscheme=color;
    dev->overexposed.mode=mode;
    dev->overexposed.lower=json_object_get_double_member_with_default(q,"lower",-12.69);
    dev->overexposed.upper=json_object_get_double_member_with_default(q,"upper",99.99);
  }
  else if(sensor)
  {
    const int color=_word_index("red green blue black",json_object_get_string_member_with_default(q,"color","red"));
    const dt_image_t *im=&dev->image_storage;
    if(im->buf_dsc.datatype!=TYPE_UINT16 || !im->buf_dsc.filters || (im->flags & DT_IMAGE_4BAYER))
    {
      *err=g_strdup("RAW clipping needs supported 16-bit mosaic data");
      return FALSE;
    }
    if(color<0 || !_diagnostic_number(q,"threshold",0,2))
    {
      *err=g_strdup(spec->help);
      return FALSE;
    }
    dev->rawoverexposed.enabled=TRUE;
    dev->rawoverexposed.colorscheme=color;
    dev->rawoverexposed.mode=mode;
    dev->rawoverexposed.threshold=json_object_get_double_member_with_default(q,"threshold",1);
  }
  _cur->pipe.agent=&probe;
  _pipe_rebuild(_cur);
  gboolean ok=_with_proof(p,b,err,render);
  _cur->pipe.agent=NULL;
  dev->overexposed=before;
  dev->rawoverexposed=raw;
  cp->histogram_type=hist_type;
  memcpy(cp->histogram_filename,filename,sizeof(filename));
  _pipe_rebuild(_cur);
  if(ok && !probe.seen)
  {
    *err=_ERRF(API_E_PARAMS,"diagnostic","'%s' is unavailable for this image or %s settings",view,m->op);
    ok=FALSE;
  }
  if(ok)
  {
    json_builder_set_member_name(b,"diagnostic");
    json_builder_begin_object(b);
    _add_instance(b,m);
    _key_str(b,"view",view);
    if(!strcmp(m->op,"retouch"))
    {
      _key_int(b,"first_visible_scale",probe.count);
      _key_int(b,"max_scale",probe.secondary);
      _key_int(b,"scale",probe.args[0]);
      _key_vector(b,"levels",probe.args+2,3);
    }
    if(!strcmp(m->op,"zonesystem")) _key_int(b,"zone_pixels",probe.count);
    if(!strcmp(m->op,"denoiseprofile")) { _key_vector(b,"variance",probe.args,3); _key_int(b,"samples",probe.count); }
    if(!strcmp(m->op,"hotpixels")) _key_int(b,"fixed",probe.count);
    if(!strcmp(m->op,"highlights") && !strcmp(view,"detect")) _key_bool(b,"clipped",probe.count!=0);
    if(over || sensor)
    {
      _key_int(b,"upper_pixels",probe.count);
      if(over) _key_int(b,"lower_pixels",probe.secondary);
    }
    json_builder_end_object(b);
  }
  dt_free_align(probe.pixels);
  return ok;
}

static gboolean _arm_display(dt_dev_pixelpipe_t *pipe)
{
  dt_agent_probe_t *probe=pipe->agent;
  if(!probe || !probe->view) return TRUE;
  dt_dev_pixelpipe_iop_t *piece=_piece_in(pipe,probe->module);
  if(!piece) return FALSE;
  piece->enabled=TRUE;
  piece->process_cl_ready=FALSE;
  piece->process_tiling_ready=FALSE;
  return TRUE;
}
