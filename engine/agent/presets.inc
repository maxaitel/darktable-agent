// Use the shared preset store for both image operations and module orders.
// Rules are the GUI's positive format checkboxes (the DB inverts the last two).
#include "gui/presets.h"
static const char *const _order_names[] = { "custom", "legacy", "v3-raw", "v3-jpeg", "v5-raw", "v5-jpeg", NULL };
static const char *const _preset_formats[] = { "nonraw", "raw", "hdr", "mono", "color", NULL };
static const char *const _preset_ranges[] = { "iso", "exposure", "aperture", "focal_length" };

static gboolean _preset_rule(JsonObject *match, dt_presets_write_t *p, gchar **err)
{
  if(!match) return TRUE;
  if(!_check_keys(match,"model maker lens iso exposure aperture focal_length formats",err)) return FALSE;
  p->maker = json_object_get_string_member_with_default(match,"maker",p->maker);
  p->model = json_object_get_string_member_with_default(match,"model",p->model);
  p->lens = json_object_get_string_member_with_default(match,"lens",p->lens);
  double *minima[] = { &p->iso_min, &p->exposure_min, &p->aperture_min, &p->focal_length_min };
  double *maxima[] = { &p->iso_max, &p->exposure_max, &p->aperture_max, &p->focal_length_max };
  for(int k=0; k<4; k++)
  {
    const char *key = _preset_ranges[k];
    if(!json_object_has_member(match,key)) continue;
    JsonArray *a = _arr(match,key);
    if(!a || json_array_get_length(a)!=2 || !_in_range(json_array_get_element(a,0),0,FLT_MAX)
       || !_in_range(json_array_get_element(a,1),json_array_get_double_element(a,0),FLT_MAX))
    {
      *err = _ERRF(API_E_PARAMS,"match","%s needs [min,max] in ascending order",key);
      return FALSE;
    }
    *minima[k] = json_array_get_double_element(a,0);
    *maxima[k] = json_array_get_double_element(a,1);
  }
  if(!json_object_has_member(match,"formats")) return TRUE;
  JsonArray *a = _arr(match,"formats");
  int bits = 0;
  for(guint i=0; a && i<json_array_get_length(a); i++)
  {
    int j = _choice(json_array_get_string_element(a,i),_preset_formats);
    if(j < 0) { bits = 0; break; }
    bits |= 1 << j;
  }
  if(!(bits & 7) || !(bits & 24))
  {
    *err = _ERR(API_E_PARAMS,"formats","include nonraw, raw or hdr and mono or color");
    return FALSE;
  }
  p->format = bits ^ (FOR_NOT_MONO|FOR_NOT_COLOR);
  return TRUE;
}

static void _preset_details(JsonBuilder *b, const char *op, int version, const char *name)
{
  dt_presets_details_t d = { 0 };
  if(!dt_presets_get_details(name,op,version,&d)) return;
  _key_bool(b,"filter",d.filter);
  _key_bool(b,"defaults",d.op_params_size == 0);
  json_builder_set_member_name(b,"match");
  json_builder_begin_object(b);
  _key_str(b,"maker",d.maker);
  _key_str(b,"model",d.model);
  _key_str(b,"lens",d.lens);
  const double low[] = { g_ascii_strtod(d.iso_min ? d.iso_min : "0",NULL),d.exposure_min,d.aperture_min,d.focal_length_min };
  const double high[] = { g_ascii_strtod(d.iso_max ? d.iso_max : "0",NULL),d.exposure_max,d.aperture_max,d.focal_length_max };
  for(int k=0; k<4; k++)
  {
    json_builder_set_member_name(b,_preset_ranges[k]);
    json_builder_begin_array(b);
    json_builder_add_double_value(b,low[k]);
    json_builder_add_double_value(b,MIN(high[k],FLT_MAX));
    json_builder_end_array(b);
  }
  json_builder_set_member_name(b,"formats");
  json_builder_begin_array(b);
  for(int i=0; i<5; i++) if(((d.format ? d.format : 7) ^ 24) & (1 << i))
    json_builder_add_string_value(b,_preset_formats[i]);
  json_builder_end_array(b);
  json_builder_end_object(b);
  dt_presets_details_clear(&d);
}

// Native styles and presets serialize vector masks but drop pixel objects.
// Match the desktop's warning before committing a potentially global edit.
static gboolean _check_pixel_omission(JsonObject *p, JsonBuilder *b, const char *modules, gchar **err)
{
  if(!modules) return TRUE;
  if(!json_object_get_boolean_member_with_default(p, "omit_pixels", FALSE))
  {
    *err = _ERRF(API_E_PARAMS, "omit_pixels",
                 "styles and presets would drop pixel masks on %s. The edit may become global. "
                 "Use history_paste with masks=copy to keep them, or omit_pixels=true to save without them",
                 modules);
    return FALSE;
  }
  _key_str(b, "omitted_pixel_masks", modules);
  return TRUE;
}

