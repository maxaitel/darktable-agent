#include "plugin.inc"
DT_AGENT_HOOK
{
  dt_iop_colorzones_params_t *p=params;
  if(strcmp(action,"adjust")) return FALSE;
  static const char *const names[]={"lightness","chroma","hue",NULL};
  int ch=_choice(json_object_get_string_member_with_default(args,"channel",""),names);
  if(ch<0 || !_in_range(json_object_get_member(args,"x"),0,1)
     || !_in_range(json_object_get_member(args,"y"),0,1)
     || !_in_range(json_object_get_member(args,"radius"),0.0001,1))
  {
    *err=g_strdup("use channel lightness, chroma or hue, x/y in 0..1 and radius in (0,1]"); return FALSE;
  }
  dt_iop_colorzones_gui_data_t g={.zoom_factor=1};
  dt_iop_colorzones_get_params(p,&g,ch,json_object_get_double_member(args,"x"),
                  json_object_get_double_member(args,"y"),json_object_get_double_member(args,"radius"));
  _key_int(b,"channel",ch);
  _key_int(b,"nodes",p->curve_num_nodes[ch]);
  return TRUE;
}
