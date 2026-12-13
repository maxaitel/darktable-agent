// Convert a soft selection covering the current processed frame into the
// input-image grid used by native pixel masks. Chunked to avoid a second
// full-resolution coordinate frame. Keep PNG depth and do no thresholding.
static float *_to_input_grid(const float *src, const int w, const int h, int *outw, int *outh, const _view_t *view, gchar **err)
{
  _pipe_sync(_cur);
  const double iw = _cur->pipe.iwidth, ih = _cur->pipe.iheight;
  const double pw = _cur->pipe.processed_width, ph = _cur->pipe.processed_height;
  const double scale = view ? view->scale : fmax(w / pw, h / ph);
  if(pw <= 0 || ph <= 0 || (!view && (fabs(w - scale*pw) > 2 || fabs(h - scale*ph) > 2)))
  {
    *err = _ERRF(API_E_PARAMS, "path", "expected the full %.0fx%.0f image aspect, got %dx%d", pw, ph, w, h);
    return NULL;
  }
  const double density = fmin(1.0, scale);
  const int tw = *outw = MAX(1, (int)ceil(iw*density));
  const int th = *outh = MAX(1, (int)ceil(ih*density));
  const size_t count = (size_t)tw*th, batch = MIN(count, (size_t)262144);
  float *pts = dt_alloc_align_float(2*batch);
  float *out = dt_alloc_align_float(count);
  gboolean ok = pts && out;
  dt_dev_pixelpipe_iop_t *crop = _view_hide_crop(view && view->uncropped);
  for(size_t base = 0; ok && base < count; base += batch)
  {
    const size_t n = MIN(count-base, batch);
    for(size_t i = 0; i < n; i++)
    {
      pts[2*i] = ((base+i)%tw + 0.5) * iw / tw;
      pts[2*i+1] = ((base+i)/tw + 0.5) * ih / th;
    }
    ok = view ? _view_transform(view,FALSE,pts,n)
              : _full_transform(_cur, FALSE, 0, DT_DEV_TRANSFORM_DIR_ALL, pts, n);
    for(size_t i = 0; i < n; i++)
    {
      // A raw grid cell spans [i,i+1). Pipeline pixels, unlike
      // resampled image cells, are indexed at integer coordinates.
      const float x = view ? pts[2*i] : (pts[2*i]+0.5)*w/pw-0.5;
      const float y = view ? pts[2*i+1] : (pts[2*i+1]+0.5)*h/ph-0.5;
      out[base+i] = x >= -0.5 && x < w-0.5 && y >= -0.5 && y < h-0.5
        ? dt_masks_pixel_bilinear(src,w,h,CLAMPF(x,0,w-1),CLAMPF(y,0,h-1)) : 0;
    }
  }
  _view_set_crop(crop,TRUE);
  dt_free_align(pts);
  if(ok) return out;
  dt_free_align(out);
  *err = _ERR(API_E_FAILED,"path","cannot map mask through the current image geometry");
  return NULL;
}

static void _add_ref(JsonBuilder *b, const dt_dtdata_ref_t *ref)
{
  if(!ref || !ref->entry[0]) return;
  _key_str(b, "entry", ref->entry);
  _key_int(b, "width", ref->width);
  _key_int(b, "height", ref->height);
  _key_int(b, "bpp", ref->bpc);
  _key_str(b, "producer", ref->producer);
}

// Keep coverage linear from file to native grid. libpng's simplified
// 8-bit conversion gamma-encodes 16-bit masks before thresholding.
static float *_load_mask_grid(JsonObject *p, int *w, int *h, int *bpc, gchar **err)
{
  const char *entry=json_object_get_string_member_with_default(p,"entry",NULL);
  if(entry)
  {
    dt_dtdata_ref_t ref={ .kind=dt_dtdata_entry_kind(entry), .origin=DT_DTDATA_ORIGIN_AUTHORITATIVE };
    if(strlen(entry)<sizeof(ref.entry) && ref.kind==DT_DTDATA_KIND_MASK)
    {
      g_strlcpy(ref.entry,entry,sizeof(ref.entry));
      float *pixels=dt_dtdata_read_gray(_cur->dev->image_storage.id,&ref,w,h);
      if(pixels) return pixels;
    }
    *err=_ERR(API_E_NOT_FOUND,"entry","unknown or unreadable mask entry");
    return NULL;
  }
  dt_iop_module_t *reader=dt_iop_get_module_by_op_priority(_cur->dev->iop,"rasterfile",0);
  float *(*read_file)(const char *,int,int *,int *,int *,int)=NULL;
  if(!reader || !g_module_symbol(reader->so->module,"dt_agent_read_raster",(gpointer *)&read_file))
  {
    *err=_ERR(API_E_UNAVAILABLE,"operation","rasterfile reader unavailable");
    return NULL;
  }
  const int mode=json_object_get_int_member_with_default(p,"mode",7);
  const char *const alpha_modes[]={"ignore","multiply","only",NULL};
  const int alpha=_choice(json_object_get_string_member_with_default(p,"alpha","multiply"),alpha_modes);
  const char *path=json_object_get_string_member_with_default(p,"path",NULL);
  float *pixels=path && alpha>=0 && mode>0 && mode<=7 ? read_file(path,mode,w,h,bpc,alpha) : NULL;
  if(!pixels)
    *err=_ERR(API_E_PARAMS,"path",alpha==2 ? "expected a PNG with alpha" : "expected a readable PNG or PFM mask");
  return pixels;
}

