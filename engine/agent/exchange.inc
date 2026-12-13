// Leave the current branch untouched. An imported sidecar starts a new
// darktable version, with its own private raster store.
#include "common/dtdata.h"
gboolean dt_agent_xmp56(dt_imgid_t id, GList *history, const char *path, gchar **err);
static gboolean _xmp_export(JsonObject *p, JsonBuilder *b, gchar **err)
{
  const dt_imgid_t id = _cur->dev->image_storage.id;
  const char *path = p ? json_object_get_string_member_with_default(p,"path",NULL) : NULL;
  const char *target = json_object_get_string_member_with_default(p,"target","native");
  const gboolean classic = !strcmp(target, "5.6");
  if(classic && dt_dng_gain_map_opcode3(&_cur->dev->image_storage))
  {
    *err = _ERR(API_E_PARAMS,"target","use native XMP for a DNG gain map");
    return FALSE;
  }
  if(_cur->dirty) _save_session(_cur);
  if(!path || !g_path_is_absolute(path) || g_file_test(path,G_FILE_TEST_EXISTS)
     || (classic ? dt_agent_xmp56(id, _cur->dev->history, path, err) : dt_exif_xmp_write(id, path, TRUE)))
  {
    if(!*err) *err = _ERR(API_E_FAILED,"path","cannot write new XMP file");
    return FALSE;
  }
  _key_str(b, "target", target);
  if(classic)
  {
    _key_str(b, "compatibility", "5.6 uses its Lab pipeline and SDR settings. Mask locks and chart handles do not transfer. Check the target render.");
    static const struct { const char *op,*note; } differences[] = {
      { "vignette", "The 5.6 CPU renderer uses linear falloff when dithering is off." },
      { "borders", "The 5.6 renderer truncates fractional border widths. Placement can differ by one pixel." },
      { "dither", "Error diffusion and random noise can give different quantized pixels." },
      { "lens", "Lensfun corrections depend on the installed calibration database." },
      { "colorreconstruct", "Color reconstruction can differ across the two Lab pipelines." },
      { "overlay", "The other library must be able to resolve the source image." },
    };
    json_builder_set_member_name(b,"target_notes");
    json_builder_begin_array(b);
    for(int i=0;i<G_N_ELEMENTS(differences);i++)
      for(const GList *l=_cur->dev->iop;l;l=l->next)
      {
        const dt_iop_module_t *m=l->data;
        if(m->enabled && !strcmp(m->op,differences[i].op))
        {
          json_builder_begin_object(b);
          _key_str(b,"operation",m->op);
          _key_str(b,"note",differences[i].note);
          json_builder_end_object(b);
          break;
        }
      }
    json_builder_end_array(b);
  }
  _key_int(b,"history_end",_cur->dev->history_end);
  return TRUE;
}

static gboolean _xmp_import(JsonObject *p, JsonBuilder *b, gchar **err)
{
  const dt_imgid_t id = _cur->dev->image_storage.id;
  const char *path = p ? json_object_get_string_member_with_default(p,"path",NULL) : NULL;
  const char *data = p ? json_object_get_string_member_with_default(p,"data",NULL) : NULL;
  if(!path || !g_file_test(path,G_FILE_TEST_IS_REGULAR) || !g_getenv("DT_AGENT_DATA_DIR"))
  {
    *err = _ERR(API_E_PARAMS,"path","supply a darktable XMP file");
    return FALSE;
  }
  const dt_imgid_t copy = dt_image_duplicate(id);
  if(!dt_is_valid_imgid(copy) || copy == id)
  {
    *err = g_strdup("could not create a virtual copy");
    return FALSE;
  }
  char dest[PATH_MAX] = { 0 };
  dt_dtdata_path(copy,dest,sizeof(dest));
  if((data && !dt_dtdata_file_merge(data,dest)) || dt_history_load_and_apply(copy,(gchar *)path,TRUE))
  {
    dt_image_remove(copy);
    if(*dest) g_unlink(dest);
    *err = _ERR(API_E_FAILED,"path","could not import XMP history or its .dtdata");
    return FALSE;
  }
  const char *name = json_object_get_string_member_with_default(p,"name","imported XMP");
  dt_metadata_set(copy,"Xmp.darktable.version_name",name,FALSE);
  _relink_saved(copy);
  _key_int(b,"copy",copy);
  _key_bool(b,"imported_data",data != NULL);
  return TRUE;
}

