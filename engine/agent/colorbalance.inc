#include "plugin.inc"

// The panel represents the three stored RGB components as HSL with
// lightness fixed at one half. Factor is independent of the hue control.
DT_AGENT_HOOK
{
  if(strcmp(action,"wheel")) return FALSE;
  dt_iop_colorbalance_params_t *p=params;
  const char *const names[]={"lift","gamma","gain",NULL};
  int index=_choice(json_object_get_string_member_with_default(args,"band",""),names);
  JsonNode *hue=json_object_get_member(args,"hue");
  JsonNode *sat=json_object_get_member(args,"saturation");
  JsonNode *factor=json_object_get_member(args,"factor");
  if(index<0 || (hue && !_in_range(hue,0,360)) || (sat && !_in_range(sat,0,100))
     || (factor && !_in_range(factor,-100,100)))
  {
    *err=g_strdup("choose band=lift, gamma or gain. hue 0..360, saturation 0..100, factor -100..100");
    return FALSE;
  }
  float *bands[]={p->lift,p->gamma,p->gain};
  float *v=bands[index];
  dt_aligned_pixel_t rgb={v[CHANNEL_RED]/2,v[CHANNEL_GREEN]/2,v[CHANNEL_BLUE]/2};
  float h,s,l;
  rgb2hsl(rgb,&h,&s,&l);
  if(hue || sat)
  {
    h=hue ? json_node_get_double(hue)/360 : MAX(0.f,h);
    if(sat) s=json_node_get_double(sat)/100;
    if(hue && !s && !sat)
    {
      *err=g_strdup("a neutral wheel needs saturation together with hue");
      return FALSE;
    }
    hsl2rgb(rgb,h,s,.5f);
    for_three_channels(k) v[k+CHANNEL_RED]=2*rgb[k];
    rgb2hsl(rgb,&h,&s,&l);
  }
  if(factor) v[CHANNEL_FACTOR]=1+json_node_get_double(factor)/100;
  _key_str(b,"band",names[index]);
  _key_float(b,"hue",s>0 && h>=0 ? 360*h : NAN);
  _key_float(b,"saturation",100*s);
  _key_float(b,"factor",100*(v[CHANNEL_FACTOR]-1));
  _key_vector(b,"rgb",&v[CHANNEL_RED],3);
  return TRUE;
}