static gboolean _mask_import(JsonObject *params, JsonBuilder *b, gchar **err)
{
  dt_iop_module_t *m = _find_module(params, err);
  if(!m) return FALSE;
  const gboolean raster = !strcmp(m->op, "rasterfile");
  if(!raster && !_editable_mask(params, err)) return FALSE;
  if(!raster && (m->flags() & IOP_FLAGS_NO_MASKS))
  {
    *err = _ERR(API_E_PARAMS, "operation", "use rasterfile then a raster element on this module");
    return FALSE;
  }
  const char *path = json_object_get_string_member_with_default(params, "path", NULL);
  const char *entry = json_object_get_string_member_with_default(params, "entry", NULL);
  const char *space = json_object_get_string_member_with_default(params, "space", raster || entry ? "raw" : "image");
  const int combine = _combine_state(json_object_get_string_member_with_default(params, "combine", "union"));
  const gboolean inverted = json_object_get_boolean_member_with_default(params, "inverted", FALSE);
  const float opacity = json_object_get_double_member_with_default(params,"opacity",1);
  const dt_mask_id_t replace = json_object_get_int_member_with_default(params,"formid",0);
  const int mode = json_object_get_int_member_with_default(params,"mode",7);
  const char *key = _add_key(params, sizeof(((dt_masks_form_t *)NULL)->name), err);
  if(*err) return FALSE;
  if(!dt_dtdata_enabled() || !g_getenv("DT_AGENT_DATA_DIR"))
  {
    *err = _ERR(API_E_UNAVAILABLE,"path","private mask storage unavailable. Restart the worker");
    return FALSE;
  }
  if((!path == !entry) || combine < 0 || opacity < 0 || opacity > 1 || mode < 1 || mode > 7
     || (strcmp(space,"raw") && (entry || (strcmp(space,"image") && strcmp(space,"preview"))))
     || ((raster || replace) && (key || json_object_has_member(params,"opacity")
        || json_object_has_member(params,"inverted") || json_object_has_member(params,"combine")))
     || (raster && replace))
  {
    *err = _ERR(API_E_PARAMS, "path", "choose path or stored entry. Use space=image, preview or raw, mode 1..7. Only new objects accept key, combine, inverted, opacity");
    return FALSE;
  }
  dt_develop_t *dev = _cur->dev;
  dt_masks_form_t *old = replace ? dt_masks_get_from_id(dev, replace) : NULL;
  if(replace && (!old || !(old->type & DT_MASKS_OBJECT) || !_form_holds(dev,_blend_root(m),replace,0)))
  {
    *err = _ERR(API_E_PARAMS, "formid", "only an object mask on this module can be replaced");
    return FALSE;
  }
  const dt_mask_id_t keyed = key ? _keyed_form(_blend_root(m), key, 0) : NO_MASKID;
  if(dt_is_valid_maskid(keyed))
  {
    _key_int(b, "formid", keyed);
    _add_created(b, FALSE);
    return TRUE;
  }
  void (*set_file)(dt_iop_module_t *, const dt_dtdata_ref_t *, int) = NULL;
  if(raster && !g_module_symbol(m->so->module,"dt_agent_set_raster",(gpointer *)&set_file))
  {
    *err = _ERR(API_E_UNAVAILABLE, "operation", "rasterfile writer unavailable");
    return FALSE;
  }
  dt_dtdata_ref_t ref = {0};
  const dt_imgid_t id = dev->image_storage.id;
  if(entry)
  {
    ref.kind = dt_dtdata_entry_kind(entry);
    ref.origin = DT_DTDATA_ORIGIN_AUTHORITATIVE;
    g_strlcpy(ref.entry,entry,sizeof(ref.entry));
    ref.bpc = json_object_get_int_member_with_default(params, "entry_bpc", 16);
    float *pixels = _load_mask_grid(params,&ref.width,&ref.height,NULL,err);
    if(!pixels) return FALSE;
    dt_free_align(pixels);
  }
  else
  {
    int w = 0, h = 0, bpc = 0;
    float *pixels = _load_mask_grid(params,&w,&h,&bpc,err);
    if(!pixels) return FALSE;
    _key_int(b,"source_width",w);
    _key_int(b,"source_height",h);
    _key_bool(b,"resampled",strcmp(space,"raw")!=0);
    if(strcmp(space,"raw"))
    {
      _view_t view={0};
      const gboolean preview=!strcmp(space,"preview");
      if(preview && !_bitmap_view(params,w,h,&view,err))
      {
        dt_free_align(pixels);
        return FALSE;
      }
      float *mapped = _to_input_grid(pixels,w,h,&w,&h,preview ? &view : NULL,err);
      dt_free_align(pixels);
      if(!mapped) return FALSE;
      pixels = mapped;
      bpc = 16;
    }
    const gboolean ok = dt_dtdata_write_gray(id, DT_DTDATA_KIND_MASK, DT_DTDATA_ORIGIN_AUTHORITATIVE,
                                              "rasterfile import", pixels, w, h, bpc, &ref);
    dt_free_align(pixels);
    if(!ok)
    {
      *err = _ERR(API_E_FAILED,"path","could not store private mask entry");
      return FALSE;
    }
  }
  _add_ref(b, &ref);
  if(raster)
  {
    set_file(m, &ref, mode);
    _record(m, TRUE);
    return TRUE;
  }
  dt_masks_form_t *form = old ? old : dt_masks_create(DT_MASKS_OBJECT);
  dt_masks_point_object_t *r = calloc(1, sizeof(*r));
  r->ref = ref;
  if(old) g_list_free_full(form->points,free);
  form->points = g_list_append(NULL,r);
  _add_created(b, !old);
  if(!old) return _mask_attach_ext(m, form, combine, inverted, opacity, key, params, b);
  _key_int(b, "formid", form->formid);
  _mask_history(m, b);
  return TRUE;
}
