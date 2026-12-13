// Assets used by the current edit. Do not serialize masks or open sidecar
// paths as new images. A missing resource should be visible before export.
static gchar *_asset_text(dt_iop_module_t *m, const char *field)
{
  const dt_introspection_field_t *f = _char_array(m, field);
  if(!f) return g_strdup("");
  const char *s = (const char *)m->params + f->header.offset;
  return g_utf8_make_valid(s, strnlen(s, f->header.size));
}

static void _resource(JsonBuilder *b, const dt_iop_module_t *m, const char *key,
                      const char *name, gboolean ok, int *missing)
{
  if(m)
  {
    _key_str(b, "operation", m->op);
    _key_int(b, "instance", m->multi_priority);
  }
  _key_str(b, "field", key);
  _key_str(b, "name", name);
  _key_bool(b, "available", ok);
  if(!ok) (*missing)++;
  json_builder_end_object(b);
}

static gboolean _active_assets(JsonBuilder *b)
{
  int missing = 0;
  dt_develop_t *dev = _cur->dev;
  GList *entries = dt_dtdata_list_entries(dev->image_storage.id);
  json_builder_set_member_name(b, "resources");
  json_builder_begin_array(b);
  for(GList *l = dev->forms; l; l = l->next)
  {
    const dt_masks_form_t *form = l->data;
    if(!(form->type & DT_MASKS_PIXEL_FORMS)) continue;
    const dt_dtdata_ref_t *ref = dt_masks_pixel_ref(form);
    if(!ref || !*ref->entry) continue;
    g_autofree gchar *name = g_strndup(ref->entry, sizeof(ref->entry));
    json_builder_begin_object(b);
    _key_int(b, "formid", form->formid);
    _resource(b, NULL, "entry", name, g_list_find_custom(entries, name, (GCompareFunc)g_strcmp0) != NULL, &missing);
  }
  g_autoptr(JsonObject) args = json_object_new();
  for(GList *l = dev->iop; l; l = l->next)
  {
    dt_iop_module_t *m = l->data;
    if(!m->enabled || m->iop_order == INT_MAX) continue;
    const gboolean input = !strcmp(m->op, "colorin");
    if(input || !strcmp(m->op, "colorout"))
    {
      for(int work = 0; work <= (int)input; work++)
      {
        const char *key = work ? "filename_work" : "filename";
        if(*(int *)m->so->get_p(m->params, work ? "type_work" : "type") != DT_COLORSPACE_FILE) continue;
        const int dir = work ? DT_PROFILE_DIRECTION_WORK : input ? DT_PROFILE_DIRECTION_IN : DT_PROFILE_DIRECTION_OUT;
        g_autofree gchar *name = _asset_text(m, key);
        const dt_colorspaces_color_profile_t *profile = _lookup_profile(DT_COLORSPACE_FILE, name, dir);
        json_builder_begin_object(b);
        if(profile) _key_str(b, "path", profile->filename);
        _resource(b, m, key, name, profile != NULL, &missing);
      }
    }
    else if(!strcmp(m->op, "overlay"))
    {
      const dt_imgid_t id = *(dt_imgid_t *)m->so->get_p(m->params, "imgid");
      g_autofree gchar *name = _asset_text(m, "filename");
      json_builder_begin_object(b);
      _key_int(b, "source", id);
      _resource(b, m, "filename", name, _image_exists(id) && g_file_test(name, G_FILE_TEST_IS_REGULAR), &missing);
    }
    else if(!strcmp(m->op, "rasterfile"))
    {
      g_autofree gchar *entry = _asset_text(m, "entry");
      json_builder_begin_object(b);
      if(*entry)
        _resource(b, m, "entry", entry, g_list_find_custom(entries, entry, (GCompareFunc)g_strcmp0) != NULL, &missing);
      else
      {
        g_autofree gchar *dir = _asset_text(m, "path");
        g_autofree gchar *file = _asset_text(m, "file");
        g_autofree gchar *path = g_build_filename(dir, file, NULL);
        _resource(b, m, "file", path, g_file_test(path, G_FILE_TEST_IS_REGULAR), &missing);
      }
    }
    else if(!strcmp(m->op, "watermark") || !strcmp(m->op, "lut3d") || !strcmp(m->op, "spektrafilm"))
    {
      const gboolean pack = !strcmp(m->op, "spektrafilm");
      const char *key = pack ? "pack" : !strcmp(m->op, "lut3d") ? "filepath" : "filename";
      g_autofree gchar *name = pack ? NULL : _asset_text(m, key);
      if(!pack && !*name) continue;
      g_autofree gchar *issue = NULL;
      g_autofree void *copy = g_malloc(m->params_size);
      memcpy(copy, m->params, m->params_size);
      g_autoptr(JsonBuilder) info = json_builder_new();
      json_builder_begin_object(info);
      gboolean ok = _plugin_call(m, "assets", copy, args, info, &issue);
      json_builder_end_object(info);
      g_autoptr(JsonNode) result = json_builder_get_root(info);
      JsonObject *o = json_node_get_object(result);
      json_builder_begin_object(b);
      if(pack)
      {
        const char *match = json_object_get_string_member_with_default(o, "match", "");
        _key_str(b, "match", match);
        ok = ok && !strcmp(match, "exact") && json_object_get_boolean_member_with_default(o, "loaded", FALSE);
        name = g_strdup(json_object_get_string_member_with_default(o, "version", ""));
      }
      if(json_object_get_boolean_member_with_default(o, "embedded", FALSE)) _key_bool(b, "embedded", TRUE);
      else if(json_object_has_member(o, "asset")) _key_str(b, "path", json_object_get_string_member(o, "asset"));
      if(issue) _key_str(b, "warning", issue);
      _resource(b, m, key, name, ok, &missing);
    }
  }
  json_builder_end_array(b);
  g_list_free_full(entries, g_free);
  _key_int(b, "missing", missing);
  return TRUE;
}
