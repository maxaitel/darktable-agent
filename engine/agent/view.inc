// A point on a scaled flip uses the last pixel of that scaled image.
// Never let the last render choose the transform for a subsequent edit.
static gboolean _scale_transform(_session_t *s, const float render_scale, const gboolean inverse, const int order,
                                const dt_dev_transform_direction_t direction,
                                float *points, const size_t count)
{
  const size_t n=g_list_length(s->pipe.nodes);
  struct { dt_dev_pixelpipe_iop_t *piece; float scale; } *saved=g_alloca(MAX(n,1)*sizeof(*saved));
  size_t k=0;
  for(GList *l=s->pipe.nodes;l;l=l->next)
  {
    dt_dev_pixelpipe_iop_t *piece=l->data;
    const char *op=piece->module->op;
    if(strcmp(op,"flip") && strcmp(op,"crop") && strcmp(op,"borders") && strcmp(op,"enlargecanvas")) continue;
    saved[k].piece=piece;
    saved[k++].scale=piece->processed_roi_out.scale;
    piece->processed_roi_out.scale=render_scale;
  }
  const gboolean result = (inverse ? dt_dev_distort_backtransform_plus : dt_dev_distort_transform_plus)
                            (s->dev, &s->pipe, order, direction, points, count);
  for(size_t i=0;i<k;i++) saved[i].piece->processed_roi_out.scale=saved[i].scale;
  return result;
}

static gboolean _full_transform(_session_t *s, const gboolean inverse, const int order,
                                const dt_dev_transform_direction_t direction,
                                float *points, const size_t count)
{
  return _scale_transform(s,1.f,inverse,order,direction,points,count);
}

// Lensfun's forward and inverse functions are approximate. Repeating a
// one-pixel nudge used to accumulate that round-trip error at every step.
// Only correct subpixel discrepancies and only accept a better projection.
// Restrict this to vector editing, never whole raster planes.
static gboolean _place_points(_session_t *s, int order, dt_dev_transform_direction_t dir,
                               float *xy, size_t count)
{
  if(!count) return TRUE;
  const size_t bytes = 2*count*sizeof(float);
  g_autofree float *target = g_new(float, 7*count);
  float *shown = target + 2*count, *candidate = shown + 2*count, *error = candidate + 2*count;
  memcpy(target, xy, bytes);
  if(!_full_transform(s, TRUE, order, dir, xy, count)) return FALSE;
  memcpy(shown, xy, bytes);
  if(!_full_transform(s, FALSE, order, dir, shown, count)) return TRUE;
  gboolean retry = FALSE;
  for(size_t i = 0; i < count; i++)
  {
    const size_t k = 2*i;
    const float dx = target[k] - shown[k], dy = target[k+1] - shown[k+1];
    const float e = dx*dx + dy*dy;
    error[i] = e > 1e-8f && e < .25f ? e : 0;
    if(error[i]) retry = TRUE;
    candidate[k] = target[k] + (error[i] ? dx : 0);
    candidate[k+1] = target[k+1] + (error[i] ? dy : 0);
  }
  if(!retry || !_full_transform(s, TRUE, order, dir, candidate, count)) return TRUE;
  memcpy(shown, candidate, bytes);
  if(!_full_transform(s, FALSE, order, dir, shown, count)) return TRUE;
  for(size_t i = 0; i < count; i++)
  {
    const size_t k = 2*i;
    const float dx = target[k] - shown[k], dy = target[k+1] - shown[k+1];
    if(dx*dx + dy*dy < error[i])
      memcpy(xy + k, candidate + k, 2*sizeof(float));
  }
  return TRUE;
}

// what a render shows: the region of the (scaled) image it processed
typedef struct _view_t
{
  int x, y, w, h;
  double scale, pw, ph;              // pw, ph: full-size image as rendered
  gboolean uncropped, zoomed;
  gint64 ms;
} _view_t;

// Hiding a crop can also change the geometry of downstream modules.
// Always restore the original node state, including on projection failure.
static void _view_set_crop(dt_dev_pixelpipe_iop_t *crop, gboolean enabled)
{
  if(!crop) return;
  crop->enabled=enabled;
  dt_dev_pixelpipe_get_dimensions(&_cur->pipe, _cur->dev, _cur->pipe.iwidth, _cur->pipe.iheight,
                                  &_cur->pipe.processed_width, &_cur->pipe.processed_height);
}

