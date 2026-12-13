// Compare with the preceding step of this instance, or its image defaults.
// Use the same reflection as the picker reports. Non-scalar data changes
// (including a new forms snapshot) are flagged separately.
static void _history_delta(JsonBuilder *b, GList *item, int index)
{
  const dt_dev_history_item_t *h = item->data, *prev = NULL;
  if(!h->module || !h->params) return;
  for(GList *l = item->prev; l; l = l->prev)
  {
    index--;
    const dt_dev_history_item_t *candidate = l->data;
    if(candidate->module == h->module && candidate->params)
    {
      prev = candidate;
      break;
    }
  }
  const dt_iop_module_t *m = h->module;
  dt_iop_params_t *initial = prev ? prev->params : m->default_params;
  const dt_develop_blend_params_t *blend = prev ? prev->blend_params : m->default_blendop_params;
  _key_int(b, "previous", prev ? index : -1);
  _key_bool(b, "was_enabled", prev ? prev->enabled : m->default_enabled);
  _key_bool(b, "forms_snapshot", dt_dev_history_has_mask_snapshot(h));
  if(h->blend_params && blend)
    _key_bool(b, "blend_changed", memcmp(blend,h->blend_params,sizeof(*blend)) != 0);
  if(!initial) return;
  const gboolean changed = memcmp(initial,h->params,m->params_size) != 0;
  _key_bool(b, "parameters_changed", changed);
  if(!changed || !_agent_fields(m)) return;
  dt_iop_module_t at = *m;
  for(int i = 0; i < 2; i++)
  {
    at.params = i ? h->params : initial;
    JsonNode *result = _changed_settings(&at, i ? initial : h->params);
    json_builder_set_member_name(b, i ? "after" : "before");
    json_builder_add_value(b, json_node_copy(json_object_get_member(json_node_get_object(result), "changed")));
    json_node_unref(result);
  }
}

static gboolean _version_name(JsonObject *p, JsonBuilder *b, gchar **err)
{
  const dt_imgid_t id = _cur->dev->image_storage.id;
  const char *key = "Xmp.darktable.version_name";
  if(p && json_object_has_member(p, "name"))
  {
    const char *name = json_object_get_string_member_with_default(p, "name", NULL);
    if(!name || strlen(name) > 1024)
    {
      *err = _ERR(API_E_PARAMS, "name", "use a version name up to 1024 bytes");
      return FALSE;
    }
    dt_metadata_set(id,key,name,FALSE);
  }
  uint32_t n = 0;
  GList *values = dt_metadata_get(id,key,&n);
  _key_str(b,"name",values ? values->data : "");
  g_list_free_full(values,g_free);
  return TRUE;
}

// The vanilla history writer doesn't snapshot a preset's deserialized
// forms. Keep the edit in one undo step including any new mask nodes.
static void _record_with_masks(dt_iop_module_t *m, gboolean enable)
{
  if(_cur->gui || !dt_masks_module_mask_in_forms(m, m->dev->forms))
    _record(m, enable);
  else
  {
    dt_dev_add_masks_history_item_ext(m->dev, m, enable, TRUE);
    _cur->pipe_changed = _cur->dirty = TRUE;
  }
}

static gboolean _module_reset(JsonObject *p, JsonBuilder *b, gchar **err)
{
  dt_iop_module_t *m = _find_module(p,err);
  if(!m) return FALSE;
  if(!m->default_enabled && m->hide_enable_button)
  {
    *err = _ERRF(API_E_PARAMS, "operation", "'%s' is disabled for this image",m->op);
    return FALSE;
  }
  // The GUI removes unreferenced forms via the global darkroom. Leave
  // these available to mask_library and to earlier steps in this session.
  dt_develop_blend_params_t before = *m->blend_params;
  const gboolean locked = dt_develop_blend_mask_locked(&before);
  dt_iop_reload_defaults(m);
  dt_develop_blend_params_t reset = *m->default_blendop_params;
  if(json_object_get_boolean_member_with_default(p,"keep_mask",FALSE)) before.mask_lock = 1;
  dt_develop_blend_keep_locked_mask(m,&reset,&before);
  reset.mask_lock = locked;
  dt_api_commit_blend_params(m,&reset);
  _record_with_masks(m,TRUE);
  _key_bool(b,"enabled",m->enabled);
  _key_bool(b,"mask_locked",locked);
  return TRUE;
}
