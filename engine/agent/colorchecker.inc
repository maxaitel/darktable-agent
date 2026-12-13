#include "plugin.inc"

DT_AGENT_HOOK
{
  dt_iop_colorchecker_params_t *p=params;
  int k=json_object_get_int_member_with_default(args,"index",-1);
  if(p->num_patches<0 || p->num_patches>(int)G_N_ELEMENTS(p->source_L)) return FALSE;
  if(!strcmp(action,"meter"))
  {
    float least=FLT_MAX;
    for(int i=0;i<p->num_patches;i++)
    {
      float d=sqf(self->picked_color[0]-p->source_L[i])+sqf(self->picked_color[1]-p->source_a[i])
             +sqf(self->picked_color[2]-p->source_b[i]);
      if(d<least) { least=d; k=i; }
    }
    if(k<0) { _key_int(b,"patches",0); return TRUE; }
    _key_float(b,"distance",sqrtf(least));
  }
  else if(!strcmp(action,"patch"))
  {
    if(k<0 || k>=p->num_patches)
    {
      *err=g_strdup("select a zero-based patch index"); return FALSE;
    }
    if(json_object_has_member(args,"lch"))
    {
      dt_aligned_pixel_t lch={0},lab={0};
      if(!_read_vector(_arr(args,"lch"),lch,3,0,360) || lch[0]>100 || lch[1]>256)
      {
        *err=g_strdup("lch needs [lightness 0..100, chroma 0..256, hue degrees]"); return FALSE;
      }
      lch[2]/=360;
      dt_LCH_2_Lab(lch,lab);
      p->target_L[k]=lab[0]; p->target_a[k]=lab[1]; p->target_b[k]=lab[2];
    }
  }
  else return FALSE;
  _key_int(b,"index",k);
  const dt_aligned_pixel_t lab={p->target_L[k],p->target_a[k],p->target_b[k]};
  dt_aligned_pixel_t lch={0};
  dt_Lab_2_LCH(lab,lch);
  lch[2]*=360;
  _key_vector(b,"source_lab",(float[]){p->source_L[k],p->source_a[k],p->source_b[k]},3);
  _key_vector(b,"target_lab",lab,3);
  _key_vector(b,"target_lch",lch,3);
  return TRUE;
}