static gboolean _style_exchange(JsonObject *p, JsonBuilder *b, gboolean importing, gchar **err)
{
  const char *path = p ? json_object_get_string_member_with_default(p,"path",NULL) : NULL;
  const char *name = p ? json_object_get_string_member_with_default(p,"name","") : "";
  if(!path || !g_path_is_absolute(path) || !*name || dt_styles_exists(name) == importing)
  {
    *err = _ERR(API_E_PARAMS,"name",importing ? "invalid or existing style name" : "unknown style name");
    return FALSE;
  }
  if(importing)
  {
    dt_styles_import_from_file(path);
    if(!dt_styles_exists(name))
    {
      *err = _ERR(API_E_FAILED,"path","could not import style");
      return FALSE;
    }
  }
  else
  {
    // The style writer names the file from the style in a 520-byte buffer.
    g_autofree char *dir = g_path_get_dirname(path);
    if(strlen(name)+strlen(dir)+11 >= 520 || strlen(name)>246)
    {
      *err = _ERR(API_E_PARAMS,"path","style or export folder exceeds the native filename limit");
      return FALSE;
    }
    g_autofree char *part = g_strdelimit(g_strdup(name),"/<>:\"\\|*?[]",'_');
    g_autofree char *output = g_strdup_printf("%s/%s.dtstyle",dir,part);
    dt_styles_save_to_file(name,dir,FALSE);
    if(!g_file_test(output,G_FILE_TEST_IS_REGULAR) || g_rename(output,path))
    {
      *err = _ERR(API_E_FAILED,"path","could not export style");
      return FALSE;
    }
  }
  _key_str(b,"name",name);
  return TRUE;
}

static gboolean _style_update(JsonObject *p, JsonBuilder *b, gchar **err)
{
  const char *name = p ? json_object_get_string_member_with_default(p,"name","") : "";
  if(!*name || !dt_styles_exists(name))
  {
    *err = _ERR(API_E_PARAMS,"name","supply a saved style name");
    return FALSE;
  }
  const char *to = json_object_get_string_member_with_default(p,"rename",name);
  if(!*to || (strcmp(name,to) && dt_styles_exists(to)))
  {
    *err = _ERR(API_E_PARAMS,"rename","invalid or existing style name");
    return FALSE;
  }
  const dt_imgid_t id = _cur->dev->image_storage.id;
  GList *filter = NULL, *update = NULL, *steps = NULL;
  if(json_object_has_member(p,"items"))
  {
    JsonArray *items = _arr(p,"items");
    if(!items || !json_array_get_length(items) || json_array_get_length(items)>160)
    {
      *err = _ERR(API_E_PARAMS,"items","items must be a non-empty list of up to 160 style edits");
      return FALSE;
    }
    GList *available = dt_styles_get_item_list(name,FALSE,NO_IMGID,FALSE);
    for(guint i=0; i<json_array_get_length(items); i++)
    {
      JsonNode *n = json_array_get_element(items,i);
      JsonObject *v = JSON_NODE_HOLDS_OBJECT(n) ? json_node_get_object(n) : NULL;
      if(v && !_check_keys(v,"num step defaults",err)) break;
      const int num = v ? json_object_get_int_member_with_default(v,"num",-1) : -1;
      const int step = v ? json_object_get_int_member_with_default(v,"step",-1) : -1;
      const gboolean defaults = v && json_object_get_boolean_member_with_default(v,"defaults",FALSE);
      const dt_dev_history_item_t *h = step >= 0 ? g_list_nth_data(_cur->dev->history,step) : NULL;
      const dt_style_item_t *src = NULL;
      for(GList *l=available; l; l=l->next)
        if(((dt_style_item_t *)l->data)->num == num) src = l->data;
      if((num<0 && step<0) || (num>=0 && (!src || g_list_find(filter,GINT_TO_POINTER(num))))
         || (step>=0 && (!h || !strcmp(h->op_name,"mask_manager") || (src && strcmp(src->operation,h->op_name))))
         || (defaults && !h))
      {
        *err = _ERRF(API_E_PARAMS,"items","item %u needs a style num to keep or a valid history step. Replacement operations must match",i);
        break;
      }
      filter = g_list_append(filter,GINT_TO_POINTER(num));
      update = g_list_append(update,GINT_TO_POINTER((step+1)*(defaults ? -1 : 1)));
      if(h) steps = g_list_prepend(steps, GINT_TO_POINTER(step));
    }
    g_list_free_full(available,dt_style_item_free);
  }
  if(!*err && steps)
  {
    g_autofree gchar *omitted = dt_styles_history_pixel_mask_modules(id, steps);
    _check_pixel_omission(p, b, omitted, err);
  }
  g_list_free(steps);
  if(!*err)
  {
    g_autofree gchar *desc = dt_styles_get_description(name);
    const gboolean take = json_object_get_boolean_member_with_default(p,"module_order",FALSE);
    const gboolean keep = !json_object_has_member(p,"module_order") && dt_styles_has_module_order(name);
    dt_agent_paste.style_edit = TRUE;
    dt_styles_update(name,to,json_object_get_string_member_with_default(p,"description",desc ? desc : ""),
                     filter,id,update,keep,take);
    dt_agent_paste.style_edit = FALSE;
    _key_str(b,"name",to);
    _key_bool(b,"module_order",dt_styles_has_module_order(to));
  }
  g_list_free(filter);
  g_list_free(update);
  return !*err;
}
