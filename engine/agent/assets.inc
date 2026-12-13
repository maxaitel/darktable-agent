#include "resources.inc"
static gboolean _asset_list(JsonObject *args, JsonBuilder *b, gchar **err)
{
  if(!args || !json_object_get_size(args)) return _active_assets(b);
  dt_iop_module_t *m = _find_module(args,err);
  if(!m) return FALSE;
  if(json_object_get_boolean_member_with_default(args,"refresh",FALSE)) _pipe_rebuild(_cur);
  g_autofree void *copy = g_malloc(m->params_size);
  memcpy(copy,m->params,m->params_size);
  if(!strcmp(m->op,"colorin") || !strcmp(m->op,"colorout")) return _profile_list(m,b);
  if(!strcmp(m->op,"watermark") || !strcmp(m->op,"lut3d"))
  {
    const gboolean wm = !strcmp(m->op,"watermark");
    char base[PATH_MAX] = { 0 };
    dt_loc_get_datadir(base,sizeof(base));
    _key_str(b,"data_dir",base);
    _read_text(b,"selected",_char_array(m,wm ? "filename" : "filepath"),m->params);
    g_autofree gchar *issue = NULL;
    if(!_plugin_call(m,"assets",copy,args,b,&issue)) _key_str(b,"warning",issue);
    return TRUE;
  }
  return _plugin_call(m,"assets",copy,args,b,err);
}
