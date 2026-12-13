// Included by common/history.c. Renumber the private source snapshot as
// one graph. Two users of a shared shape stay linked to each other, never
// to a destination form that happens to have the same id.
#include "rtfields.inc"

static void _copied_id(GHashTable *map, dt_mask_id_t *id)
{
  if(!id || !dt_is_valid_maskid(*id)) return;
  const dt_masks_form_t *form=g_hash_table_lookup(map,GINT_TO_POINTER(*id));
  if(form) *id=form->formid;
}

static void _rekey_forms(dt_develop_t *src, dt_develop_t *dst, GList *modules)
{
  if(!dt_agent_paste.request || !src->forms) return;
  g_autoptr(GHashTable) map=g_hash_table_new(NULL,NULL);
  for(GList *l=src->forms;l;l=l->next)
  {
    dt_masks_form_t *form=l->data;
    g_hash_table_insert(map,GINT_TO_POINTER(form->formid),form);
  }
  dt_masks_blend_blob_remap(src->forms,NULL,dst->forms,NULL);
  for(GList *l=modules;l;l=l->next)
  {
    dt_iop_module_t *m=l->data;
    _copied_id(map,&m->blend_params->mask_id);
    _copied_id(map,&m->blend_params->blend_mask_id);
    if(!strcmp(m->op,"retouch") || !strcmp(m->op,"spots"))
    {
      const int count=_rt_forms_count(m);
      for(int i=0;i<count;i++)
      {
        dt_introspection_field_t *f=NULL;
        _copied_id(map,_rt_form_field(m,i,"formid",&f));
      }
    }
  }
}

// The order helpers can change a source priority before merging, and
// instances=new can allocate a different target again. Resolve raster
// references only once all the source/destination pairs are known.
typedef struct
{
  int source;
  dt_iop_module_t *dest;
  dt_dev_history_item_t *item;
  gboolean keep;
} _paste_link_t;

void dt_agent_paste_begin(dt_develop_t *dest)
{
  if(!dt_agent_paste.request) return;
  dt_agent_paste.links=g_array_new(FALSE,FALSE,sizeof(_paste_link_t));
  dt_agent_paste.existing=g_hash_table_new(NULL,NULL);
  for(GList *l=dest->forms;l;l=l->next)
    g_hash_table_add(dt_agent_paste.existing,GINT_TO_POINTER(((dt_masks_form_t *)l->data)->formid));
}

static void _agent_paste_link(dt_develop_t *dev, dt_iop_module_t *module, gboolean keep)
{
  if(!dt_agent_paste.links) return;
  dt_dev_history_item_t *item=g_list_nth_data(dev->history,dev->history_end-1);
  if(!item || item->module!=module) return;
  _paste_link_t link={dt_agent_paste.source,module,item,keep};
  g_array_append_val(dt_agent_paste.links,link);
}

static int _paste_instance(const char *op, int instance)
{
  for(guint i=0;i<dt_agent_paste.links->len;i++)
  {
    const _paste_link_t *link=&g_array_index(dt_agent_paste.links,_paste_link_t,i);
    if(link->source==instance && !strcmp(op,link->dest->op)) return link->dest->multi_priority;
  }
  return instance;
}

void dt_agent_paste_end(dt_develop_t *dest)
{
  GArray *links=dt_agent_paste.links;
  if(!links) return;
  for(guint i=0;i<links->len;i++)
  {
    _paste_link_t *link=&g_array_index(links,_paste_link_t,i);
    dt_develop_blend_params_t *bp=link->item->blend_params;
    if(!link->keep && bp && *bp->raster_mask_source)
      bp->raster_mask_instance=_paste_instance(bp->raster_mask_source,bp->raster_mask_instance);
    for(GList *l=link->item->forms;l;l=l->next)
    {
      dt_masks_form_t *form=l->data;
      if(!(form->type & DT_MASKS_RASTER) || !form->points
         || g_hash_table_contains(dt_agent_paste.existing,GINT_TO_POINTER(form->formid))) continue;
      dt_masks_point_raster_t *r=form->points->data;
      r->instance=_paste_instance(r->source,r->instance);
    }
  }
  dt_dev_pop_history_items_ext(dest,dest->history_end);
  g_clear_pointer(&dt_agent_paste.links,g_array_unref);
  g_clear_pointer(&dt_agent_paste.existing,g_hash_table_unref);
}
