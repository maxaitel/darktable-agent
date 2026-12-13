// Blend tree leaves. Reuse the same native range and source validation
// as blend_set, including channel display units and pipeline order.
static dt_masks_form_t *_blend_element(dt_iop_module_t *m, JsonObject *sh, const gboolean raster,
                                       const dt_masks_point_parametric_t *old, gchar **err)
{
  if(!m) return NULL;
  const char *field = raster ? "raster_source" : "parametric";
  JsonObject *value = _obj(sh, field);
  JsonNode *disabled = json_object_get_member(sh, "disabled_ranges");
  if(disabled && (raster || !_in_range(disabled,0,3) || json_node_get_value_type(disabled) != G_TYPE_INT64))
  {
    *err = _ERR(API_E_PARAMS, "disabled_ranges", "use 0 (neither), 1 (input), 2 (output) or 3 (both)");
    return NULL;
  }
  if((!value || !json_object_get_size(value)) && !(old && disabled && !json_object_has_member(sh,field)))
  {
    *err = _ERRF(API_E_PARAMS, "shape", "missing %s", field);
    return NULL;
  }
  dt_develop_blend_params_t bp = { 0 };
  dt_develop_blend_init_blend_parameters(&bp, m->blend_params->blend_cst);
  JsonObject *fields = json_object_new();
  if(old)
  {
    bp.blendif = old->blendif;
    memcpy(bp.blendif_parameters, old->blendif_parameters, sizeof(old->blendif_parameters));
    memcpy(bp.blendif_boost_factors, old->blendif_boost_factors, sizeof(old->blendif_boost_factors));
  }
  if(value) json_object_set_object_member(fields, field, json_object_ref(value));
  const gboolean ok = _blend_values(m, fields, &bp, err);
  json_object_unref(fields);
  if(!ok) return NULL;
  dt_masks_form_t *form = NULL;
  if(raster)
  {
    form = dt_masks_create(DT_MASKS_RASTER);
    dt_masks_point_raster_t *r = calloc(1, sizeof(*r));
    g_strlcpy(r->source, bp.raster_mask_source, sizeof(r->source));
    r->instance = bp.raster_mask_instance;
    r->id = bp.raster_mask_id;
    form->points = g_list_append(NULL, r);
  }
  else
  {
    // The darkroom makes one element per channel. Input and output
    // ranges of that channel are both allowed on the same element.
    const dt_iop_gui_blendif_channel_t *table = dt_develop_blendif_channels_for_csp(bp.blend_cst);
    int channel = -1;
    for(int k = 0; table && table[k].label; k++)
    {
      const uint32_t mask = (1u << table[k].param_channels[0]) | (1u << table[k].param_channels[1]);
      if(!(bp.blendif & mask)) continue;
      if(channel >= 0)
      {
        *err = _ERR(API_E_PARAMS, "parametric", "use one channel per element, e.g. R_in and R_out");
        return NULL;
      }
      channel = k;
    }
    if(channel < 0 && old) channel = old->channel;
    if(channel < 0)
    {
      *err = _ERR(API_E_PARAMS, "parametric", "supply an active channel range, e.g. g_in");
      return NULL;
    }
    form = dt_masks_create(DT_MASKS_PARAMETRIC);
    dt_masks_point_parametric_t *p = calloc(1, sizeof(*p));
    p->colorspace = bp.blend_cst;
    p->channel = channel;
    p->disabled = disabled ? json_node_get_int(disabled) : old ? old->disabled : 0;
    p->blendif = bp.blendif;
    memcpy(p->blendif_parameters, bp.blendif_parameters, sizeof(p->blendif_parameters));
    memcpy(p->blendif_boost_factors, bp.blendif_boost_factors, sizeof(p->blendif_boost_factors));
    form->points = g_list_append(NULL, p);
  }
  return form;
}

