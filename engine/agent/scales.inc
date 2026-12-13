// The darkroom cuts all forms on a scale and pastes them on another.
// Optionally duplicate the shapes and their per-form tool settings.
static gboolean _retouch_transfer(JsonObject *p,JsonBuilder *b,gchar **err)
{
  dt_iop_module_t *m=_rt_module(p,err);
  if(!m) return FALSE;
  const int from=json_object_get_int_member_with_default(p,"from",-1);
  const int to=json_object_get_int_member_with_default(p,"to",-1);
  const gboolean copy=json_object_get_boolean_member_with_default(p,"copy",FALSE);
  if(from<0 || from>16 || to<0 || to>_rt_num_scales(m)+1 || from==to)
  {
    *err=_ERR(API_E_PARAMS,"to","choose a source and a different destination within the current decomposition");
    return FALSE;
  }
  dt_develop_t *dev=_cur->dev;
  dt_masks_form_t *grp=dt_masks_get_from_id(dev,m->blend_params->mask_id);
  dt_introspection_field_t *forms=_rt_forms_field(m), *f=NULL;
  const int capacity=_rt_forms_count(m);
  const int used=grp ? g_list_length(grp->points) : 0;
  int n=0;
  if(forms && grp && used<=capacity)
    for(GList *l=grp->points;l;l=l->next)
    {
      const dt_masks_point_group_t *gp=l->data;
      int k=_rt_index(m,gp->formid);
      int *scale=k>=0 ? _rt_form_field(m,k,"scale",&f):NULL;
      if(scale && *scale==from && dt_masks_get_from_id(dev,gp->formid)) n++;
    }
  if(!n || (copy && used+n>capacity))
  {
    *err=_ERR(API_E_PARAMS,"from","empty source scale or not enough free shape slots");
    return FALSE;
  }
  const size_t size=forms->header.size/capacity;
  uint8_t *base=(uint8_t *)m->params+forms->header.offset;
  json_builder_set_member_name(b,"formids");
  json_builder_begin_array(b);
  int dest=used;
  GList *l=grp->points;
  for(int i=0;i<used;i++,l=l->next)
  {
    dt_masks_point_group_t *gp=l->data;
    int k=_rt_index(m,gp->formid);
    int *scale=k>=0 ? _rt_form_field(m,k,"scale",&f):NULL;
    if(!scale || *scale!=from || !dt_masks_get_from_id(dev,gp->formid)) continue;
    if(copy)
    {
      dt_mask_id_t id=dt_masks_form_copy(dev,gp->formid);
      if(!dt_is_valid_maskid(id)) continue;
      dt_masks_point_group_t *newpt=malloc(sizeof(*newpt));
      *newpt=*gp;
      newpt->formid=id;
      grp->points=g_list_append(grp->points,newpt);
      gp=newpt;
      memcpy(base+size*dest,base+size*k,size);
      *(dt_mask_id_t *)_rt_form_field(m,dest,"formid",&f)=id;
      scale=_rt_form_field(m,dest++,"scale",&f);
    }
    *scale=to;
    json_builder_add_int_value(b,gp->formid);
  }
  json_builder_end_array(b);
  _rt_end(m);
  return TRUE;
}