static dt_dev_pixelpipe_iop_t *_view_hide_crop(gboolean uncropped)
{
  dt_dev_pixelpipe_iop_t *crop=uncropped ? _piece(_cur,"crop") : NULL;
  if(!crop || !crop->enabled) return NULL;
  _view_set_crop(crop,FALSE);
  return crop;
}

static dt_dev_pixelpipe_iop_t *_view_prepare(JsonObject *params, int max_w, int max_h, _view_t *v)
{
  // zoom: a region at that scale of the full-size image (1 = 100%), as the
  // darkroom shows it zoomed in, centered on center_x/center_y (fractions);
  // else the whole image fitted inside max_w x max_h
  const double zoom = params ? json_object_get_double_member_with_default(params, "zoom", 0.0) : 0.0;
  dt_dev_pixelpipe_iop_t *crop=_view_hide_crop(params && json_object_get_boolean_member_with_default(params,"uncropped",FALSE));
  v->uncropped=crop != NULL;
  v->pw = _cur->pipe.processed_width;
  v->ph = _cur->pipe.processed_height;
  v->x = v->y = 0;
  v->zoomed = zoom > 0.0;
  if(v->zoomed)
  {
    v->scale = CLAMP(zoom, 0.01, 2.0);
    const double cx = params ? json_object_get_double_member_with_default(params, "center_x", 0.5) : 0.5;
    const double cy = params ? json_object_get_double_member_with_default(params, "center_y", 0.5) : 0.5;
    v->w = MIN(max_w, MAX(1,(int)floor(v->scale * v->pw)));
    v->h = MIN(max_h, MAX(1,(int)floor(v->scale * v->ph)));
    v->x = CLAMP((int)round(cx * v->scale * v->pw - v->w / 2.0), 0, MAX(1,(int)floor(v->scale * v->pw)) - v->w);
    v->y = CLAMP((int)round(cy * v->scale * v->ph - v->h / 2.0), 0, MAX(1,(int)floor(v->scale * v->ph)) - v->h);
  }
  else
  {
    // Fit the integer extent. If the caller supplies the exact dimensions
    // of a previous fit, retain its scale including any subpixel remainder.
    const double sw = max_w / v->pw, sh = max_h / v->ph;
    v->scale = fmin(1.0, fmax(sw, sh));
    if(floor(v->scale * v->pw + 1e-8) > max_w || floor(v->scale * v->ph + 1e-8) > max_h)
      v->scale = fmin(1.0, fmin(sw, sh));
    v->w = MAX(1, (int)floor(v->scale * v->pw + 1e-8));
    v->h = MAX(1, (int)floor(v->scale * v->ph + 1e-8));
  }
  return crop;
}

static void _view_geometry(JsonObject *params, int w, int h, _view_t *v)
{
  _view_set_crop(_view_prepare(params,w,h,v),TRUE);
}

// Map between the sampled pixels of a preview and sensor coordinates.
// The image and the masks are mirrored around a different last pixel at
// each scale, so multiplying by the width ratio alone is insufficient.
static gboolean _view_transform(const _view_t *v, gboolean inverse, float *xy, size_t count)
{
  if(inverse)
    for(size_t i=0;i<count;i++)
    {
      xy[2*i]=(v->x+xy[2*i])/v->scale;
      xy[2*i+1]=(v->y+xy[2*i+1])/v->scale;
    }
  dt_dev_pixelpipe_iop_t *crop=_view_hide_crop(v->uncropped);
  const gboolean ok=_scale_transform(_cur,v->scale,inverse,0,DT_DEV_TRANSFORM_DIR_ALL,xy,count);
  _view_set_crop(crop,TRUE);
  if(!ok) return FALSE;
  if(!inverse)
    for(size_t i=0;i<count;i++)
    {
      xy[2*i]=xy[2*i]*v->scale-v->x;
      xy[2*i+1]=xy[2*i+1]*v->scale-v->y;
    }
  return TRUE;
}

// Convert through the same sensor point in both directions, even when
// the caller inspected a previous history step or a temporary uncropped view.
static gboolean _view_map(const _view_t *v, gboolean to_full, float *xy, size_t count)
{
  if(v->scale==1.)
  {
    for(size_t i=0;i<count;i++)
    {
      xy[2*i]+=to_full ? v->x : -v->x;
      xy[2*i+1]+=to_full ? v->y : -v->y;
    }
    return TRUE;
  }
  dt_dev_pixelpipe_iop_t *crop=_view_hide_crop(v->uncropped);
  const gboolean ok=to_full
    ? _view_transform(v,TRUE,xy,count)
      && _full_transform(_cur,FALSE,0,DT_DEV_TRANSFORM_DIR_ALL,xy,count)
    : _full_transform(_cur,TRUE,0,DT_DEV_TRANSFORM_DIR_ALL,xy,count)
      && _view_transform(v,FALSE,xy,count);
  _view_set_crop(crop,TRUE);
  return ok;
}

