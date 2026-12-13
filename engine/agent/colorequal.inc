#include "plugin.inc"

// The on-image cursor uses the UCS HSB buffer, not JzCzhz picker values.
DT_AGENT_HOOK
{
  dt_iop_colorequal_params_t *p=params;
  if(strcmp(action,"adjust")) return FALSE;
  static const char *const names[]={"hue","saturation","brightness",NULL};
  const int ch=_choice(json_object_get_string_member_with_default(args,"channel","hue"),names);
  const float max=ch==HUE ? 360:2;
  if(ch<0 || (json_object_has_member(args,"delta") && !_in_range(json_object_get_member(args,"delta"),-max,max)))
  {
    *err=g_strdup("choose hue (degrees), saturation or brightness (fractions) and a valid delta"); return FALSE;
  }
  float hue;
  if(json_object_has_member(args,"point"))
  {
    float box[4];
    if(json_object_has_member(args,"hue") || !_read_vector(_arr(args,"point"),box,2,0,1))
    {
      *err=g_strdup("choose point=[x,y] or hue in degrees"); return FALSE;
    }
    box[2]=box[0]; box[3]=box[1];
    dt_agent_probe_t t={.module=self,.stage=-1};
    if(!dt_agent_preview(&t,box,err)) return FALSE;
    int w=t.roi.width,h=t.roi.height;
    int x=MIN((int)(box[0]*w),w-1),y=MIN((int)(box[1]*h),h-1);
    const float *v=t.pixels+3*((size_t)y*w+x);
    hue=fmodf(rad2degf(v[0])-ANGLE_SHIFT+360,360);
    _key_float(b,"saturation",v[1]);
    _key_float(b,"brightness",v[2]);
    dt_free_align(t.pixels);
    if(!isfinite(hue)) return FALSE;
  }
  else if(_in_range(json_object_get_member(args,"hue"),0,360))
    hue=json_object_get_double_member(args,"hue");
  else { *err=g_strdup("supply hue=0..360 or a visible point"); return FALSE; }
  dt_iop_colorequal_gui_data_t g={.channel=ch};
  _key_float(b,"hue",hue);
  _key_float(b,"before",_gaussian_interp_value(p,&g,hue));
  const float move=json_object_get_double_member_with_default(args,"delta",0);
  if(move) _adjust_params_gaussian(NULL,p,&g,move,hue);
  _key_float(b,"after",_gaussian_interp_value(p,&g,hue));
  return TRUE;
}
