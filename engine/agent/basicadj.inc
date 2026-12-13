#include "plugin.inc"
#include "region.inc"

DT_AGENT_HOOK
{
  dt_iop_basicadj_params_t *p=params;
  if(strcmp(action,"auto")) return FALSE;
  dt_agent_probe_t t={0};
  int region[4];
  if(!_region(self,args,&t,region,b,err)) return FALSE;
  _auto_exposure(t.pixels,t.roi.width,t.roi.height,region,p->clip,p->middle_grey/100.f,
       &p->exposure,&p->brightness,&p->contrast,&p->black_point,&p->hlcompr,&p->hlcomprthresh);
  dt_free_align(t.pixels);
  if(!isfinite(p->exposure+p->brightness+p->contrast+p->black_point+p->hlcompr+p->hlcomprthresh))
  {
    *err=g_strdup("no finite correction for this region"); return FALSE;
  }
  return TRUE;
}
