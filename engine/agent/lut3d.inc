#include "plugin.inc"
#ifdef HAVE_GMIC
static gboolean _compressed(dt_iop_lut3d_params_t *p,const char *file,JsonBuilder *b,gchar **err)
{
  if(!_gmic_arg_is_safe(file) || strlen(file)>480)
  { *err=g_strdup("G'MIC needs a shorter path without command syntax"); return FALSE; }
  g_autoptr(GPtrArray) names=g_ptr_array_new_with_free_func(g_free);
  int count=0;
  const gboolean found=lut3d_read_gmz(&p->nb_keypoints,(unsigned char *)p->c_clut,file,
                                      &count,NULL,p->lutname,TRUE,names);
  json_builder_set_member_name(b,"looks");
  json_builder_begin_array(b);
  for(guint i=0;i<names->len;i++) json_builder_add_string_value(b,g_ptr_array_index(names,i));
  json_builder_end_array(b);
  if(p->nb_keypoints<=0 || !names->len || (p->lutname[0] && !found))
  { *err=g_strdup("no matching compressed LUT. Use asset_list with path to see looks"); return FALSE; }
  if(!p->lutname[0] && g_strlcpy(p->lutname,g_ptr_array_index(names,0),sizeof(p->lutname))>=sizeof(p->lutname))
  { *err=g_strdup("LUT name is too long"); return FALSE; }
  _key_str(b,"lutname",p->lutname);
  _key_int(b,"keypoints",p->nb_keypoints);
  return TRUE;
}
#endif

DT_AGENT_HOOK
{
  dt_iop_lut3d_params_t *p=params;
  const gboolean edit=!strcmp(action,"validate");
  const char *inspect=!edit?json_object_get_string_member_with_default(args,"path",NULL):NULL;
#ifdef HAVE_GMIC
  _key_bool(b,"gmz",TRUE);
  if(inspect)
  {
    p->lutname[0]=0;
    return _compressed(p,inspect,b,err);
  }
#else
  _key_bool(b,"gmz",FALSE);
  if(inspect) { *err=g_strdup("rebuild with DT_GMIC=1 to open .gmz files"); return FALSE; }
#endif
  const gboolean gmz=g_str_has_suffix(p->filepath,".gmz") || g_str_has_suffix(p->filepath,".GMZ");
  if(edit)
  {
    p->nb_keypoints=0;
    memset(p->c_clut,0,sizeof(p->c_clut));
    if(!json_object_has_member(args,"lutname")) memset(p->lutname,0,sizeof(p->lutname));
    if(!gmz && *p->lutname) { *err=g_strdup("lutname requires a .gmz collection"); return FALSE; }
  }
  if(!*p->filepath) return TRUE;
  if(g_path_is_absolute(p->filepath) || !_filepath_is_safe(p->filepath))
  { *err=g_strdup("LUT must be relative to the LUT folder"); return FALSE; }
  g_autofree char *dir=dt_conf_get_string("plugins/darkroom/lut3d/def_path");
  g_autofree char *file=g_build_filename(dir,p->filepath,NULL);
  if(gmz)
  {
#ifdef HAVE_GMIC
    // XMP may carry the keypoints even when its original file is offline.
    if(edit || !p->nb_keypoints || g_file_test(file,G_FILE_TEST_IS_REGULAR))
    {
      if(!_compressed(p,file,b,err)) return FALSE;
    }
    else _key_bool(b,"embedded",TRUE);
#else
    *err=g_strdup("rebuild with DT_GMIC=1 to open .gmz files"); return FALSE;
#endif
  }
  float *clut=NULL;
  const int level=_calculate_clut(p,&clut);
  if(clut) dt_free_align(clut);
  if(level<2)
  {
    *err=g_strdup_printf("darktable could not decode '%s'. Check LUT format and dimensions",file);
    return FALSE;
  }
  _key_str(b,"asset",file);
  _key_int(b,"lut_size",level);
  return TRUE;
}
