#include "plugin.inc"
#include "region.inc"

DT_AGENT_HOOK
{
  dt_iop_rgblevels_params_t *p=params;
  if(strcmp(action,"auto")) return FALSE;
  const char *name=json_object_get_string_member_with_default(args,"channel","all");
  static const char *const channels[]={"red","green","blue","all",NULL};
  const int ch=_choice(name,channels);
  const gboolean linked=p->autoscale==DT_IOP_RGBLEVELS_LINKED_CHANNELS;
  if(ch<0 || (linked && ch>0 && ch<3))
  {
    *err=g_strdup("choose red, green, blue in independent mode, or all"); return FALSE;
  }
  dt_agent_probe_t t={0};
  int region[4];
  if(!_region(self,args,&t,region,b,err)) return FALSE;
  const dt_iop_order_iccprofile_info_t *profile=dt_ioppr_get_pipe_work_profile_info(pipe);
  for(int k=0;k<(linked ? 1:3);k++)
  {
    if(ch!=3 && k!=ch) continue;
    _auto_levels(t.pixels,t.roi.width,t.roi.height,region,p,k,profile);
    if(p->levels[k][0]>=p->levels[k][2])
    {
      dt_free_align(t.pixels);
      *err=g_strdup("auto levels need a region with a nonzero brightness range"); return FALSE;
    }
  }
  dt_free_align(t.pixels);
  return TRUE;
}
