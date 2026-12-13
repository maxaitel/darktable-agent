// A classic parametric or raster mask becomes a tree on load. Keep the
// compact blend controls usable on a single raster or a product of channel
// rows. A richer tree can only be edited without ambiguity by form id.
gboolean dt_agent_flat_mask(dt_masks_form_t *grp, GList *forms, dt_develop_blend_params_t *bp);
gboolean dt_agent_flat_mask(dt_masks_form_t *grp, GList *forms, dt_develop_blend_params_t *bp)
{
  if(!(bp->mask_mode & DEVELOP_MASK_FLEXI) || (bp->mask_mode & DEVELOP_MASK_CONDITIONAL)
     || !grp || !(grp->type & DT_MASKS_GROUP)) return FALSE;
  const dt_masks_point_group_t *mk=dt_masks_group_marker(grp);
  if(!mk || mk->refinement.enabled || mk->group_opacity!=1
     || (mk->state & (DT_MASKS_STATE_OP_BYPASS | DT_MASKS_STATE_OP_DISABLE))) return FALSE;
  const int n=g_list_length(grp->points)-1;
  if(!n || (n>1 && (mk->state & DT_MASKS_STATE_FLEXI_OP)!=DT_MASKS_STATE_FLEXI_PRODUCT)) return FALSE;
  dt_develop_blend_params_t out=*bp;
  const gboolean inverse=!!(mk->state & DT_MASKS_STATE_OP_INVERT);
  dt_develop_blend_params_t defaults;
  dt_develop_blend_init_blend_parameters(&defaults,bp->blend_cst);
  out.blendif=0;
  memcpy(out.blendif_parameters,defaults.blendif_parameters,sizeof(out.blendif_parameters));
  memcpy(out.blendif_boost_factors,defaults.blendif_boost_factors,sizeof(out.blendif_boost_factors));
  out.mask_combine=inverse ? DEVELOP_COMBINE_INV : DEVELOP_COMBINE_EXCL;
  out.mask_mode=DEVELOP_MASK_ENABLED | DEVELOP_MASK_CONDITIONAL;
  out.raster_mask_source[0]=0;
  out.raster_mask_invert=FALSE;
  for(GList *l=grp->points;l;l=l->next)
  {
    const dt_masks_point_group_t *pt=l->data;
    if(dt_masks_point_is_marker(pt)) continue;
    if(pt->refinement.enabled || pt->opacity!=1
       || (pt->state & (DT_MASKS_STATE_DISABLE | DT_MASKS_STATE_HIDDEN))) return FALSE;
    const dt_masks_form_t *form=dt_masks_get_from_id_ext(forms,pt->formid);
    if(!form || !form->points) return FALSE;
    if(n==1 && (form->type & DT_MASKS_RASTER))
    {
      const dt_masks_point_raster_t *r=form->points->data;
      out.mask_mode=DEVELOP_MASK_ENABLED | DEVELOP_MASK_RASTER;
      out.mask_combine=DEVELOP_COMBINE_EXCL;
      g_strlcpy(out.raster_mask_source,r->source,sizeof(out.raster_mask_source));
      out.raster_mask_instance=r->instance;
      out.raster_mask_id=r->id;
      out.raster_mask_invert=inverse != !!(pt->state & DT_MASKS_STATE_INVERSE);
      break;
    }
    if(!(form->type & DT_MASKS_PARAMETRIC) || (pt->state & DT_MASKS_STATE_INVERSE)) return FALSE;
    const dt_masks_point_parametric_t *row=form->points->data;
    if(row->disabled || row->colorspace!=bp->blend_cst || !(row->blendif & 0xffff)
       || (out.blendif & row->blendif & 0xffff)) return FALSE;
    for(int k=0;k<DEVELOP_BLENDIF_SIZE;k++)
      if(row->blendif & (1u<<k))
      {
        memcpy(out.blendif_parameters+4*k,row->blendif_parameters+4*k,4*sizeof(float));
        out.blendif_boost_factors[k]=row->blendif_boost_factors[k];
      }
    out.blendif|=row->blendif;
  }
  *bp=out;
  return TRUE;
}

// Retain the form ids, labels and links on slider changes. Changes that
// need different rows go through the native migration routine instead.
static int _references(dt_masks_form_t *form);
static gboolean _update_flat(dt_iop_module_t *m, const dt_develop_blend_params_t *old,
                             dt_develop_blend_params_t *bp)
{
  if(bp->mask_mode!=old->mask_mode || (bp->blendif & 0xffff)!=(old->blendif & 0xffff)
     || (bp->mask_combine & DEVELOP_COMBINE_INCL) || bp->blend_cst!=old->blend_cst)
    return FALSE;
  dt_masks_form_t *grp=_blend_root(m);
  if(!grp || _references(grp)>1) return FALSE;
  for(GList *l=grp->points;l;l=l->next)
  {
    const dt_masks_point_group_t *p=l->data;
    if(!dt_masks_point_is_marker(p) && _references(dt_masks_get_from_id(m->dev,p->formid))>1)
      return FALSE;
  }
  dt_masks_point_group_t *mk=dt_masks_group_marker(grp);
  for(GList *l=grp->points;l;l=l->next)
  {
    dt_masks_point_group_t *p=l->data;
    if(dt_masks_point_is_marker(p)) continue;
    dt_masks_form_t *row=dt_masks_get_from_id(m->dev,p->formid);
    if(row->type & DT_MASKS_RASTER)
    {
      dt_masks_point_raster_t *r=row->points->data;
      g_strlcpy(r->source,bp->raster_mask_source,sizeof(r->source));
      r->instance=bp->raster_mask_instance;
      r->id=bp->raster_mask_id;
      p->state &= ~DT_MASKS_STATE_INVERSE;
      if(!!bp->raster_mask_invert != !!(mk->state & DT_MASKS_STATE_OP_INVERT))
        p->state |= DT_MASKS_STATE_INVERSE;
    }
    else
    {
      dt_masks_point_parametric_t *r=row->points->data;
      const uint32_t enabled=r->blendif & 0xffff;
      r->blendif=enabled | ((enabled<<16) & bp->blendif);
      memcpy(r->blendif_parameters,bp->blendif_parameters,sizeof(r->blendif_parameters));
      memcpy(r->blendif_boost_factors,bp->blendif_boost_factors,sizeof(r->blendif_boost_factors));
      mk->state &= ~DT_MASKS_STATE_OP_INVERT;
      if(bp->mask_combine & DEVELOP_COMBINE_INV) mk->state |= DT_MASKS_STATE_OP_INVERT;
    }
  }
  bp->mask_mode=DEVELOP_MASK_ENABLED | DEVELOP_MASK_FLEXI;
  bp->mask_combine=DEVELOP_COMBINE_EXCL;
  bp->blendif=0;
  return TRUE;
}
