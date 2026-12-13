#include "probe.inc"

// Capture only the requested buffer. Copy before the cache line can
// be changed by blending, color conversion or a later operation.
static inline void _agent_capture(const dt_dev_pixelpipe_iop_t *piece, int stage,
                                  const void *src, const dt_iop_roi_t *roi,
                                  const dt_iop_buffer_dsc_t *format, dt_iop_colorspace_type_t cst)
{
  dt_agent_probe_t *p=dt_agent_probe(piece);
  if(!p || p->stage!=stage || p->pixels || !src) return;
  if(roi->width<1 || roi->height<1 || (format->channels!=4 && format->channels!=1)
     || (format->datatype!=TYPE_FLOAT && format->datatype!=TYPE_UINT16)) return;
  p->roi=*roi;
  p->dsc=*format;
  p->dsc.cst=cst;
  const size_t n=(size_t)roi->width*roi->height*format->channels;
  p->pixels=dt_alloc_align_float(n);
  if(!p->pixels) return;
  if(format->datatype==TYPE_FLOAT) memcpy(p->pixels,src,sizeof(float)*n);
  else
  {
    const uint16_t *in=src;
    DT_OMP_FOR()
    for(size_t i=0;i<n;i++) p->pixels[i]=in[i];
  }
  p->seen=TRUE;
}
