// An overlay's numeric image id is local to a catalog. A different catalog
// can have the same id for an entirely unrelated file. Only use a stored
// reference if its path also matches. Don't import files named by a sidecar.
static gboolean _relink_overlay(const dt_iop_module_t *m, void *params, dt_imgid_t target)
{
  const dt_introspection_field_t *field = _char_array(m, "filename");
  if(!params || !field) return FALSE;
  const char *name = (const char *)params + field->header.offset;
  dt_imgid_t *id = m->so->get_p(params, "imgid");
  if(!*name && !dt_is_valid_imgid(*id)) return FALSE;
  const gboolean valid = *name && memchr(name, 0, field->header.size) && g_utf8_validate(name, -1, NULL);
  char path[PATH_MAX] = {0};
  if(valid && _image_exists(*id)) dt_image_full_path(*id, path, sizeof(path), NULL);
  dt_imgid_t linked = valid ? (!strcmp(path, name) ? *id : dt_image_get_id_full_path(name)) : NO_IMGID;
  if(linked == target || (dt_is_valid_imgid(linked) && dt_overlay_used_by(linked, target)))
    linked = NO_IMGID;
  if(!dt_is_valid_imgid(linked) || !g_file_test(name, G_FILE_TEST_IS_REGULAR))
  {
    g_autofree gchar *message = g_strdup_printf("Image %d: missing or circular overlay '%s'. Relink with "
       "module_set operation=overlay values.filename or values.imgid", target, valid ? name : "");
    dt_agent_message(message);
  }
  else if(linked != *id)
  {
    g_autofree gchar *message = g_strdup_printf("Image %d: relinked overlay '%s' to %d", target, name, linked);
    dt_agent_message(message);
  }
  if(linked == *id) return FALSE;
  *id = linked;
  return TRUE;
}

static gboolean _relink_dev(dt_develop_t *dev)
{
  gboolean changed = FALSE;
  for(GList *l = dev->history; l; l = l->next)
  {
    dt_dev_history_item_t *h = l->data;
    if(!strcmp(h->op_name, "overlay"))
      changed |= _relink_overlay(h->module, h->params, dev->image_storage.id);
  }
  return changed;
}

// Use darktable's history reader for version migration. Resolve every step,
// including undo/redo, before exposing the new branch or rebuilding links.
static void _relink_saved(dt_imgid_t id)
{
  sqlite3_stmt *s = NULL;
  sqlite3_prepare_v2(dt_database_get(darktable.db),
    "SELECT 1 FROM main.history WHERE imgid=?1 AND operation='overlay' LIMIT 1", -1, &s, NULL);
  sqlite3_bind_int(s, 1, id);
  const gboolean overlays = sqlite3_step(s) == SQLITE_ROW;
  sqlite3_finalize(s);
  if(!overlays) return;

  g_autofree dt_develop_t *dev = g_malloc0(sizeof(dt_develop_t));
  dt_dev_init(dev, FALSE);
  dev->iop = dt_iop_load_modules_ext(dev, TRUE);
  dev->image_storage.id = id;
  dt_dev_read_history_ext(dev, id, TRUE);
  if(_relink_dev(dev))
  {
    dt_dev_pop_history_items_ext(dev, dev->history_end);
    dt_dev_write_history(dev);
    dt_mipmap_cache_remove(id);
  }
  dt_dev_cleanup(dev);
  dt_overlay_add_from_history(id);
}

// An overlay's image id remains stable when its source is edited. The
// host's pipe hashes therefore stay valid even though its pixels changed.
// Flush only open dependents, including indirect ones through other images.
static void _refresh_overlay_users(const dt_imgid_t source)
{
  for(GList *l = _sessions; l; l = l->next)
  {
    _session_t *s = l->data;
    const dt_imgid_t host = s->dev->image_storage.id;
    if(host == source || !dt_overlay_used_by(host,source)) continue;
    dt_dev_pixelpipe_cache_flush(&s->pipe);
    s->pipe_changed = TRUE;
    dt_mipmap_cache_remove(host);
  }
}
