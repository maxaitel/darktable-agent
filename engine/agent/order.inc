// Both the classic raster tab and individual raster rows depend on the
// source being earlier in the pipe. The drag rules only know fixed fences.
static gboolean _reads_raster(const dt_iop_module_t *sink, const dt_iop_module_t *source)
{
  if(sink == source) return FALSE;
  const dt_develop_blend_params_t *bp=sink->blend_params;
  if((bp->mask_mode & DEVELOP_MASK_RASTER) && bp->raster_mask_instance==source->multi_priority
     && !strcmp(bp->raster_mask_source,source->op)) return TRUE;
  const dt_masks_form_t *root=_blend_root(sink);
  return root && dt_masks_group_find_raster_of(sink->dev->forms,root,source,NO_MASKID,TRUE);
}

static gboolean _raster_order(const dt_iop_module_t *moving, const dt_iop_module_t *target,
                              gboolean after, gchar **err)
{
  for(GList *l=moving->dev->iop; l; l=l->next)
  {
    const dt_iop_module_t *other=l->data;
    const gboolean earlier=target->iop_order<other->iop_order || (target==other && !after);
    const dt_iop_module_t *first=earlier ? moving:other;
    const dt_iop_module_t *last=earlier ? other:moving;
    if(_reads_raster(first,last))
    {
      if(err) *err=_ERRF(API_E_PARAMS,"operation","raster source %s:%d must precede %s:%d",
                         last->op,last->multi_priority,first->op,first->multi_priority);
      return FALSE;
    }
  }
  return TRUE;
}

static gboolean _check_raster_order(dt_develop_t *dev, GList *list, gchar **err)
{
  for(GList *l=dev->iop; l; l=l->next)
  {
    const dt_iop_module_t *sink=l->data;
    if(!(sink->blend_params->mask_mode & DEVELOP_MASK_RASTER) && !_blend_root(sink)) continue;
    for(GList *s=dev->iop; s; s=s->next)
    {
      const dt_iop_module_t *source=s->data;
      if(!_reads_raster(sink,source)) continue;
      GList *src=dt_ioppr_get_iop_order_link(list,source->op,source->multi_priority);
      GList *dst=dt_ioppr_get_iop_order_link(list,sink->op,sink->multi_priority);
      if(!src || !dst || g_list_position(list,src)>=g_list_position(list,dst))
      {
        *err=_ERRF(API_E_PARAMS,"name","raster source %s:%d must precede %s:%d",
                   source->op,source->multi_priority,sink->op,sink->multi_priority);
        return FALSE;
      }
    }
  }
  return TRUE;
}

// A priority is part of a raster reference. Promoting another instance
// to zero must follow the actual source through *each* history snapshot.
// The current raster user table alone misses prior links and nested rows.
static void _promote_raster(const dt_iop_module_t *src, dt_develop_blend_params_t *bp, GList *forms)
{
  if(bp && bp->raster_mask_instance==src->multi_priority && !strcmp(bp->raster_mask_source,src->op))
    bp->raster_mask_instance=0;
  for(GList *l=forms;l;l=l->next)
  {
    dt_masks_form_t *f=l->data;
    if(!(f->type & DT_MASKS_RASTER) || !f->points) continue;
    dt_masks_point_raster_t *row=f->points->data;
    if(row->instance==src->multi_priority && !strcmp(row->source,src->op)) row->instance=0;
  }
}

// These use the active session, never the GUI's global darkroom pointer.
static gboolean _order_get(JsonObject *p, JsonBuilder *b, gchar **err)
{
  dt_develop_t *dev = _cur->dev;
  dt_iop_module_t *m = p && json_object_has_member(p,"moves") ? _find_module(_obj(p,"moves"),err) : NULL;
  if(*err) return FALSE;
  _key_str(b,"kind",_order_names[dt_ioppr_get_iop_order_list_kind(dev->iop_order_list)]);
  json_builder_set_member_name(b,"modules");
  json_builder_begin_array(b);
  for(GList *l=dev->iop; l; l=l->next)
  {
    dt_iop_module_t *v=l->data;
    json_builder_begin_object(b);
    _add_instance(b,v);
    _key_bool(b,"enabled",v->enabled);
    _key_bool(b,"fence",v->flags() & IOP_FLAGS_FENCE);
    if(m)
    {
      _key_bool(b,"before",m!=v && (!l->prev || l->prev->data!=m) && dt_ioppr_check_can_move_before_iop(dev->iop,m,v)
                             && _raster_order(m,v,FALSE,NULL));
      _key_bool(b,"after",m!=v && l->next && l->next->data!=m && dt_ioppr_check_can_move_after_iop(dev->iop,m,v)
                            && _raster_order(m,v,TRUE,NULL));
    }
    json_builder_end_object(b);
  }
  json_builder_end_array(b);
  return TRUE;
}

static gboolean _order_set(JsonObject *p, JsonBuilder *b, gchar **err)
{
  const char *name = p ? json_object_get_string_member_with_default(p,"name","") : "";
  const int kind = _choice(name,_order_names);
  GList *list = NULL;
  if(kind>0) list = dt_ioppr_get_iop_order_list_version(kind);
  else
  {
    dt_presets_params_t preset = { 0 };
    if(dt_presets_get_params("ioporder",1,name,&preset) && preset.op_params)
      list = dt_ioppr_deserialize_iop_order_list(preset.op_params,preset.op_params_size);
    dt_presets_params_clear(&preset);
  }
  if(!list)
  {
    *err = _ERR(API_E_PARAMS,"name","choose legacy, v3-raw, v3-jpeg, v5-raw, v5-jpeg or a saved order");
    return FALSE;
  }
  dt_develop_t *dev = _cur->dev;
  const dt_imgid_t id = dev->image_storage.id;
  GList *multi = dt_ioppr_extract_multi_instances_list(dev->iop_order_list);
  if(multi) list = dt_ioppr_merge_multi_instance_iop_order_list(list,multi);
  g_list_free_full(multi,g_free);
  if(!_check_raster_order(dev,list,err))
  {
    g_list_free_full(list,g_free);
    return FALSE;
  }
  _save_session(_cur);
  const gboolean ok = dt_ioppr_write_iop_order(DT_IOP_ORDER_CUSTOM,list,id);
  g_list_free_full(list,g_free);
  if(!ok)
  {
    *err = g_strdup("could not persist module order");
    return FALSE;
  }
  _session_close(_cur);
  if(!(_cur = _session_load(id,err))) return FALSE;
  _cur->dirty = TRUE;
  _key_str(b,"name",name);
  _key_str(b,"kind",_order_names[dt_ioppr_get_iop_order_list_kind(_cur->dev->iop_order_list)]);
  return TRUE;
}
