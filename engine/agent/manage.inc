// Structural edits operate on existing members. Do all validation before
// changing the list. Each command is one mask history item.
static int _member_count(dt_masks_form_t *group)
{
  return g_list_length(group->points) - (dt_masks_group_marker(group) ? 1 : 0);
}

static int _references(dt_masks_form_t *form)
{
  int refs = 0;
  for(GList *l = _cur->dev->iop; l; l = l->next)
  {
    dt_iop_module_t *m = l->data;
    if(m->blend_params && (m->blend_params->mask_id == form->formid
                           || m->blend_params->blend_mask_id == form->formid)) refs++;
  }
  for(GList *l = _cur->dev->forms; l; l = l->next)
    if(_direct_member(l->data, form->formid)) refs++;
  return refs;
}

static gboolean _mask_library(JsonObject *params, JsonBuilder *b, gchar **err)
{
  json_builder_set_member_name(b, "forms");
  json_builder_begin_array(b);
  for(GList *l = _cur->dev->forms; l; l = l->next)
  {
    dt_masks_form_t *form = l->data;
    if(form->type & (DT_MASKS_CLONE | DT_MASKS_NON_CLONE)) continue;
    const int refs = _references(form);
    if(refs && json_object_get_boolean_member_with_default(params, "unused", FALSE)) continue;
    json_builder_begin_object(b);
    _key_int(b, "formid", form->formid);
    _key_str(b, "type", _kind(form));
    _key_str(b, "name", form->name);
    _key_int(b, "references", refs);
    if(form->type & DT_MASKS_GROUP)
    {
      json_builder_set_member_name(b, "members");
      _add_group_shapes(b, form, 0);
    }
    else _add_shape_geometry(b, form);
    json_builder_end_object(b);
  }
  json_builder_end_array(b);
  return TRUE;
}

static gboolean _mask_forget(JsonObject *params, JsonBuilder *b, gchar **err)
{
  dt_develop_t *dev = _cur->dev;
  const dt_mask_id_t id = json_object_get_int_member_with_default(params, "formid", 0);
  dt_masks_form_t *form = dt_masks_get_from_id(dev, id);
  if(!form || _references(form) || (form->type & (DT_MASKS_CLONE | DT_MASKS_NON_CLONE)))
  {
    *err = _ERR(API_E_PARAMS, "formid", "choose a detached form from mask_library unused=true");
    return FALSE;
  }
  // The default manager lookup uses the GUI's develop object, not this
  // session. Record a disabled, mask-only item in the image being edited.
  dt_iop_module_t *manager = dt_iop_get_module_by_op_priority(dev->iop, "mask_manager", 0);
  if(!manager)
  {
    *err = _ERR(API_E_UNAVAILABLE, "formid", "the image has no mask manager");
    return FALSE;
  }
  dev->forms = g_list_remove(dev->forms, form);
  dt_masks_free_form(form);
  dt_dev_add_masks_history_item_ext(dev, manager, FALSE, TRUE);
  _cur->dirty = _cur->pipe_changed = TRUE;
  _key_int(b, "removed", id);
  return TRUE;
}

