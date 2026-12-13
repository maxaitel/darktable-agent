// A member belongs to its parent. Geometry belongs to the form and group
// settings to its marker. Always resolve both before modifying either.
static GList *_direct_member(dt_masks_form_t *group, dt_mask_id_t id)
{
  if(!group || !(group->type & DT_MASKS_GROUP)) return NULL;
  for(GList *l = group->points; l; l = l->next)
  {
    const dt_masks_point_group_t *p = l->data;
    if(!dt_masks_point_is_marker(p) && p->formid == id) return l;
  }
  return NULL;
}

static int _tree_depth(const dt_masks_form_t *group, dt_mask_id_t id, int depth)
{
  if(!group || depth > DT_MASKS_NESTING_MAX) return -1;
  if(group->formid == id) return depth;
  if(!(group->type & DT_MASKS_GROUP)) return -1;
  int max_depth = -1;
  for(const GList *l = group->points; l; l = l->next)
  {
    const dt_masks_point_group_t *p = l->data;
    if(dt_masks_point_is_marker(p)) continue;
    const int result = _tree_depth(dt_masks_get_from_id(_cur->dev, p->formid), id, depth + 1);
    if(result > max_depth) max_depth = result;
  }
  return max_depth;
}

static GList *_resolve_member(JsonObject *params, dt_masks_form_t *root, dt_mask_id_t id,
                              dt_masks_form_t **parent, gchar **err)
{
  const int pid = json_object_get_int_member_with_default(params, "parent", 0);
  GList *found = NULL;
  for(GList *l = _cur->dev->forms; l; l = l->next)
  {
    dt_masks_form_t *g = l->data;
    if(pid && g->formid != pid) continue;
    GList *hit = _direct_member(g, id);
    if(!hit || !_form_holds(_cur->dev, root, g->formid, 0)) continue;
    if(found)
    {
      *err = _ERRF(API_E_PARAMS, "parent", "form %d has multiple uses here. Supply parent from mask_list", id);
      return NULL;
    }
    *parent = g;
    found = hit;
  }
  if(!found) *err = _ERRF(API_E_NOT_FOUND, "formid", "no such member %d in this mask. See mask_list", id);
  return found;
}

static void _mask_history(dt_iop_module_t *m, JsonBuilder *b)
{
  dt_api_commit_blend_params(m, m->blend_params);
  dt_dev_add_masks_history_item_ext(_cur->dev, m, TRUE, TRUE);
  _cur->pipe_changed = _cur->dirty = TRUE;
  _key_int(b, "history_end", _cur->dev->history_end);
}

static const char *_kind(const dt_masks_form_t *form)
{
  return form->type & DT_MASKS_CIRCLE ? "circle" : form->type & DT_MASKS_ELLIPSE ? "ellipse"
       : form->type & DT_MASKS_GRADIENT ? "gradient" : form->type & DT_MASKS_PATH ? "path"
       : form->type & DT_MASKS_BRUSH ? "brush" : form->type & DT_MASKS_GROUP ? "group"
       : form->type & DT_MASKS_PARAMETRIC ? "parametric" : form->type & DT_MASKS_RASTER ? "raster"
       : form->type & DT_MASKS_OBJECT ? "object" : "other";
}

static void _mask_details(JsonBuilder *b, const dt_masks_form_t *form, const dt_masks_point_group_t *member)
{
  const dt_masks_point_group_t *mk = form->type & DT_MASKS_GROUP ? dt_masks_group_marker(form) : NULL;
  _key_int(b, "formid", form->formid);
  _key_str(b, "name", mk && mk->name[0] ? mk->name : form->name);
  _key_str(b, "type", _kind(form));
  if(member)
  {
    _key_int(b, "parent", member->parentid);
    _key_bool(b, "inverted", member->state & DT_MASKS_STATE_INVERSE);
  }
  if(mk)
  {
    _key_str(b, "operator", _flexi_op_name(mk->state));
    _key_bool(b, "invert_output", mk->state & DT_MASKS_STATE_OP_INVERT);
    _key_bool(b, "bypass", mk->state & DT_MASKS_STATE_OP_BYPASS);
    _key_float(b, "opacity", mk->group_opacity);
  }
  else if(member) _key_float(b, "opacity", member->opacity);
  _key_bool(b, "active", member ? !(member->state & (DT_MASKS_STATE_DISABLE | DT_MASKS_STATE_HIDDEN))
                                 : mk && !(mk->state & DT_MASKS_STATE_OP_BYPASS));
  const dt_masks_refinement_t *r = mk ? &mk->refinement : member ? &member->refinement : NULL;
  if(r && r->enabled)
  {
    json_builder_set_member_name(b, "refine");
    json_builder_begin_object(b);
    _key_float(b, "details", r->details);
    _key_float(b, "feathering_radius", r->feathering_radius);
    _key_str(b, "feathering_guide", _enum_label(dt_develop_feathering_guide_names, r->feathering_guide));
    _key_float(b, "blur_radius", r->blur_radius);
    _key_float(b, "brightness", r->brightness);
    _key_float(b, "contrast", r->contrast);
    json_builder_end_object(b);
  }
}

