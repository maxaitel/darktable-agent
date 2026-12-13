// Presets carry the shape of the tree and its group controls. Individual
// forms, refinements and raster references never travel in a layout.
#include "layout_api.inc"

static const dt_agent_layout_t *_layout_find(GArray *rows, const char *name)
{
  for(guint i = 0; name && i < rows->len; i++)
  {
    const dt_agent_layout_t *p = &g_array_index(rows, dt_agent_layout_t, i);
    if(!strcmp(name, p->name)) return p;
  }
  return NULL;
}

static gboolean _layout_fits(const dt_agent_layout_t *p, const int depth)
{
  if(!p || depth < 0 || p->n <= 0 || p->nodes[0].parent != -1) return FALSE;
  for(int i = 0; i < p->n; i++)
  {
    int d = depth;
    for(int j = i; j; j = p->nodes[j].parent)
      if(p->nodes[j].parent < 0 || p->nodes[j].parent >= j || ++d > DT_MASKS_NESTING_MAX)
        return FALSE;
    if(d > DT_MASKS_NESTING_MAX || !(p->nodes[i].opacity >= 0 && p->nodes[i].opacity <= 1))
      return FALSE;
  }
  return TRUE;
}

// The desktop's tree helpers use the active window. Build with the session's
// develop context so two open images never share a form or marker.
static dt_masks_form_t *_layout_build(dt_develop_t *dev, dt_masks_form_t *target,
                                      const dt_agent_layout_t *p, gboolean add, gboolean merge)
{
  g_autofree dt_masks_form_t **groups = g_new(dt_masks_form_t *, p->n);
  groups[0] = target;
  for(int i = 0; i < p->n; i++)
  {
    const dt_masks_layout_node_t *node = &p->nodes[i];
    if(i || add)
    {
      dt_masks_form_t *parent = i ? groups[node->parent] : target;
      dt_masks_form_t *sub = groups[i] = _flexi_group_new(dev, node->flexi_op);
      _name_group(dev, sub);
      dev->forms = g_list_append(dev->forms, sub);
      dt_masks_point_group_t *member = _flexi_member(sub->formid);
      member->parentid = parent->formid;
      parent->points = g_list_append(parent->points, member);
      dt_strlcpy_to_fixed(dt_masks_group_marker(sub)->name, i ? node->name : (p->label ? p->label : p->name),
                          sizeof(member->name));
    }
    if(i || !merge)
    {
      dt_masks_point_group_t *head = dt_masks_group_marker(groups[i]);
      head->state = (head->state & ~DT_MASKS_STATE_FLEXI_OP) | (node->flexi_op & DT_MASKS_STATE_FLEXI_OP);
      head->group_opacity = node->opacity;
      dt_strlcpy_to_fixed(head->preset_note, p->keys ? p->keys[i] : "", sizeof(head->preset_note));
    }
  }
  return groups[0];
}

static const char *_layout_name(const char *value)
{
  return value && g_str_has_prefix(value, "user:") ? value + 5 : value;
}

static void _layout_initial(dt_masks_form_t *group)
{
  g_autofree char *def = dt_conf_get_string(DT_AGENT_DEFAULT_LAYOUT);
  g_autoptr(GArray) rows = dt_agent_layouts();
  const dt_agent_layout_t *p = _layout_find(rows, _layout_name(def));
  if(_layout_fits(p, 0)) _layout_build(_cur->dev, group, p, FALSE, FALSE);
}