static gboolean _mask_manage(JsonObject *params, JsonBuilder *b, gchar **err)
{
  dt_iop_module_t *m = _editable_mask(params, err);
  if(!m) return FALSE;
  dt_develop_t *dev = _cur->dev;
  dt_masks_form_t *root = _blend_root(m), *parent = NULL;
  const char *mode = json_object_get_string_member_with_default(params, "mode", "");
  const dt_mask_id_t id = json_object_get_int_member_with_default(params, "formid", 0);
  const gboolean independent = !strcmp(mode, "unlink"), copy = !strcmp(mode, "copy");
  const gboolean group = !strcmp(mode, "group"), ungroup = !strcmp(mode, "ungroup");
  if(!root || !dt_masks_group_marker(root) || !(independent || copy || group || ungroup || !strcmp(mode, "move")))
  {
    *err = _ERR(API_E_PARAMS,"mode","expected a mask and move, copy, unlink, group or ungroup");
    return FALSE;
  }
  if(independent && id == root->formid)
  {
    const dt_mask_id_t nid = dt_masks_form_copy(dev, id);
    if(!dt_is_valid_maskid(nid)) return FALSE;
    dt_develop_blend_set_mask_group_id(m, m->blend_params, nid);
    _key_int(b, "formid", nid);
    _mask_history(m, b);
    return TRUE;
  }
  GList *hit = _resolve_member(params, root, id, &parent, err);
  if(!hit) return FALSE;
  dt_masks_point_group_t *pt = hit->data;
  dt_masks_form_t *form = dt_masks_get_from_id(dev, id);
  if(!form || !dt_masks_group_marker(parent)) return FALSE;
  const int old_index = g_list_position(parent->points, hit) - 1;
  const dt_mask_id_t to = json_object_get_int_member_with_default(params, "to", parent->formid);
  dt_masks_form_t *dest = dt_masks_get_from_id(dev, to);
  const int depth = _tree_depth(root, to, 0);
  if(!dest || !(dest->type & DT_MASKS_GROUP) || !dt_masks_group_marker(dest) || depth < 0
     || _form_holds(dev, form, to, 0) || (parent != dest && !copy && _direct_member(dest, id)))
  {
    *err = _ERR(API_E_PARAMS,"to","destination must be a group here without a cycle or duplicate");
    return FALSE;
  }
  if((group || ungroup || independent) && (json_object_has_member(params, "to") || json_object_has_member(params, "index")))
  {
    *err = _ERR(API_E_PARAMS, "to", "only move and copy have a destination or index");
    return FALSE;
  }
  if(!group && (json_object_has_member(params, "count") || json_object_has_member(params, "operator")))
  {
    *err = _ERR(API_E_PARAMS, "count", "only group takes count and operator");
    return FALSE;
  }
  const int limit = _member_count(dest) - (!copy && parent == dest);
  const int index = json_object_get_int_member_with_default(params, "index", limit);
  if(index < 0 || index > limit)
  {
    *err = _ERRF(API_E_PARAMS,"index","choose a zero-based index in 0..%d", limit);
    return FALSE;
  }
  dt_mask_id_t result = id;
  if(group)
  {
    const int count = json_object_get_int_member_with_default(params, "count", 1);
    const int op = _combine_state(json_object_get_string_member_with_default(params, "operator", "union"));
    if(count < 1 || count > _member_count(parent)-old_index || op < 0)
    {
      *err = _ERR(API_E_PARAMS, "count", "choose an operator and a contiguous range starting at formid");
      return FALSE;
    }
    GList *l = hit;
    for(int i = 0; i < count; i++, l = l->next)
    {
      const dt_masks_point_group_t *child = l->data;
      if(!_tree_can_use(m, dt_masks_get_from_id(dev, child->formid), depth+2, err)) return FALSE;
    }
    dt_masks_form_t *sub = _flexi_group_new(dev, _flexi_op(op));
    _name_group(dev, sub);
    dev->forms = g_list_append(dev->forms, sub);
    for(int i = 0; i < count; i++)
    {
      GList *next = hit->next;
      dt_masks_point_group_t *child = hit->data;
      child->parentid = sub->formid;
      sub->points = g_list_append(sub->points, child);
      parent->points = g_list_delete_link(parent->points, hit);
      hit = next;
    }
    result = sub->formid;
    dt_masks_point_group_t *ref = _flexi_member(result);
    ref->parentid = parent->formid;
    parent->points = g_list_insert(parent->points, ref, old_index+1);
  }
  else if(ungroup)
  {
    if(!(form->type & DT_MASKS_GROUP) || !dt_masks_group_marker(form))
    {
      *err = _ERR(API_E_PARAMS, "formid", "ungroup requires a nested group");
      return FALSE;
    }
    for(GList *l = form->points->next; l; l = l->next)
      if(_direct_member(parent, ((dt_masks_point_group_t *)l->data)->formid))
      {
        *err = _ERR(API_E_PARAMS, "formid", "ungroup would duplicate a sibling. Unlink first");
        return FALSE;
      }
    // The original group may also be shared by another module. Replace
    // this use by copies of its membership records, keeping geometry linked.
    for(GList *l = form->points->next; l; l = l->next)
    {
      dt_masks_point_group_t *child = malloc(sizeof(*child));
      *child = *(dt_masks_point_group_t *)l->data;
      child->parentid = parent->formid;
      parent->points = g_list_insert_before(parent->points, hit, child);
    }
    parent->points = g_list_delete_link(parent->points, hit);
    free(pt);
    result = parent->formid;
  }
  else
  {
    if(!_tree_can_use(m, form, depth+1, err)) return FALSE;
    if(copy || independent)
    {
      result = dt_masks_form_copy(dev, id);
      if(!dt_is_valid_maskid(result)) return FALSE;
      if(copy)
      {
        dt_masks_point_group_t *newpt = malloc(sizeof(*newpt));
        *newpt = *pt;
        pt = newpt;
      }
      pt->formid = result;
    }
    if(!independent)
    {
      if(!copy) parent->points = g_list_delete_link(parent->points, hit);
      pt->parentid = dest->formid;
      dest->points = g_list_insert(dest->points, pt, index+1);
    }
  }
  _key_int(b, "formid", result);
  _key_int(b, "parent", dest->formid);
  _mask_history(m, b);
  return TRUE;
}

// Replace the geometry of multiple forms as one history item. The client
// expresses a transform in rendered pixels, then converts all points back
// through the pipeline. No partial change on malformed geometry.
static gboolean _mask_batch(JsonObject *params, JsonBuilder *b, gchar **err)
{
  dt_iop_module_t *m = _editable_mask(params, err);
  if(!m) return FALSE;
  JsonArray *items = _arr(params, "forms");
  const int count = items ? json_array_get_length(items) : 0;
  if(!count)
  {
    *err = _ERR(API_E_PARAMS,"formid","no movable shapes in the selection");
    return FALSE;
  }
  dt_masks_form_t **old = g_new0(dt_masks_form_t *,count);
  dt_masks_form_t **next = g_new0(dt_masks_form_t *,count);
  for(int i = 0; i < count && !*err; i++)
  {
    JsonObject *item = json_array_get_object_element(items,i);
    JsonObject *shape = _obj(item,"shape");
    const int id = item ? json_object_get_int_member_with_default(item,"formid",0) : 0;
    old[i] = dt_masks_get_from_id(_cur->dev, id);
    if(!old[i] || !(old[i]->type & (_RT_SHAPES | DT_MASKS_GRADIENT))
       || !_form_holds(_cur->dev, _blend_root(m), id, 0) || !shape
       || strcmp(_kind(old[i]),json_object_get_string_member_with_default(shape,"type","")))
    {
      *err = _ERRF(API_E_PARAMS, "forms", "invalid shape %d",id);
      break;
    }
    next[i] = _shape_form(m,shape,0,err);
    if(!next[i] && !*err) *err = _ERR(API_E_PARAMS,"shape","invalid geometry");
  }
  for(int i = 0; i < count; i++)
  {
    if(!*err)
    {
      GList *points = old[i]->points;
      old[i]->points = next[i]->points;
      next[i]->points = points;
    }
    if(next[i]) dt_masks_free_form(next[i]);
  }
  g_free(old);
  g_free(next);
  if(*err) return FALSE;
  _key_int(b, "transformed",count);
  _mask_history(m,b);
  return TRUE;
}