// Bounds describe half-open pixel regions. The very first and last
// cells of a fitted image extend to the edges even at fractional scale.
static gboolean _view_bounds(const _view_t *v, int x0, int y0, int x1, int y1, float box[4])
{
  float pts[4]={x0,y0,x1,y1};
  if(!_view_map(v,TRUE,pts,2)) return FALSE;
  box[0]=x0+v->x==0 ? 0.f : CLIP(pts[0]/v->pw);
  box[1]=y0+v->y==0 ? 0.f : CLIP(pts[1]/v->ph);
  box[2]=x1+v->x>=floor(v->pw*v->scale+1e-8) ? 1.f : CLIP(pts[2]/v->pw);
  box[3]=y1+v->y>=floor(v->ph*v->scale+1e-8) ? 1.f : CLIP(pts[3]/v->ph);
  return TRUE;
}

static gboolean _bitmap_view(JsonObject *p, int w, int h, _view_t *view, gchar **err)
{
  _pipe_sync(_cur);
  _view_geometry(p,w,h,view);
  if(w==view->w && h==view->h) return TRUE;
  *err=_ERRF(API_E_PARAMS,"space","the current preview would be %dx%d. Use its exact pixels and the same zoom",view->w,view->h);
  return FALSE;
}

// The colour sampler, mask renderer and coords must address the same
// pixel. Rounding a fraction of the buffer width loses a pixel on flips.
static gboolean _sample_point(const _view_t *v, gboolean preview, gboolean pixels,
                              JsonArray *p, int *x, int *y)
{
  float xy[2]={json_array_get_double_element(p,0),json_array_get_double_element(p,1)};
  if(!preview)
  {
    if(!pixels) { xy[0]*=v->pw; xy[1]*=v->ph; }
    else if(xy[0]>=v->pw || xy[1]>=v->ph) return FALSE;
    if(!_view_map(v,FALSE,xy,1)) return FALSE;
    const int w=MAX(1,(int)floor(v->pw*v->scale+1e-8));
    const int h=MAX(1,(int)floor(v->ph*v->scale+1e-8));
    xy[0]=CLAMP(xy[0]+v->x,0,w-1)-v->x;
    xy[1]=CLAMP(xy[1]+v->y,0,h-1)-v->y;
  }
  if(!(xy[0]>-.5f && xy[1]>-.5f && xy[0]<v->w-.5f && xy[1]<v->h-.5f)) return FALSE;
  *x=lroundf(xy[0]);
  *y=lroundf(xy[1]);
  return TRUE;
}

static gboolean _sample_box(const _view_t *v, gboolean preview, gboolean pixels,
                            JsonObject *o, int *x0, int *y0, int *x1, int *y1)
{
  const float w=preview ? v->w : v->pw, h=preview ? v->h : v->ph;
  const float sx=pixels || preview ? 1.f : w, sy=pixels || preview ? 1.f : h;
  float xy[4]={json_object_get_double_member_with_default(o,"left",0)*sx,
               json_object_get_double_member_with_default(o,"top",0)*sy,
               json_object_get_double_member_with_default(o,"right",w/sx)*sx,
               json_object_get_double_member_with_default(o,"bottom",h/sy)*sy};
  if(!preview)
  {
    const gboolean left=xy[0]<=0,top=xy[1]<=0,right=xy[2]>=w,bottom=xy[3]>=h;
    if(!_view_map(v,FALSE,xy,2)) return FALSE;
    if(left) xy[0]=0;
    if(top) xy[1]=0;
    if(right) xy[2]=v->w;
    if(bottom) xy[3]=v->h;
  }
  for(int i=0;i<4;i++) if(!isfinite(xy[i])) return FALSE;
  *x0=floorf(CLAMP(xy[0],0,v->w));
  *y0=floorf(CLAMP(xy[1],0,v->h));
  *x1=ceilf(CLAMP(xy[2],0,v->w));
  *y1=ceilf(CLAMP(xy[3],0,v->h));
  return *x1>*x0 && *y1>*y0;
}
