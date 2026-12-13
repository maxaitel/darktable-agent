#include "probe.inc"

// Vignette centers and graduated-density lines live in the processing
// module's own frame. Transform through every subsequent distortion.
static gboolean _position_handles(dt_iop_module_t *m, gboolean line, float x, float y,
                                   float w, float h, float *pts)
{
  const int count = line ? 2 : 1;
  if(line)
  {
    // Two handles centered on the normal from the image center.
    const float a = deg2radf(-x);
    const float s = sinf(a), c = cosf(a), d = (y - 50) * .01f;
    for(int i = 0; i < count; i++)
    {
      const float t = i ? .4f : -.4f;
      pts[2*i] = .5f - s*d + t*c;
      pts[2*i+1] = .5f + c*d + t*s;
    }
  }
  else
  {
    pts[0] = (x + 1) * .5f;
    pts[1] = (y + 1) * .5f;
  }
  if(!dt_agent_map(m, FALSE, pts, count)) return FALSE;
  for(int i = 0; i < count; i++)
  {
    pts[2*i] *= w;
    pts[2*i+1] *= h;
  }
  return TRUE;
}

static gboolean _position_action(dt_iop_module_t *m, void *proposed, JsonObject *args, JsonBuilder *b, gchar **err)
{
  const gboolean line = !strcmp(m->op, "graduatednd");
  const char *space = json_object_get_string_member_with_default(args, "space", "image");
  const gboolean pixels = !strcmp(space, "pixels");
  const float w = pixels ? _cur->pipe.processed_width : 1;
  const float h = pixels ? _cur->pipe.processed_height : 1;
  const char *keys[] = { line ? "start" : "point", "end" };
  const int count = line ? 2 : 1;
  float *x = m->so->get_p(proposed, line ? "rotation" : "center.x");
  float *y = m->so->get_p(proposed, line ? "offset" : "center.y");
  float shown[4] = {0};
  if((!pixels && strcmp(space, "image")) || !w || !h) goto invalid;
  gboolean mapped = _position_handles(m, line, *x, *y, w, h, shown);
  if(json_object_has_member(args, keys[0]) || json_object_has_member(args, "end"))
  {
    float pts[4] = {0};
    for(int i = 0; i < count; i++)
      if(!_read_vector(_arr(args, keys[i]), pts + 2*i, 2, -16 * MAX(w,h), 16 * MAX(w,h))) goto invalid;
    // A read followed by a write must not accumulate distortion roundoff.
    // Allow for the last bits differing with fused floating-point math.
    gboolean same = mapped;
    for(int i = 0; i < count; i++)
      same &= fabsf(pts[2*i] - shown[2*i]) <= 4 * FLT_EPSILON * w
              && fabsf(pts[2*i+1] - shown[2*i+1]) <= 4 * FLT_EPSILON * h;
    if(!same)
    {
      for(int i = 0; i < count; i++)
      {
        pts[2*i] /= w;
        pts[2*i+1] /= h;
      }
      if(!dt_agent_map(m, TRUE, pts, count)) goto invalid;
      if(line)
      {
        const float dx = pts[2]-pts[0], dy = pts[3]-pts[1];
        if(hypotf(dx,dy) < 1e-7f) goto invalid;
        const float v = atan2f(dy,dx);
        *x = rad2degf(-v);
        *y = 50 * (1 + (1 - 2*pts[0])*sinf(v) + (2*pts[1] - 1)*cosf(v));
      }
      else
      {
        *x = 2 * pts[0] - 1;
        *y = 2 * pts[1] - 1;
        if(fabsf(*x) > 1 || fabsf(*y) > 1) goto invalid;
      }
      mapped = _position_handles(m, line, *x, *y, w, h, shown);
    }
  }
  if(!mapped) goto invalid;
  if(line)
  {
    _key_float(b, "rotation", *x);
    _key_float(b, "offset", *y);
  }
  _key_str(b, "space", space);
  for(int i = 0; i < count; i++) _key_vector(b, keys[i], shown + 2*i, 2);
  return TRUE;
invalid:
  *err = g_strdup(line ? "choose distinct start and end pairs in image or pixels space"
                       : "choose a point within the vignette's center range in image or pixels space");
  return FALSE;
}
