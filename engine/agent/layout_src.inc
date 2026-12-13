#include "layout_api.inc"

GArray *dt_agent_layouts(void)
{
  GArray *list = g_array_new(FALSE, FALSE, sizeof(dt_agent_layout_t));
  GPtrArray *all = _flexi_builtins_get();
  for(guint i = 0; all && i < all->len; i++)
  {
    const _flexi_builtin_t *p = g_ptr_array_index(all, i);
    dt_agent_layout_t row = { p->id, p->name, p->description, (void *)p->nodes->data,
                              (const char *const *)p->keys->pdata, p->nodes->len };
    g_array_append_val(list, row);
  }
  for(GList *l = _flexi_user_presets(); l; l = l->next)
  {
    const _flexi_preset_t *p = l->data;
    dt_agent_layout_t row = { p->name, NULL, NULL, p->nodes, NULL, p->n };
    g_array_append_val(list, row);
  }
  return list;
}

gboolean dt_agent_save_layout(const char *name, dt_develop_t *dev, const dt_masks_form_t *group)
{
  if(!group)
  {
    _flexi_preset_delete_from_db(name);
    return !_flexi_preset_find(_flexi_user_presets(), name);
  }
  const dt_masks_point_group_t *head = dt_masks_group_marker(group);
  if(!head) return FALSE;
  g_autoptr(GArray) out = g_array_new(FALSE, FALSE, sizeof(dt_masks_layout_node_t));
  dt_masks_layout_node_t root = { .flexi_op = head->state & DT_MASKS_STATE_FLEXI_OP,
                                  .opacity = head->group_opacity, .parent = -1 };
  g_array_append_val(out, root);
  _flexi_layout_capture_nested(dev, out, group, 0, 1);
  _flexi_preset_save_to_db(name, (void *)out->data, out->len);
  const _flexi_preset_t *p = _flexi_preset_find(_flexi_user_presets(), name);
  return p && p->n == out->len && !memcmp(p->nodes, out->data, out->len * sizeof(root));
}
