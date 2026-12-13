static gboolean _mask_render(JsonObject *params, JsonBuilder *b, gchar **err)
{
  dt_iop_module_t *m = _find_module(params, err);
  if(!m) return FALSE;
  const int w = json_object_get_int_member_with_default(params, "width", 1200);
  const int h = json_object_get_int_member_with_default(params, "height", 1200);
  const char *path = json_object_get_string_member_with_default(params, "path", NULL);
  const double threshold = json_object_get_double_member_with_default(params, "threshold", 0.0);
  if(w <= 0 || h <= 0 || w > 65535 || h > 65535 || threshold < 0 || threshold > 1)
  {
    *err = _ERR(API_E_PARAMS,"width","mask_render needs dimensions 1..65535 and threshold 0..1");
    return FALSE;
  }
  if(!(m->flags() & (IOP_FLAGS_SUPPORTS_BLENDING | IOP_FLAGS_WRITE_RASTER)))
  {
    *err = _ERR(API_E_PARAMS, "operation", "this module produces no mask");
    return FALSE;
  }
  if((json_object_has_member(params,"parent") || json_object_has_member(params,"geometry"))
     && !json_object_has_member(params,"formid"))
  {
    *err = _ERR(API_E_PARAMS,"formid","parent and geometry require formid");
    return FALSE;
  }
  _plane_t p = { .module = m, .uniform = -1 };
  _view_t v;
  if(!_process_view_plane(params, w, h, &v, &p, err)) return FALSE;
  if(!p.pixels && p.uniform < 0)
  {
    *err = _ERR(API_E_UNAVAILABLE, "operation", "no mask pixels. Check module, source and image applicability");
    return FALSE;
  }
  _add_view(b, &v);
  const size_t count = (size_t)v.w*v.h;
  uint16_t *gray = path ? g_try_new(uint16_t, count) : NULL;
  double sum = 0, wx = 0, wy = 0, lo = 1, hi = 0;
  int left = v.w, right = 0, top = v.h, bottom = 0;
  for(int y = 0; y < v.h; y++)
    for(int x = 0; x < v.w; x++)
    {
      const size_t k = (size_t)y*v.w+x;
      const float a = _alpha_at(&p, k);
      sum += a;
      wx += (double)a * x;
      wy += (double)a * y;
      lo = MIN(lo, a);
      hi = MAX(hi, a);
      if(a > threshold)
      {
        left = MIN(left,x);
        right = MAX(right,x+1);
        top = MIN(top,y);
        bottom = MAX(bottom,y+1);
      }
      if(gray) gray[k] = (uint16_t)lrintf(CLIP(a) * 65535.0f);
    }
  if(p.owned) dt_free_align(p.pixels);
  _key_float(b, "alpha", sum/count);
  _key_float(b, "alpha_min", lo);
  _key_float(b, "alpha_max", hi);
  float center[2]={0};
  if(sum>0)
  {
    center[0]=wx/sum;
    center[1]=wy/sum;
    _key_vector(b,"centroid_view",center,2);
  }
  if(sum>0 && _view_map(&v,TRUE,center,1)) _key_vector(b,"centroid_pixels",center,2);
  else
  {
    json_builder_set_member_name(b,"centroid_pixels");
    json_builder_add_null_value(b);
  }
  float edges[4];
  json_builder_set_member_name(b,"bounds");
  if(left>=right || !_view_bounds(&v,left,top,right,bottom,edges)) json_builder_add_null_value(b);
  else _add_box(b,edges);
  if(path)
  {
    png_image image = { .version = PNG_IMAGE_VERSION, .width = v.w, .height = v.h,
                        .format = PNG_FORMAT_LINEAR_Y };
    const gboolean ok = gray && png_image_write_to_file(&image, path, 0, gray, 0, NULL);
    g_free(gray);
    if(!ok)
    {
      *err = _ERRF(API_E_FAILED, "path", "cannot write 16-bit mask: %s", image.message);
      return FALSE;
    }
    _key_int(b, "bpp", 16);
  }
  return TRUE;
}
