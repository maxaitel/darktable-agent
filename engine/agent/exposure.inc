#include "plugin.inc"

DT_AGENT_HOOK
{
  dt_iop_exposure_params_t *p=params;
  if(strcmp(action,"meter") && strcmp(action,"effective")) return FALSE;
  const gboolean measure=!strcmp(action,"meter");
  dt_aligned_pixel_t Lab={0},XYZ={0};
  if(measure)
  {
    const dt_iop_order_iccprofile_info_t *profile=dt_ioppr_get_pipe_input_profile_info(pipe);
    if(!profile) { *err=g_strdup("no exposure input profile"); return FALSE; }
    dot_product(self->picked_color,profile->matrix_in,XYZ);
    dt_XYZ_to_Lab(XYZ,Lab);
    _key_float(b,"input_lightness",Lab[0]);
    Lab[1]=Lab[2]=Lab[3]=0;
    dt_Lab_to_XYZ(Lab,XYZ);
  }
  float ev=_total_adjustment_ev(self,p),black=0,scale=1;
  _black_and_scale(ev,p->black,&black,&scale);
  gboolean deflicker=FALSE;
  if(p->mode==EXPOSURE_MODE_DEFLICKER)
  {
    dt_agent_probe_t probe={.module=self,.stage=-1};
    if(!dt_agent_preview(&probe,NULL,err)) return FALSE;
    ev=probe.args[0];
    black=probe.args[1];
    scale=probe.args[2];
    deflicker=probe.args[3]!=0;
    if(!deflicker) _key_str(b,"warning","deflicker requires a supported RAW histogram");
  }
  _key_float(b,"slider_ev",p->exposure);
  _key_float(b,"compensation_ev",_exposure_compensation_ev(self,p));
  _key_float(b,"effective_ev",ev);
  _key_bool(b,"deflicker",deflicker);
  _key_float(b,"black",black);
  _key_float(b,"scale",scale);
  if(measure)
  {
    for_three_channels(k) XYZ[k]*=exp2f(ev);
    dt_XYZ_to_Lab(XYZ,Lab);
    _key_float(b,"output_lightness",Lab[0]);
  }
  return TRUE;
}
