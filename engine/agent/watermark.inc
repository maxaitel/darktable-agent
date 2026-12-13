#include "plugin.inc"
DT_AGENT_HOOK
{
  dt_iop_watermark_data_t d = { 0 };
  dt_dev_pixelpipe_iop_t piece = { .data = &d };
  commit_params(self,params,NULL,&piece);
  if(!*d.filename || strchr(d.filename,'/') || strchr(d.filename,'\\'))
  {
    *err = g_strdup("select the filename of a watermark template");
    return FALSE;
  }
  char base[PATH_MAX] = { 0 };
  dt_loc_get_user_config_dir(base,sizeof(base));
  g_autofree char *path = g_build_filename(base,"watermarks",d.filename,NULL);
  if(!g_file_test(path,G_FILE_TEST_IS_REGULAR))
  {
    dt_loc_get_datadir(base,sizeof(base));
    g_free(path);
    path = g_build_filename(base,"watermarks",d.filename,NULL);
  }
  if(!g_file_test(path,G_FILE_TEST_IS_REGULAR))
  {
    *err = g_strdup_printf("missing watermark template '%s'",d.filename);
    return FALSE;
  }
  const char *ext = strrchr(d.filename,'.');
  gboolean ok = FALSE;
  if(ext && !g_ascii_strcasecmp(ext,".svg"))
  {
    g_autofree char *xml = _watermark_get_svgdoc(self,&d,&self->dev->image_storage,path);
    RsvgHandle *svg = xml ? rsvg_handle_new_from_data((const guint8 *)xml,strlen(xml),NULL) : NULL;
    if(svg)
    {
      if(!strcmp(action,"assets") && json_object_get_boolean_member_with_default(args,"resolve",FALSE))
        _key_str(b,"svg",xml);
      g_object_unref(svg);
      ok = TRUE;
    }
  }
  else if(ext && !g_ascii_strcasecmp(ext,".png"))
  {
    cairo_surface_t *surface = cairo_image_surface_create_from_png(path);
    ok = cairo_surface_status(surface)==CAIRO_STATUS_SUCCESS;
    cairo_surface_destroy(surface);
  }
  if(!ok) *err = g_strdup("expected a readable PNG or valid expanded SVG watermark");
  else _key_str(b,"asset",path);
  return ok;
}