static gboolean _preset_manage(JsonObject *q, JsonBuilder *b, gchar **err)
{
  const char *op = json_object_get_string_member_with_default(q,"operation","");
  const gboolean order = !strcmp(op,"ioporder");
  dt_iop_module_t *m = order ? NULL : _find_module(q,err);
  if(!order && !m) return FALSE;
  const int version = order ? 1 : m->version();
  const char *name = json_object_get_string_member_with_default(q,"name","");
  const char *to = json_object_get_string_member_with_default(q,"rename",name);
  const char *mode = json_object_get_string_member_with_default(q,"mode","create");
  const gboolean create = !strcmp(mode,"create"), remove = !strcmp(mode,"delete");
  if((!create && !remove && strcmp(mode,"update")) || !*name || !*to
     || g_str_has_prefix(to,BUILTIN_PREFIX) || (order && _choice(to,_order_names)>=0))
  {
    *err = _ERR(API_E_PARAMS,"name","use a user preset name and mode=create, update or delete");
    return FALSE;
  }
  dt_presets_params_t stored = { 0 };
  const gboolean found = dt_presets_get_params(op,version,name,&stored);
  const gboolean readonly = stored.writeprotect;
  dt_presets_params_clear(&stored);
  if(readonly || found == create || (strcmp(name,to) && dt_presets_exists(to,op,version)))
  {
    *err = _ERR(API_E_PARAMS,"name", readonly ? "built-in preset is read-only" :
                (!found && !create ? "unknown preset" : "preset already exists"));
    return FALSE;
  }
  if(remove && !_check_keys(q,"operation instance name mode",err)) return FALSE;
  dt_presets_details_t d = { 0 };
  if(found && !dt_presets_get_details(name,op,version,&d))
  {
    *err = _ERR(API_E_NOT_FOUND,"name","preset no longer exists");
    return FALSE;
  }
  const int row = found ? d.rowid : -1;
  if(remove)
  {
    dt_presets_details_clear(&d);
    dt_presets_delete_unprotected_from_rowid(row);
    _key_str(b,"removed",name);
    return TRUE;
  }
  const char *settings = json_object_get_string_member_with_default(q,"settings","current");
  const gboolean keep = !strcmp(settings,"keep"), defaults = !strcmp(settings,"defaults");
  if((keep && create) || (defaults && order) || (!defaults && !keep && strcmp(settings,"current"))
     || (json_object_has_member(q,"match") && !_obj(q,"match")))
  {
    dt_presets_details_clear(&d);
    *err = _ERR(API_E_PARAMS,"settings","settings=current, defaults or keep (update only). match must be an object");
    return FALSE;
  }
  dt_presets_write_t p = {
    .operation=op, .op_version=version, .name=to,
    .description=json_object_get_string_member_with_default(q,"description",d.description ? d.description : ""),
    .model=d.model ? d.model : "%", .maker=d.maker ? d.maker : "%", .lens=d.lens ? d.lens : "%",
    .iso_min=d.iso_min ? g_ascii_strtod(d.iso_min,NULL) : 0,
    .iso_max=d.iso_max ? g_ascii_strtod(d.iso_max,NULL) : FLT_MAX,
    .exposure_min=d.exposure_min,.exposure_max=found ? d.exposure_max : FLT_MAX,
    .aperture_min=d.aperture_min,.aperture_max=found ? d.aperture_max : FLT_MAX,
    .focal_length_min=d.focal_length_min,.focal_length_max=found ? d.focal_length_max : FLT_MAX,
    .autoapply=json_object_get_boolean_member_with_default(q,"autoapply",d.autoapply),
    .filter=json_object_get_boolean_member_with_default(q,"filter",d.filter),
    .format=found ? d.format : 7, .iop=!keep, .enabled=order || m->enabled,
    .multi_name=order ? "" : m->multi_name, .multi_name_hand_edited=!order && m->multi_name_hand_edited
  };
  if(!_preset_rule(_obj(q,"match"),&p,err)) { dt_presets_details_clear(&d); return FALSE; }
  size_t size = 0;
  void *data = NULL;
  if(!keep && order)
  {
    p.op_params = data = dt_ioppr_serialize_iop_order_list(_cur->dev->iop_order_list,&size);
    p.op_params_size = size;
  }
  else if(!keep)
  {
    p.op_params = defaults ? NULL : m->params;
    p.op_params_size = defaults ? 0 : m->params_size;
    GList *forms = (m->flags() & IOP_FLAGS_NO_MASKS) ? NULL : m->dev->forms;
    if(forms && (m->blend_params->mask_mode & DEVELOP_MASK_FLEXI)
       && dt_masks_tree_has_pixel_forms(forms, m->blend_params->mask_id)
       && !_check_pixel_omission(q, b, op, err))
    {
      dt_presets_details_clear(&d);
      return FALSE;
    }
    p.blendop_params = data = dt_masks_blend_blob_encode(m->blend_params,forms,&size);
    p.blendop_params_size = size;
    p.blendop_version = dt_develop_blend_version();
  }
  dt_presets_write_to_rowid(row,&p);
  g_free(data);
  dt_presets_details_clear(&d);
  if(!dt_presets_exists(to,op,version))
  {
    *err = _ERR(API_E_PARAMS,"name","could not persist preset");
    return FALSE;
  }
  _key_str(b,"name",to);
  _key_bool(b,"autoapply",p.autoapply);
  _preset_details(b,op,version,to);
  return TRUE;
}

static gchar *_auto_preset(dt_iop_module_t *m)
{
  const dt_image_t *img = &m->dev->image_storage;
  const gboolean display = dt_is_display_referred();
  const char *workflow = !dt_image_is_matrix_correction_supported(img) ? "\t\n" :
    (display ? BUILTIN_PRESET("display-referred default") :
     (dt_is_scene_referred() ? BUILTIN_PRESET("scene-referred default") : "\t\n"));
  dt_presets_params_t p = { 0 };
  dt_presets_find_autoapply(m->op,m->version(),img,display,workflow,&p);
  gchar *result = g_strdup(p.name);
  dt_presets_params_clear(&p);
  return result;
}
