// The worker never fetches data during discovery, opening an image or
// rendering. Only an explicit remote query or download reaches the network.
#ifdef HAVE_AI
static gboolean _model_ready(const dt_ai_model_t *m)
{
  return m && (m->status==DT_AI_MODEL_DOWNLOADED || m->status==DT_AI_MODEL_UPDATE_AVAILABLE);
}

static void _model_list(JsonBuilder *b)
{
  const char *const states[]={"missing","downloading","installed","update_available","update_required","error"};
  json_builder_set_member_name(b,"models");
  json_builder_begin_array(b);
  const int count=dt_ai_models_get_count();
  for(int i=0;i<count;i++)
  {
    dt_ai_model_t *m=dt_ai_models_get_by_index(i);
    if(!m) continue;
    g_autofree char *active=dt_ai_models_get_active_for_task(m->task);
    json_builder_begin_object(b);
    _key_str(b,"id",m->id);
    _key_str(b,"name",m->name);
    _key_str(b,"task",m->task);
    _key_str(b,"version",m->version);
    _key_str(b,"status",(unsigned)m->status<G_N_ELEMENTS(states)?states[m->status]:"unknown");
    _key_bool(b,"active",_model_ready(m) && !g_strcmp0(active,m->id));
    _key_bool(b,"default",m->is_default);
    _key_bool(b,"local",m->from_file);
    json_builder_end_object(b);
    dt_ai_model_free(m);
  }
  json_builder_end_array(b);
}

#ifdef HAVE_AI_DOWNLOAD
static gboolean _model_remote(const char *id,gboolean list,JsonBuilder *b,gchar **err)
{
  dt_ai_model_t *known=id?dt_ai_models_get_by_id(id):NULL;
  const gboolean builtin=known && known->from_catalog;
  const gboolean local=known && known->from_file;
  dt_ai_model_free(known);
  if(local) { *err=g_strdup("use a local .dtmodel to replace a locally installed model"); return FALSE; }
  if(!list && builtin)
  {
    *err=dt_ai_models_download_sync(id,NULL,NULL,NULL);
    return !*err;
  }
  GList *entries=dt_ai_models_fetch_repository_list(dt_ai_models_official_repository(),err);
  if(*err) return FALSE;
  if(list)
  {
    json_builder_set_member_name(b,"additional");
    json_builder_begin_array(b);
    for(GList *l=entries;l;l=l->next)
    {
      dt_ai_repo_model_t *entry=l->data;
      json_builder_begin_object(b);
      _key_str(b,"id",entry->id);
      _key_str(b,"task",entry->task);
      _key_str(b,"name",entry->name);
      _key_str(b,"version",entry->version);
      _key_str(b,"license",entry->license);
      _key_int(b,"bytes",entry->size);
      json_builder_end_object(b);
    }
    json_builder_end_array(b);
  }
  else
  {
    const dt_ai_repo_model_t *hit=NULL;
    for(GList *l=entries;l;l=l->next)
      if(!g_strcmp0(((dt_ai_repo_model_t *)l->data)->id,id)) hit=l->data;
    *err=hit?dt_ai_models_install_from_repository(hit,NULL,NULL,NULL):g_strdup("unknown model ID. See models remote=true");
  }
  dt_ai_repo_model_list_free(entries);
  return !*err;
}
#endif
#endif

static gboolean _models(JsonObject *p,JsonBuilder *b,gchar **err)
{
  const char *download=json_object_get_string_member_with_default(p,"download",NULL);
  const char *path=json_object_get_string_member_with_default(p,"path",NULL);
  const char *activate=json_object_get_string_member_with_default(p,"activate",NULL);
  const char *remove=json_object_get_string_member_with_default(p,"remove",NULL);
  const gboolean remote=json_object_get_boolean_member_with_default(p,"remote",FALSE);
  const int mutations=!!download+!!path+!!activate+!!remove;
  if(mutations+!!remote>1)
  { *err=g_strdup("choose one of download, path, activate, remove or remote"); return FALSE; }
#ifndef HAVE_AI
  if(mutations || remote)
  { *err=g_strdup("this worker lacks ONNX Runtime. Rebuild with DT_AI=1"); return FALSE; }
  _key_bool(b,"available",FALSE);
  _key_str(b,"install","make install DT_AI=1");
#else
  if(!dt_ai_registry_is_enabled() || !g_getenv("DT_AGENT_DATA_DIR")
     || g_strcmp0(g_getenv("DT_AGENT_DATA_DIR"),g_get_user_data_dir()))
  { *err=g_strdup("no private model directory or AI disabled"); return FALSE; }
  _key_bool(b,"available",TRUE);
  _key_str(b,"repository",dt_ai_models_official_repository());
  if(mutations && _seg_job) { *err=g_strdup("mask encoding in progress"); return FALSE; }
  if(download || remote)
  {
#ifdef HAVE_AI_DOWNLOAD
    if(!_model_remote(download,remote,b,err)) return FALSE;
#else
    *err=g_strdup("no downloads in this build. Install a local .dtmodel via path"); return FALSE;
#endif
  }
  if(path)
  {
    *err=dt_ai_models_install_local(path);
    if(*err) return FALSE;
  }
  if(remove || activate)
  {
    const char *id=remove?remove:activate;
    dt_ai_model_t *m=dt_ai_models_get_by_id(id);
    if(!m || (activate && !_model_ready(m))) *err=g_strdup("select an installed model ID");
    else if(remove)
    {
      if(!dt_ai_models_delete(id)) *err=g_strdup("could not remove this model");
    }
    else
    {
      dt_ai_models_set_enabled(id,TRUE);
      dt_ai_models_set_active_for_task(m->task,id);
    }
    dt_ai_model_free(m);
    if(*err) return FALSE;
  }
  if(mutations)
  {
    if(_seg) { dt_seg_free(_seg); _seg=NULL; }
    g_clear_pointer(&_seg_key,g_free);
    dt_ai_models_refresh_status();
  }
  _model_list(b);
#endif
  return TRUE;
}
