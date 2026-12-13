#include "plugin.inc"

DT_AGENT_HOOK
{
  dt_iop_agx_params_t *p=params;
  if(!strcmp(action,"read_exposure"))
  {
    dt_iop_module_t work=*self;
    work.params=p;
    work.gui_data=NULL;
    _adjust_relative_exposure_from_exposure_params(&work,json_object_get_double_member(args,"effective_ev"));
    p->curve_gamma=_calculate_auto_gamma(p,CLAMPF(p->curve_pivot_x,_epsilon,1.f-_epsilon));
  }
  else if(!strcmp(action,"primaries"))
  {
    const char *name=json_object_get_string_member_with_default(args,"name","");
    if(!strcmp(name,"blender")) _set_blenderlike_primaries(p);
    else if(!strcmp(name,"smooth")) _set_smooth_primaries(p);
    else if(!strcmp(name,"unmodified")) _set_unmodified_primaries(p);
    else if(!strcmp(name,"from_pre")) _set_post_curve_primaries_from_pre(p);
    else { *err=g_strdup("choose blender, smooth, unmodified or from_pre"); return FALSE; }
    _key_bool(b,"enabled",!p->disable_primaries_adjustments);
    _key_bool(b,"reverse",p->completely_reverse_primaries);
    return TRUE;
  }
  else if(strcmp(action,"curve")) return FALSE;

  const tone_mapping_params_t t=_pipe_tone_mapping_params(p,pipe->output_headroom);
  _key_float(b,"pivot_ev",p->range_black_relative_ev+t.pivot_x*(p->range_white_relative_ev-p->range_black_relative_ev));
  _key_float(b,"gamma",t.curve_gamma);
  _key_bool(b,"toe_fallback",t.need_convex_toe);
  _key_bool(b,"shoulder_fallback",t.need_concave_shoulder);
  if(!strcmp(action,"curve"))
  {
    const float x[]={0,t.toe_transition_x,t.pivot_x,t.shoulder_transition_x,1};
    float y[5],curve[257];
    for(int i=0;i<5;i++) y[i]=_rendered_curve(x[i],&t);
    for(int i=0;i<=256;i++) curve[i]=_rendered_curve(i/256.f,&t);
    _key_vector(b,"x",x,5);
    _key_vector(b,"y",y,5);
    _key_vector(b,"curve",curve,257);
  }
  return TRUE;
}
