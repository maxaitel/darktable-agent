// Colorout produces values in the proof profile. Use the presenter's
// conversion to deliver an actual sRGB JPEG, including the gamut overlay.
static const uint8_t *_rgb_view(const _view_t *v, JsonBuilder *b, gchar **err)
{
  dt_dev_pixelpipe_t *pipe=&_cur->pipe;
  const dt_color_encoding_t *src=dt_frame_encoding(pipe->frame);
  if(darktable.color_profiles->mode!=DT_PROFILE_NORMAL)
  {
    _key_int(b,"frame_profile",src->type);
    if(src->type==DT_COLORSPACE_FILE) _key_str(b,"frame_filename",src->filename);
  }
  if(src->type==DT_COLORSPACE_SRGB || !src->profile) return _pipe_pixels(pipe,v->w,v->h,DT_FRAME_RGB24);
  const dt_colorspaces_color_profile_t *srgb=dt_colorspaces_get_profile(DT_COLORSPACE_SRGB,"",DT_PROFILE_DIRECTION_OUT);
  const dt_color_encoding_t enc={.type=DT_COLORSPACE_SRGB,.profile=srgb->profile,
      .intent=DT_INTENT_RELATIVE_COLORIMETRIC,.headroom=1};
  cairo_surface_t *surface=dt_frame_surface(pipe->frame,&enc);
  if(!surface || cairo_image_surface_get_stride(surface)!=v->w*4)
  {
    *err=g_strdup("could not convert rendered frame to sRGB");
    return NULL;
  }
  cairo_surface_flush(surface);
  return cairo_image_surface_get_data(surface);
}

static gboolean _with_proof(JsonObject *p, JsonBuilder *b, gchar **err, _agent_render_fn render)
{
  if(!p || !json_object_has_member(p,"proof")) return render(p,b,err);
  JsonObject *q=_obj(p,"proof");
  if(!_cur || !q || !_check_keys(q,"profile intent bpc gamut",err))
  {
    if(!*err) *err=g_strdup("proof needs an open image and {profile,intent,bpc,gamut}");
    return FALSE;
  }
  const dt_colorspaces_color_profile_t *file = _profile_arg(_cur,json_object_get_member(q,"profile"),DT_PROFILE_DIRECTION_OUT);
  const int intent=json_object_has_member(q,"intent") ? _intent_arg(json_object_get_member(q,"intent")) : DT_INTENT_RELATIVE_COLORIMETRIC;
  if(!file || !file->profile || intent<0)
  {
    *err=_ERR(API_E_PARAMS,"proof","choose a colorout profile, plus perceptual, relative, saturation or absolute intent");
    return FALSE;
  }
  const gboolean gamut=json_object_get_boolean_member_with_default(q,"gamut",FALSE);
  const gboolean bpc=json_object_get_boolean_member_with_default(q,"bpc",TRUE);
  dt_colorspaces_t *cp=darktable.color_profiles;
  const dt_colorspaces_color_mode_t mode=cp->mode;
  const int old_type=cp->softproof_type,old_intent=cp->softproof_intent,old_bpc=cp->softproof_bpc;
  gchar old_file[sizeof(cp->softproof_filename)];
  memcpy(old_file,cp->softproof_filename,sizeof(old_file));
  cp->softproof_type=file->type;
  cp->softproof_intent=intent;
  cp->softproof_bpc=bpc;
  g_strlcpy(cp->softproof_filename,file->filename,sizeof(cp->softproof_filename));
  cp->mode=gamut ? DT_PROFILE_GAMUTCHECK : DT_PROFILE_SOFTPROOF;
  _pipe_rebuild(_cur);
  const gboolean ok=render(p,b,err);
  cp->mode=mode;
  cp->softproof_type=old_type;
  cp->softproof_intent=old_intent;
  cp->softproof_bpc=old_bpc;
  memcpy(cp->softproof_filename,old_file,sizeof(old_file));
  _pipe_rebuild(_cur);
  if(ok)
  {
    _key_str(b,"proof",file->name);
    _key_str(b,"proof_intent",_intent_names[intent]);
    _key_bool(b,"proof_bpc",bpc);
    _key_bool(b,"gamut",gamut);
  }
  return ok;
}