static void _add_element(JsonBuilder *b, const dt_masks_form_t *form)
{
  if(form->type & DT_MASKS_PARAMETRIC)
  {
    const dt_masks_point_parametric_t *p = form->points->data;
    dt_develop_blend_params_t bp = { 0 };
    bp.blend_cst = p->colorspace;
    bp.blendif = p->blendif;
    memcpy(bp.blendif_parameters, p->blendif_parameters, sizeof(bp.blendif_parameters));
    memcpy(bp.blendif_boost_factors, p->blendif_boost_factors, sizeof(bp.blendif_boost_factors));
    _key_str(b, "colorspace", _enum_label(dt_develop_blend_colorspace_names, bp.blend_cst));
    if(_channels_of(&bp))
    {
      _add_ranges(b, &bp);
      const dt_iop_gui_blendif_channel_t *table = dt_develop_blendif_channels_for_csp(p->colorspace);
      for(int i = 0; table && table[i].label; i++)
        if(i == p->channel)
          for(const _channel_t *c = _channels_of(&bp); c->name; c++)
            if(c->index == table[i].param_channels[0]) _key_str(b, "channel", c->name);
    }
    _key_int(b, "disabled_ranges", p->disabled);
  }
  else if(form->type & DT_MASKS_RASTER)
  {
    const dt_masks_point_raster_t *r = form->points->data;
    json_builder_set_member_name(b, "raster_source");
    json_builder_begin_object(b);
    _key_str(b, "operation", r->source);
    _key_int(b, "instance", r->instance);
    _key_int(b, "id", r->id);
    json_builder_end_object(b);
  }
}

static gboolean _tree_can_use(dt_iop_module_t *m, const dt_masks_form_t *form, int depth, gchar **err)
{
  if(!form || depth > DT_MASKS_NESTING_MAX || (form->type & (DT_MASKS_CLONE | DT_MASKS_NON_CLONE)))
  {
    *err = _ERR(API_E_PARAMS, "formid", "invalid mask or more than eight nested levels");
    return FALSE;
  }
  if(form->type & DT_MASKS_GROUP)
  {
    for(GList *l = form->points; l; l = l->next)
    {
      const dt_masks_point_group_t *gp = l->data;
      if(!dt_masks_point_is_marker(gp)
         && !_tree_can_use(m, dt_masks_get_from_id(_cur->dev, gp->formid), depth+1, err)) return FALSE;
    }
  }
  else if(form->type & DT_MASKS_PARAMETRIC)
  {
    const dt_masks_point_parametric_t *p = form->points->data;
    if(p->colorspace != m->blend_params->blend_cst)
    {
      *err = _ERR(API_E_PARAMS, "formid", "parametric element has a different blend colorspace");
      return FALSE;
    }
  }
  else if(form->type & DT_MASKS_RASTER)
  {
    const dt_masks_point_raster_t *r = form->points->data;
    dt_iop_module_t *src = dt_iop_get_module_by_op_priority(_cur->dev->iop, r->source, r->instance);
    if(!src || src->iop_order >= m->iop_order)
    {
      *err = _ERR(API_E_PARAMS, "formid", "raster source must precede the target");
      return FALSE;
    }
  }
  else if(m->flags() & IOP_FLAGS_NO_MASKS)
  {
    *err = _ERR(API_E_PARAMS, "shape", "this module accepts parametric and raster blend elements only");
    return FALSE;
  }
  return TRUE;
}

static gboolean _can_attach(dt_iop_module_t *m, const dt_masks_form_t *form, JsonObject *params, gchar **err)
{
  dt_masks_form_t *root = _blend_root(m);
  const dt_mask_id_t to = json_object_get_int_member_with_default(params, "to", 0);
  dt_masks_form_t *dest = to ? dt_masks_get_from_id(_cur->dev, to) : root;
  const int depth = to ? _tree_depth(root, to, 0) : 0;
  if((json_object_has_member(params, "to") && (!to || depth < 0 || !dest || !(dest->type & DT_MASKS_GROUP)
      || !dt_masks_group_marker(dest) || json_object_has_member(params, "combine")))
     || _direct_member(dest, form->formid))
  {
    *err = _ERR(API_E_PARAMS, "to", "select a group without a duplicate. Set its operator via mask_set instead of combine");
    return FALSE;
  }
  if(to && (form->type & DT_MASKS_GROUP) && _tree_depth(form, to, 0) >= 0)
  {
    *err = _ERR(API_E_PARAMS, "to", "destination would introduce a cycle");
    return FALSE;
  }
  if(root && json_object_has_member(params, "combine") && g_list_length(root->points) > 2)
  {
    const int op = _combine_state(json_object_get_string_member_with_default(params,"combine",""));
    const dt_masks_point_group_t *mk = dt_masks_group_marker(root);
    if(mk && (mk->state & DT_MASKS_STATE_FLEXI_OP) != _flexi_op(op) && !_tree_can_use(m, root, 1, err))
      return FALSE;
  }
  return _tree_can_use(m, form, depth + 1, err);
}
