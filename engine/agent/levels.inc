#include "plugin.inc"
#include "region.inc"
#include "common/histogram.h"
DT_AGENT_HOOK
{
  if(strcmp(action,"auto")) return FALSE;
  dt_iop_levels_params_t *p=params;
  dt_agent_probe_t t={0};
  int r[4];
  if(!_region(self,args,&t,r,b,err)) return FALSE;
  dt_histogram_roi_t roi={.width=t.roi.width,.height=t.roi.height,.crop_x=r[0],.crop_y=r[1],
                          .crop_right=t.roi.width-1-r[2],.crop_bottom=t.roi.height-1-r[3]};
  dt_dev_histogram_collection_params_t settings={.bins_count=256,.roi=&roi};
  dt_dev_histogram_stats_t stats={0};
  uint32_t *hist=NULL,maximum[4]={0};
  dt_histogram_helper(&settings,&stats,t.dsc.cst,self->histogram_cst,t.pixels,&hist,maximum,
                      self->histogram_middle_grey,dt_ioppr_get_pipe_work_profile_info(pipe));
  dt_free_align(t.pixels);
  if(!hist) return FALSE;
  p->mode=LEVELS_MODE_MANUAL;
  dt_iop_levels_compute_levels_manual(hist,p->levels);
  dt_free_align(hist);
  if(p->levels[2]<=p->levels[0])
  {
    *err=g_strdup("no brightness range in the selected region"); return FALSE;
  }
  return TRUE;
}
