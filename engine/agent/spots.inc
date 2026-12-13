// The previous spot-removal operation uses two parallel, ordered arrays
// instead of retouch's rt_forms. Preserve its 0/1/2 codes across reordering.
static void _spots_resync(dt_iop_module_t *m)
{
  int *ids=m->get_p(m->params,"clone_id"),*algos=m->get_p(m->params,"clone_algo");
  int new_ids[64]={0},new_algos[64]={0},i=0;
  dt_masks_form_t *grp=dt_masks_get_from_id(m->dev,m->blend_params->mask_id);
  for(GList *l=grp ? grp->points:NULL;l && i<64;l=l->next,i++)
  {
    const dt_masks_point_group_t *item=l->data;
    new_ids[i]=item->formid;
    new_algos[i]=2;
    for(int j=0;j<64;j++)
      if(ids[j]==new_ids[i]) { new_algos[i]=algos[j]; break; }
  }
  memcpy(ids,new_ids,sizeof(new_ids));
  memcpy(algos,new_algos,sizeof(new_algos));
}
