#include "plugin.inc"

DT_AGENT_HOOK
{
  if(strcmp(action,"curve")) return FALSE;
  const dt_iop_filmicrgb_params_t *p=params;
  dt_iop_filmic_rgb_spline_t s={0};
  const gboolean clamped=dt_iop_filmic_rgb_compute_spline(p,&s);
  gboolean over=FALSE, under=FALSE, nonmonotone=FALSE, invalid=FALSE;
  float curve[257];
  for(int i=0;i<=256;i++)
  {
    const float y=filmic_spline(i/256.f,s.M1,s.M2,s.M3,s.M4,s.M5,s.latitude_min,s.latitude_max,s.type);
    over |= y > s.y[4]+1e-5f;
    under |= y < s.y[0]-1e-5f;
    invalid |= !isfinite(y);
    nonmonotone |= i && y<curve[i-1]-1e-5f;
    curve[i]=y;
  }
  _key_bool(b,"contrast_clamped",clamped);
  _key_bool(b,"overshoot",over);
  _key_bool(b,"undershoot",under);
  _key_bool(b,"nonmonotone",nonmonotone);
  _key_bool(b,"invalid",invalid);
  _key_float(b,"output_power",p->output_power);
  _key_vector(b,"x",s.x,5);
  _key_vector(b,"y",s.y,5);
  _key_vector(b,"curve",curve,257);
  return TRUE;
}
