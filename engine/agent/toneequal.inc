#include "plugin.inc"

DT_AGENT_HOOK
{
  dt_iop_toneequalizer_params_t *p=params;
  dt_iop_toneequalizer_gui_data_t g={0};
  const gboolean expose=!strcmp(action,"auto_exposure"),contrast=!strcmp(action,"auto_contrast");
  const gboolean change=!strcmp(action,"adjust"), inspect=!strcmp(action,"curve");
  if(!expose && !contrast && !change && !inspect) return FALSE;
  if(inspect && json_object_has_member(args,"smoothing"))
  {
    JsonNode *v=json_object_get_member(args,"smoothing");
    if(!_in_range(v,-2.33,1.67))
    {
      *err=g_strdup("curve smoothing must be -2.33..1.67"); return FALSE;
    }
    p->smoothing=powf(M_SQRT2_F,1.f+json_node_get_double(v));
  }
  g.sigma=p->smoothing;
  if(!(g.sigma>0)) { *err=g_strdup("invalid toneequal smoothing"); return FALSE; }
  float exposure=0;
  if(change && json_object_has_member(args,"ev"))
  {
    if(json_object_has_member(args,"point") || !_in_range(json_object_get_member(args,"ev"),-16,8))
    {
      *err=g_strdup("choose one EV or one visible point"); return FALSE;
    }
    exposure=json_object_get_double_member(args,"ev");
  }
  else if(!inspect)
  {
    float box[4]={0};
    if(change && !_read_vector(_arr(args,"point"),box,2,0,1))
    {
      *err=g_strdup("supply point=[x,y] or ev"); return FALSE;
    }
    box[2]=box[0]; box[3]=box[1];
    dt_agent_probe_t probe={.module=self,.stage=-1};
    if(!dt_agent_preview(&probe,change ? box:NULL,err)) return FALSE;
    const int w=probe.roi.width,h=probe.roi.height;
    if(change)
      exposure=log2f(get_luminance_from_buffer(probe.pixels,w,h,MIN(w-1,(int)(box[0]*w)),MIN(h-1,(int)(box[1]*h))));
    else
    {
      compute_log_histogram_and_stats(probe.pixels,g.histogram,(size_t)w*h,&g.max_histogram,
                                     &g.histogram_first_decile,&g.histogram_last_decile);
      _key_float(b,"low_ev",g.histogram_first_decile);
      _key_float(b,"high_ev",g.histogram_last_decile);
      if(expose) _tone_exposure_boost(p,&g);
      else _tone_contrast_boost(p,&g);
    }
    dt_free_align(probe.pixels);
    if(!isfinite(exposure) || !isfinite(p->exposure_boost+p->contrast_boost)
       || fabsf(p->contrast_boost)>16 || fabsf(p->exposure_boost)>16)
    {
      *err=g_strdup("invalid exposure or too little mask contrast"); return FALSE;
    }
  }
  build_interpolation_matrix(g.interpolation_matrix,g.sigma);
  get_channels_factors(g.temp_user_params,p);
  g.user_param_valid=TRUE;
  if(change)
  {
    if(!_in_range(json_object_get_member(args,"delta"),-4,4))
    {
      *err=g_strdup("delta must be -4..4 EV"); return FALSE;
    }
    _key_float(b,"picked_ev",exposure);
    if(!set_new_params_interactive(exposure,json_object_get_double_member(args,"delta"),
                                  g.sigma*g.sigma/2.f,&g,p))
    {
      *err=g_strdup("unstable interpolation. Decrease curve smoothing"); return FALSE;
    }
  }
  float gains[CHANNELS] DT_ALIGNED_ARRAY, factors[CHANNELS] DT_ALIGNED_ARRAY;
  get_channels_gains(gains,p);
  for(int i=0;i<CHANNELS;i++)
    if(change && (!isfinite(gains[i]) || fabsf(gains[i])>2.00001f))
    {
      *err=g_strdup("result exceeds the two-stop band limit. Reduce delta"); return FALSE;
    }
  get_channels_factors(factors,p);
  const gboolean stable=pseudo_solve(g.interpolation_matrix,factors,CHANNELS,PIXEL_CHAN,FALSE);
  _key_bool(b,"stable",stable);
  _key_vector(b,"gains",gains,CHANNELS);
  _key_float(b,"smoothing",logf(p->smoothing)/logf(M_SQRT2_F)-1.f);
  if(!stable) _key_str(b,"warning","decrease curve smoothing");
  else if(inspect)
  {
    float curve[65];
    for(int i=0;i<65;i++) curve[i]=log2f(pixel_correction(-8.f+i/8.f,factors,p->smoothing));
    _key_vector(b,"curve_ev",curve,65);
  }
  return TRUE;
}
