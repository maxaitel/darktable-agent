// A library merge reads history with no_image=TRUE. On a virgin version
// the base instances and camera presets don't exist yet. Initialize them
// just as opening the photo would, before matching names or priorities.
static void _prepare_saved_history(dt_imgid_t id)
{
  if(_session_find(id)) return;
  const dt_image_t *img = dt_image_cache_get(id, 'r');
  if(!img) return;
  const gboolean ready = img->flags & DT_IMAGE_AUTO_PRESETS_APPLIED;
  dt_image_cache_read_release(img);
  if(ready) return;
  g_autofree dt_develop_t *dev = g_new0(dt_develop_t, 1);
  dt_dev_init(dev, FALSE);
  dt_dev_load_image(dev, id);
  dt_dev_cleanup(dev);
}

static gboolean _paste_policy(JsonObject *p, dt_agent_paste_t *policy, gchar **err)
{
  const char *const mask_policy[] = { "copy", "keep", "omit", NULL };
  const char *const instance_policy[] = { "match", "new", "priority", NULL };
  policy->request = TRUE;
  policy->masks = _choice(json_object_get_string_member_with_default(p,"masks","copy"),mask_policy);
  policy->instances = _choice(json_object_get_string_member_with_default(p,"instances","match"),instance_policy);
  if(policy->masks < 0 || policy->instances < 0
     || ((policy->instances || policy->masks)
         && g_strcmp0(json_object_get_string_member_with_default(p,"mode","append"),"append")))
  {
    *err = _ERR(API_E_PARAMS,"masks","choose masks=copy/keep/omit and instances=match/new/priority in append mode");
    return FALSE;
  }
  return TRUE;
}

// A saved version is a durable snapshot. Restoring one replaces even locked
// masks, so require a single target backed by the same original file.
static gboolean _restore_version(JsonObject *params, dt_imgid_t from, GArray *ids, gchar **err)
{
  if(ids->len != 1 || !_check_keys(params, "from imgids mode", err))
  {
    if(!*err) *err = _ERR(API_E_PARAMS,"imgids","restore takes one destination");
    return FALSE;
  }
  const dt_imgid_t to = g_array_index(ids, dt_imgid_t, 0);
  sqlite3_stmt *stmt = NULL;
  sqlite3_prepare_v2(dt_database_get(darktable.db),
    "SELECT 1 FROM main.images AS a JOIN main.images AS b"
    " ON a.film_id=b.film_id AND a.filename=b.filename WHERE a.id=?1 AND b.id=?2", -1, &stmt, NULL);
  sqlite3_bind_int(stmt, 1, from);
  sqlite3_bind_int(stmt, 2, to);
  const gboolean version = sqlite3_step(stmt) == SQLITE_ROW;
  sqlite3_finalize(stmt);
  if(!version)
  {
    *err = _ERR(API_E_PARAMS,"from","restore from another version of the same file");
    return FALSE;
  }
  if(!dt_dtdata_merge(from, to))
  {
    *err = _ERR(API_E_FAILED,"from","could not copy raster data. History was not replaced");
    return FALSE;
  }
  return TRUE;
}
