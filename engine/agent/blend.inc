static dt_masks_form_t *_blend_root(const dt_iop_module_t *m)
{
  return dt_masks_get_from_id(_cur->dev, dt_develop_blend_mask_group_id(m, m->blend_params));
}

static dt_iop_module_t *_editable_mask(JsonObject *params, gchar **err)
{
  dt_iop_module_t *m = _blend_module(params, err);
  if(!m || !_require_applicable(m, err)) return NULL;
  if(dt_develop_blend_mask_locked(m->blend_params))
  {
    *err = _ERR(API_E_PARAMS, "mask_lock", "mask locked. Use blend_set with mask_lock=false to unlock");
    return NULL;
  }
  return m;
}

static gboolean _has_parametric(const dt_masks_point_group_t *pt, const dt_masks_form_t *form,
                                 const dt_masks_form_t *owner, void *data)
{
  return form && (form->type & DT_MASKS_PARAMETRIC);
}

// Follow _blendif_change_blend_colorspace, including previous settings
// for this instance. A tree with channels in the old space needs an
// explicit edit first. Never silently delete an incompatible element.
static gboolean _switch_blend_space(dt_iop_module_t *m, dt_develop_blend_params_t *bp,
                                     JsonNode *v, gchar **err)
{
  int cs;
  const int base = dt_develop_blend_default_module_blend_colorspace(m);
  if(json_node_get_value_type(v) != G_TYPE_STRING
     || !_enum_parse(dt_develop_blend_colorspace_names, json_node_get_string(v), &cs)
     || (cs != DEVELOP_BLEND_CS_NONE && cs != base
         && (base == DEVELOP_BLEND_CS_RAW || (cs != DEVELOP_BLEND_CS_RGB_DISPLAY && cs != DEVELOP_BLEND_CS_RGB_SCENE))))
  {
    *err = _ERR(API_E_PARAMS, "colorspace", "choose default, RGB (scene), RGB (display), or the module's native space");
    return FALSE;
  }
  if(cs == DEVELOP_BLEND_CS_NONE) cs = base;
  if(cs == bp->blend_cst) return TRUE;
  if(dt_masks_group_walk(_cur->dev->forms, _blend_root(m), _has_parametric, NULL))
  {
    *err = _ERR(API_E_PARAMS, "colorspace", "detach the tree's parametric elements before switching colorspace");
    return FALSE;
  }
  dt_develop_blend_init_blendif_parameters(bp, cs);
  for(GList *l = g_list_nth(_cur->dev->history, MAX(0, _cur->dev->history_end - 1)); l; l = l->prev)
  {
    const dt_dev_history_item_t *item = l->data;
    const dt_develop_blend_params_t *old = item->blend_params;
    if(item->module != m || !old || old->blend_cst != cs) continue;
    bp->blend_mode = old->blend_mode;
    bp->blend_parameter = old->blend_parameter;
    bp->blendif = old->blendif;
    memcpy(bp->blendif_parameters, old->blendif_parameters, sizeof(bp->blendif_parameters));
    memcpy(bp->blendif_boost_factors, old->blendif_boost_factors, sizeof(bp->blendif_boost_factors));
    break;
  }
  return TRUE;
}

#include "mode_menu.inc"

// Walk precisely the runs offered for this blend colorspace. A legacy mode
// remains readable and can be kept on an existing edit.
static gboolean _blend_choices(JsonBuilder *b, int space, int selected)
{
  if(b)
  {
    json_builder_set_member_name(b,"blend_modes");
    json_builder_begin_array(b);
  }
  gboolean found = FALSE;
  for(const dt_blend_menu_range_t *r = _blend_menu; r->spaces; r++)
  {
    if(!(r->spaces & (1u << space))) continue;
    gboolean in_range = FALSE;
    for(const dt_introspection_type_enum_tuple_t *t = dt_develop_blend_mode_names; t->name; t++)
    {
      if(t->value == (int)r->first) in_range = TRUE;
      if(!in_range) continue;
      if(t->value == selected) found = TRUE;
      if(b) json_builder_add_string_value(b, _enum_label(t,t->value));
      if(t->value == (int)r->last) break;
    }
  }
  if(b) json_builder_end_array(b);
  return found;
}

static void _blend_options(JsonBuilder *b, dt_iop_module_t *m)
{
  const int base = dt_develop_blend_default_module_blend_colorspace(m);
  const int cst = m->blend_params->blend_cst;
  const int mode = m->blend_params->blend_mode & DEVELOP_BLEND_MODE_MASK;
  _key_bool(b,"legacy_mode",!_blend_choices(b,cst,mode));
  _key_bool(b,"blend_parameter_active",_blendif_blend_parameter_enabled(cst,mode));
  const gboolean drawn=!(m->flags() & IOP_FLAGS_NO_MASKS);
  _key_bool(b,"pixel_masks",drawn);
  json_builder_set_member_name(b,"shape_types");
  json_builder_begin_array(b);
  if(drawn)
  {
    const char *const shapes[]={"circle","ellipse","path","gradient","brush"};
    for(size_t i=0;i<G_N_ELEMENTS(shapes);i++) json_builder_add_string_value(b,shapes[i]);
  }
  if(cst!=DEVELOP_BLEND_CS_RAW) json_builder_add_string_value(b,"parametric");
  json_builder_add_string_value(b,"raster");
  json_builder_add_string_value(b,"group");
  json_builder_end_array(b);
  json_builder_set_member_name(b,"colorspaces");
  json_builder_begin_array(b);
  for(const dt_introspection_type_enum_tuple_t *t = dt_develop_blend_colorspace_names; t->name; t++)
    if(t->value == DEVELOP_BLEND_CS_NONE || t->value == base
       || (base != DEVELOP_BLEND_CS_RAW && (t->value == DEVELOP_BLEND_CS_RGB_DISPLAY || t->value == DEVELOP_BLEND_CS_RGB_SCENE)))
      json_builder_add_string_value(b,t->name);
  json_builder_end_array(b);
  const dt_introspection_type_enum_tuple_t *lists[] = { dt_develop_feathering_guide_names, dt_develop_combine_masks_names };
  for(int k=0;k<2;k++)
  {
    json_builder_set_member_name(b,k ? "combinations" : "feathering_guides");
    json_builder_begin_array(b);
    for(const dt_introspection_type_enum_tuple_t *t = lists[k]; t->name; t++)
      json_builder_add_string_value(b,_enum_label(t,t->value));
    json_builder_end_array(b);
  }
  json_builder_set_member_name(b,"limits");
  json_builder_begin_object(b);
  for(int k=0;_blend_floats[k].name;k++)
  {
    json_builder_set_member_name(b,_blend_floats[k].name);
    json_builder_begin_array(b);
    json_builder_add_double_value(b,_blend_floats[k].lo);
    json_builder_add_double_value(b,_blend_floats[k].hi);
    json_builder_end_array(b);
  }
  json_builder_end_object(b);
}
