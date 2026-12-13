#include "messages.inc"
static void _pipe_sync(_session_t *s);
static dt_dev_pixelpipe_iop_t *_piece_in(dt_dev_pixelpipe_t *pipe, const dt_iop_module_t *m);

static gboolean _applicable(const dt_iop_module_t *m)
{
  if(!strcmp(m->op,"rawoverexposed"))
  {
    const dt_image_t *im=&m->dev->image_storage;
    return im->buf_dsc.datatype==TYPE_UINT16 && im->buf_dsc.filters && !(im->flags & DT_IMAGE_4BAYER);
  }
  if(!strcmp(m->op,"overexposed")) return TRUE;
  return !m->hide_enable_button || m->default_enabled;
}

static gboolean _require_applicable(const dt_iop_module_t *m, gchar **err)
{
  if(_applicable(m)) return TRUE;
  *err = _ERRF(API_E_UNAVAILABLE, "operation", "%s is unavailable for this image", m->op);
  return FALSE;
}

static void _module_state(const dt_iop_module_t *m,JsonBuilder *b)
{
  _pipe_sync(_cur);
  dt_dev_pixelpipe_iop_t *piece=_piece_in(&_cur->pipe,m);
  const gboolean possible=_applicable(m);
  _key_bool(b,"active",piece && piece->enabled);
  _key_bool(b,"default_enabled",m->default_enabled);
  _key_bool(b,"required",!dt_iop_is_hidden(m) && m->hide_enable_button && m->default_enabled);
  _key_bool(b,"applicable",possible);
  if(!possible) _key_str(b,"warning","not available for this image");
  else if(!dt_iop_is_hidden(m) && m->enabled && (!piece || !piece->enabled))
    _key_str(b,"warning","enabled in history but bypassed by the current pipeline");
}

// Keep the complete enum so a saved setting from a different camera can
// still be decoded, and mark the subset offered in the sensor's menu.
#include "common/dng_opcode.h"

static gboolean _sensor_available(const dt_iop_module_t *m, const char *name, int value)
{
  const dt_image_t *im = &m->dev->image_storage;
  const gboolean xtrans = im->buf_dsc.filters == 9u;
  const gboolean four = im->flags & DT_IMAGE_4BAYER;
  if(!_applicable(m)) return FALSE;
  if(!strcmp(m->op,"exposure") && !strcmp(name,"mode"))
    return !value || (dt_image_is_raw(im) && im->buf_dsc.channels==1 && im->buf_dsc.datatype==TYPE_UINT16);
  if(!strcmp(m->op,"lens") && !strcmp(name,"method"))
    return value!=0 || im->exif_correction_type;
  if(!strcmp(m->op, "rawprepare") && !strcmp(name, "flat_field"))
    return !value || *(const int *)m->so->get_p(m->default_params, "flat_field")
           || (!im->buf_dsc.filters && dt_dng_gain_map_opcode3(im));
  if(!strcmp(m->op, "demosaic"))
  {
    if(!strcmp(name, "dng_gainmap"))
      return !value || (im->buf_dsc.filters && dt_dng_gain_map_opcode3(im));
    if(!strcmp(name, "demosaicing_method"))
      return dt_image_is_mono_sraw(im) ? value == 7 : four ? value == 2 || value == 3 || value == 4 :
             xtrans ? !!(value & 1024) : !(value & 1024) && value != 7;
  }
  if(!strcmp(m->op, "highlights") && !strcmp(name, "mode"))
    return value == 0 || (dt_image_is_rawprepare_supported(im) && !four &&
           (value == 5 || (im->buf_dsc.filters &&
           (value == 1 || value == 2 || value == 4 || (value == 3 && !xtrans)))));
  return TRUE;
}

static void _sensor_choice(const dt_iop_module_t *m, const char *name, int value, JsonBuilder *b)
{
  const gboolean compatible = _sensor_available(m, name, value);
  if(!strcmp(m->op,"demosaic") && !strcmp(name,"demosaicing_method"))
  {
    const gboolean passthrough = value == 3 || value == 4 || value == 1027 || value == 1029;
    _key_bool(b, "dual", value & 2048);
    _key_bool(b, "capture_sharpening", compatible && !(m->dev->image_storage.flags & DT_IMAGE_4BAYER) && !passthrough);
  }
  else if(strcmp(m->op, "highlights") && strcmp(m->op, "rawprepare")
          && (strcmp(m->op,"lens") || strcmp(name,"method"))
          && (strcmp(m->op,"exposure") || strcmp(name,"mode"))) return;
  _key_bool(b, "available", compatible);
}

static gboolean _check_sensor(dt_iop_module_t *m, const void *params, JsonObject *values, gchar **err)
{
  if(!_require_applicable(m, err)) return FALSE;
  const gboolean raw = !strcmp(m->op,"rawprepare");
  if(raw)
  {
    const dt_image_t *im = &m->dev->image_storage;
    const int left = *(int *)m->so->get_p(params, "left");
    const int right = *(int *)m->so->get_p(params, "right");
    const int top = *(int *)m->so->get_p(params, "top");
    const int bottom = *(int *)m->so->get_p(params, "bottom");
    if(left + right >= im->width/2 || top + bottom >= im->height/2)
    {
      *err = _ERRF(API_E_PARAMS, "values", "raw crop: left + right must be below %d, top + bottom below %d",
                   im->width/2, im->height/2);
      return FALSE;
    }
  }
  const char *fields[] = { raw ? "flat_field" : NULL, NULL, NULL };
  if(!strcmp(m->op,"demosaic"))
  {
    fields[0] = "demosaicing_method";
    fields[1] = "dng_gainmap";
  }
  else if(!strcmp(m->op,"highlights") || !strcmp(m->op,"exposure")) fields[0] = "mode";
  else if(!strcmp(m->op,"lens")) fields[0] = "method";
  for(int i = 0; fields[i]; i++)
  {
    const char *name = fields[i];
    if(values && !json_object_has_member(values, name)) continue;
    const int *value = m->so->get_p(params, name);
    // Presets contain the entire block, including dormant defaults. In
    // particular demosaic defaults to using a gain map if one is present.
    if(!values && value && *value == *(const int *)m->so->get_p(m->default_params, name)) continue;
    if(value && !_sensor_available(m, name, *value))
    {
      *err = _ERRF(API_E_UNAVAILABLE, "values", "%s: %s is unavailable on this image. See module_get",
                   m->op, name);
      return FALSE;
    }
  }
  return TRUE;
}