static gboolean _mask_layout(JsonObject *params, JsonBuilder *b, gchar **err)
{
  const char *mode = json_object_get_string_member_with_default(params, "mode", "list");
  const char *name = json_object_get_string_member_with_default(params, "name", NULL);
  const char *policy = json_object_get_string_member_with_default(params, "policy", "merge");
  g_autofree char *def = dt_conf_get_string(DT_AGENT_DEFAULT_LAYOUT);
  g_autoptr(GArray) rows = dt_agent_layouts();
  const dt_agent_layout_t *p = _layout_find(rows, name);
  if(!strcmp(mode, "list"))
  {
    _key_str(b, "default", _layout_name(def));
    json_builder_set_member_name(b, "layouts");
    json_builder_begin_array(b);
    for(guint i = 0; i < rows->len; i++)
    {
      const dt_agent_layout_t *row = &g_array_index(rows, dt_agent_layout_t, i);
      if(name && p != row) continue;
      json_builder_begin_object(b);
      _key_str(b, "name", row->name);
      _key_bool(b, "builtin", row->label != NULL);
      if(row->label) _key_str(b, "label", row->label);
      if(row->description) _key_str(b, "description", row->description);
      json_builder_set_member_name(b, "groups");
      json_builder_begin_array(b);
      for(int j = 0; j < row->n; j++)
      {
        const dt_masks_layout_node_t *node = &row->nodes[j];
        json_builder_begin_object(b);
        _key_int(b, "parent", node->parent);
        _key_str(b, "name", node->name);
        _key_str(b, "operator", _flexi_op_name(node->flexi_op));
        _key_float(b, "opacity", node->opacity);
        json_builder_end_object(b);
      }
      json_builder_end_array(b);
      json_builder_end_object(b);
    }
    json_builder_end_array(b);
    return TRUE;
  }

  const gboolean apply = !strcmp(mode, "apply"), create = !strcmp(mode, "save");
  const gboolean update = !strcmp(mode, "update"), remove = !strcmp(mode, "delete");
  const gboolean set_default = !strcmp(mode, "default");
  if(!apply && !create && !update && !remove && !set_default)
  {
    *err = _ERR(API_E_PARAMS, "mode", "use list, save, update, delete, default or apply");
    return FALSE;
  }
  if(!name || !*name || strlen(name) > 127 || g_str_has_prefix(name, "user:")
     || (create && p) || (!create && !p) || ((update || remove) && p->label))
  {
    *err = _ERR(API_E_PARAMS, "name", "choose a layout from mode=list, a fresh name to save, or a user layout to update/delete");
    return FALSE;
  }
  if(!apply && json_object_has_member(params, "policy"))
  {
    *err = _ERR(API_E_PARAMS, "policy", "only apply takes a policy");
    return FALSE;
  }
  dt_develop_t *dev = _cur->dev;
  _key_str(b, "name", name);
  if(set_default)
  {
    g_autofree char *id = p->label ? g_strdup(name) : g_strconcat("user:", name, NULL);
    dt_conf_set_string(DT_AGENT_DEFAULT_LAYOUT, id);
    return TRUE;
  }
  if(remove)
  {
    if(!dt_agent_save_layout(name, dev, NULL)) goto failed;
    if(!g_strcmp0(name, _layout_name(def))) dt_conf_set_string(DT_AGENT_DEFAULT_LAYOUT, "drawn");
    return TRUE;
  }

  dt_iop_module_t *m = _editable_mask(params, err);
  if(!m) return FALSE;
  dt_masks_form_t *root = _blend_root(m);
  const int id = json_object_get_int_member_with_default(params, "formid", 0);
  dt_masks_form_t *target = id ? dt_masks_get_from_id(dev, id) : root;
  const int depth = id ? _tree_depth(root, id, 0) : 0;
  if(depth < 0 || (!target && !apply) || (target && (!(target->type & DT_MASKS_GROUP) || !dt_masks_group_marker(target))))
  {
    *err = _ERR(API_E_PARAMS, "formid", "choose a mask group from mask_list");
    return FALSE;
  }
  if(!apply)
  {
    if(!dt_agent_save_layout(name, dev, target)) goto failed;
    return TRUE;
  }

  const gboolean add = !strcmp(policy, "add"), replace = !strcmp(policy, "replace");
  if((!add && !replace && strcmp(policy, "merge")) || !_layout_fits(p, depth + add))
  {
    *err = _ERR(API_E_PARAMS, "policy", "use merge, replace or add within eight nesting levels");
    return FALSE;
  }
  if(!root) target = dt_masks_module_group_create(dev, m);
  if(replace && target->points->next)
  {
    GList *members = target->points->next;
    members->prev = target->points->next = NULL;
    g_list_free_full(members, free);
  }
  target = _layout_build(dev, target, p, add, root && !add && !replace);
  dt_api_commit_blend_params(m, m->blend_params);
  m->blend_params->mask_mode |= DEVELOP_MASK_ENABLED | DT_API_MASK_DRAWN;
  m->enabled = TRUE;
  _key_int(b, "formid", target->formid);
  _mask_history(m, b);
  return TRUE;

failed:
  *err = _ERR(API_E_PARAMS, "name", "could not persist mask layout");
  return FALSE;
}