static gboolean _refine_element(dt_iop_module_t *m, JsonNode *node, dt_masks_refinement_t *r,
                                gboolean group, gchar **err)
{
  if(JSON_NODE_HOLDS_NULL(node) || (json_node_get_value_type(node)==G_TYPE_BOOLEAN && !json_node_get_boolean(node)))
  {
    memset(r, 0, sizeof(*r));
    return TRUE;
  }
  if(!JSON_NODE_HOLDS_OBJECT(node) || !json_object_get_size(json_node_get_object(node)))
  {
    *err = _ERR(API_E_PARAMS, "refine", "refine needs settings or false to clear");
    return FALSE;
  }
  JsonObject *fields = json_node_get_object(node);
  if(!_check_keys(fields, "details feathering_radius feathering_guide blur_radius brightness contrast", err))
    return FALSE;
  dt_develop_blend_params_t bp = *m->blend_params;
#define COPY_REFINEMENT(a, b) do { \
  (a).details = (b).details; (a).feathering_radius = (b).feathering_radius; \
  (a).feathering_guide = (b).feathering_guide; (a).blur_radius = (b).blur_radius; \
  (a).brightness = (b).brightness; (a).contrast = (b).contrast; } while(0)
  COPY_REFINEMENT(bp, *r);
  if(!r->enabled) bp.feathering_guide = DEVELOP_MASK_GUIDE_IN_AFTER_BLUR;
  if(!_blend_values(m, fields, &bp, err)) return FALSE;
  COPY_REFINEMENT(*r, bp);
#undef COPY_REFINEMENT
  r->enabled = group ? DT_MASKS_REFINE_GROUP : DT_MASKS_REFINE_ELEMENT;
  return TRUE;
}

static gboolean _member_fields(dt_iop_module_t *m, JsonObject *params, dt_masks_form_t *form,
                                dt_masks_point_group_t *member, dt_masks_point_group_t *mk, gchar **err)
{
  if(!mk && (json_object_has_member(params,"operator") || json_object_has_member(params,"bypass")
             || json_object_has_member(params,"invert_output")))
  {
    *err = _ERR(API_E_PARAMS, "formid", "operator, bypass and invert_output belong to a group");
    return FALSE;
  }
  if(!member && json_object_has_member(params,"inverted"))
  {
    *err = _ERR(API_E_PARAMS, "inverted", "use invert_output on the root group");
    return FALSE;
  }
  if(json_object_has_member(params, "name"))
  {
    const char *name = json_object_get_string_member_with_default(params, "name", NULL);
    if(!name || !name[0] || strlen(name) >= sizeof(form->name) || (mk && strlen(name) >= sizeof(mk->name)))
    {
      *err = _ERR(API_E_PARAMS, "name", "missing or too long mask name");
      return FALSE;
    }
  }
  const char *keys[] = { "active", "bypass", "invert_output", "inverted" };
  for(int i = 0; i < 4; i++)
  {
    JsonNode *v = json_object_get_member(params, keys[i]);
    if(!v) continue;
    if(json_node_get_value_type(v) != G_TYPE_BOOLEAN)
    {
      *err = _ERRF(API_E_PARAMS, "formid", "%s expects true or false", keys[i]);
      return FALSE;
    }
    const gboolean enabled = json_node_get_boolean(v);
    if(i == 0 && member)
    {
      member->state &= ~(DT_MASKS_STATE_DISABLE | DT_MASKS_STATE_HIDDEN);
      if(!enabled) member->state |= DT_MASKS_STATE_DISABLE;
    }
    else
    {
      int *state = i == 3 ? &member->state : &mk->state;
      const int flag = i == 3 ? DT_MASKS_STATE_INVERSE : i == 2 ? DT_MASKS_STATE_OP_INVERT : DT_MASKS_STATE_OP_BYPASS;
      *state = (i == 0 ? !enabled : enabled) ? *state | flag : *state & ~flag;
    }
  }
  if(json_object_has_member(params, "operator"))
  {
    int op = _combine_state(json_object_get_string_member_with_default(params, "operator", ""));
    if(op < 0)
    {
      *err = _ERR(API_E_PARAMS, "operator", "group operator: " API_COMBINE_NAMES);
      return FALSE;
    }
    mk->state = (mk->state & ~DT_MASKS_STATE_FLEXI_OP) | _flexi_op(op);
  }
  JsonNode *v = json_object_get_member(params, "opacity");
  if(v)
  {
    if(!_in_range(v, 0, 1))
    {
      *err = _ERR(API_E_PARAMS, "opacity", "opacity must be in 0..1");
      return FALSE;
    }
    if(mk) mk->group_opacity = json_node_get_double(v);
    else member->opacity = json_node_get_double(v);
  }
  v = json_object_get_member(params, "refine");
  if(v && !_refine_element(m, v, mk ? &mk->refinement : &member->refinement, mk != NULL, err)) return FALSE;
  return TRUE;
}
