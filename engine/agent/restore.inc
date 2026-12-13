// The optional neural restore plugin contains the native patch renderer
// and DNG / TIFF writers. Load only on demand, without creating its panel.
static gboolean _restore(JsonObject *p,JsonBuilder *b,gchar **err)
{
#ifndef HAVE_AI
  *err=g_strdup("rebuild with DT_AI=1 for neural restore");
  return FALSE;
#else
  typedef gboolean (*run_t)(dt_imgid_t,JsonObject *,JsonBuilder *,const dt_colorspaces_color_profile_t *,gchar **);
  const dt_colorspaces_color_profile_t *profile=NULL;
  if(json_object_has_member(p,"profile"))
  {
    profile=_profile_arg(_cur,json_object_get_member(p,"profile"),DT_PROFILE_DIRECTION_OUT);
    if(!profile) { *err=g_strdup("unknown output profile. See asset_list operation=colorout"); return FALSE; }
  }
  char base[PATH_MAX]={0};
  dt_loc_get_plugindir(base,sizeof(base));
  g_autofree char *file=g_build_filename(base,"plugins","lighttable",SHARED_MODULE_PREFIX "neural_restore" SHARED_MODULE_SUFFIX,NULL);
  GModule *lib=g_module_open(file,G_MODULE_BIND_LOCAL);
  run_t run=NULL;
  if(!lib || !g_module_symbol(lib,"dt_agent_restore",(gpointer *)&run))
  {
    *err=g_strdup_printf("could not load neural restore: %s",g_module_error());
    if(lib) g_module_close(lib);
    return FALSE;
  }
  _save_session(_cur);
  GList *override=NULL;
  const char *keys[]={"preserve_gamut","input_size","mark"};
  const char *settings[]={"preserve_wide_gamut","preview_export_size","mark_output"};
  for(size_t i=0;i<G_N_ELEMENTS(keys);i++)
  {
    JsonNode *v=json_object_get_member(p,keys[i]);
    if(!v) continue;
    g_autofree char *conf=g_strconcat("plugins/lighttable/neural_restore/",settings[i],NULL);
    g_autofree char *value=json_to_string(v,FALSE);
    _conf_override(&override,conf,value);
  }
  const gint64 start=g_get_monotonic_time();
  const gboolean ok=run(_cur->dev->image_storage.id,p,b,profile,err);
  _key_int(b,"ms",(g_get_monotonic_time()-start)/1000);
  _conf_restore(override);
  g_module_close(lib);
  return ok;
#endif
}
