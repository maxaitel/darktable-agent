#include "probe.inc"

// Reproduce the two zone maps with the same Gaussian, lightness bins
// and hover color as the small darkroom preview.
static void _agent_zone_map(dt_dev_pixelpipe_iop_t *piece,const float *in,float *out,
                            const dt_iop_roi_t *roi,int size)
{
  dt_agent_probe_t *probe=dt_agent_view(piece);
  if(!probe) return;
  const int width=roi->width,height=roi->height, selected=(int)probe->args[0];
  const size_t n=(size_t)width*height;
  float lo=0,hi=100;
  dt_gaussian_t *blur=dt_gaussian_init(width,height,1,&hi,&lo,20.f*roi->scale/piece->iscale,DT_IOP_GAUSSIAN_ZERO);
  if(!blur) return;
  float *tmp=dt_alloc_align_float(n);
  if(tmp)
  {
    const float *pixels=probe->mode==1 ? in:out;
    DT_OMP_FOR()
    for(size_t k=0;k<n;k++) tmp[k]=pixels[4*k];
    dt_gaussian_blur(blur,tmp,tmp);
    gint64 marked=0;
    DT_OMP_FOR(reduction(+ : marked))
    for(size_t k=0;k<n;k++)
    {
      const int z=CLAMPS(tmp[k]*(size-1)/100.f,0,size-2);
      const float shade=(float)z/(size-1);
      out[4*k]=out[4*k+1]=z==selected ? 1:shade;
      out[4*k+2]=z==selected ? 0:shade;
      out[4*k+3]=0;
      marked+=(z==selected);
    }
    dt_free_align(tmp);
    piece->pipe->mask_display=DT_DEV_PIXELPIPE_DISPLAY_PASSTHRU;
    probe->count=marked;
    probe->seen=TRUE;
  }
  dt_gaussian_free(blur);
}

// The hover map above is already display RGB. Keeping the ordinary Lab
// descriptor would cause gamma to convert those display values a second time.
dt_iop_colorspace_type_t output_colorspace(dt_iop_module_t *self,
                                           dt_dev_pixelpipe_t *pipe,
                                           dt_dev_pixelpipe_iop_t *piece)
{
  return piece && pipe && pipe->agent && dt_agent_view(piece) ? IOP_CS_RGB : IOP_CS_LAB;
}
