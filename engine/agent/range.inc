#include "range_api.inc"

// A row carries independent input and output ranges. Sampling either
// changes only its own slider and re-enables that side.
static gboolean _mask_pick(JsonObject *args,JsonBuilder *b,gchar **err)
{
  const gboolean measure=json_object_get_boolean_member_with_default(args,"measure",FALSE);
  dt_iop_module_t *m=measure?_blend_module(args,err):_editable_mask(args,err);
  if(!m) return FALSE;
  dt_develop_blend_params_t bp={0};
  dt_develop_blend_init_blend_parameters(&bp,m->blend_params->blend_cst);
  const char *key=_add_key(args,sizeof(((dt_masks_form_t *)NULL)->name),err);
  if(*err) return FALSE;
  const dt_mask_id_t id=json_object_get_int_member_with_default(args,"formid",0);
  const char *name=json_object_get_string_member_with_default(args,"channel","");
  const int output=g_str_has_suffix(name,"_out");
  const _channel_t *channel=NULL;
  for(const _channel_t *c=_channels_of(&bp);c && c->name;c++)
  {
    const int len=strlen(c->name);
    if(!strncmp(name,c->name,len) && !strcmp(name+len,output?"_out":"_in")) channel=c;
  }
  const int op=_combine_state(json_object_get_string_member_with_default(args,"combine","union"));
  const gboolean invert=json_object_get_boolean_member_with_default(args,"inverted",FALSE);
  const float opacity=json_object_get_double_member_with_default(args,"opacity",1);
  const gboolean member=key || json_object_has_member(args,"combine") || json_object_has_member(args,"inverted")
                          || json_object_has_member(args,"opacity");
  if(!channel || op<0 || opacity<0 || opacity>1 || ((id || measure) && member))
  { *err=g_strdup("choose a blend channel such as g_in or R_out. Only new rows take membership options"); return FALSE; }
  dt_masks_form_t *root=_blend_root(m);
  const dt_mask_id_t keyed=key?_keyed_form(root,key,0):NO_MASKID;
  if(dt_is_valid_maskid(keyed))
  { _add_created(b,FALSE); _key_int(b,"formid",keyed); return TRUE; }
  const int idx=channel->index+4*output;
  const dt_iop_gui_blendif_channel_t *table=dt_develop_blendif_channels_for_csp(bp.blend_cst);
  int tab=0;
  while(table && table[tab].label && table[tab].param_channels[output]!=idx) tab++;
  if(!table || !table[tab].label) { *err=g_strdup("unavailable channel"); return FALSE; }
  dt_masks_point_parametric_t row={.colorspace=bp.blend_cst,.channel=tab};
  memcpy(row.blendif_parameters,bp.blendif_parameters,sizeof(row.blendif_parameters));
  memcpy(row.blendif_boost_factors,bp.blendif_boost_factors,sizeof(row.blendif_boost_factors));
  dt_masks_form_t *form=id?dt_masks_get_from_id(m->dev,id):NULL;
  if(id)
  {
    if(!form || !(form->type & DT_MASKS_PARAMETRIC) || !form->points || !_form_holds(m->dev,root,id,0))
    { *err=g_strdup("formid must be a parametric element of this mask"); return FALSE; }
    row=*(dt_masks_point_parametric_t *)form->points->data;
    if(row.colorspace!=bp.blend_cst || row.channel!=tab)
    { *err=g_strdup("the form uses a different channel or blend space"); return FALSE; }
  }
  JsonNode *boost=json_object_get_member(args,"boost");
  if(boost)
  {
    if(!channel->boost || !_in_range(boost,0,18))
    { *err=g_strdup("boost requires a boostable channel and 0..18 EV"); return FALSE; }
    row.blendif_boost_factors[idx]=json_node_get_double(boost)+channel->boost_offset;
  }
  float area[4]={0};
  gboolean point;
  if(!_parse_area(args,area,&point,err)) return FALSE;
  const dt_api_picker_t picker={.op=m->op,.cst=dt_agent_channel_space(&row),.fixed_cst=TRUE,.output=TRUE};
  dt_api_pick_t pick;
  dt_iop_colorspace_type_t cst;
  if(!_pick_sample(_cur,m,&picker,area,point,FALSE,&pick,&cst,err)) return FALSE;
  dt_aligned_pixel_t slider;
  const gboolean reverse=dt_agent_channel_range(m,&_cur->pipe,&row,output,
    output?pick.output_min:pick.min,output?pick.output_max:pick.max,slider);
  const gboolean enabled=!(slider[1]==0 && slider[2]==1);
  row.blendif &= ~((1u<<idx)|(1u<<(16+idx)));
  row.blendif |= ((unsigned)enabled<<idx)|((unsigned)reverse<<(idx+16));
  row.disabled &= ~(1u<<output);
  const double factor=exp2(row.blendif_boost_factors[idx]);
  _key_str(b,"channel",name);
  _key_bool(b,"inverted_range",reverse);
  _key_bool(b,"effective",enabled);
  if(channel->boost) _key_float(b,"boost",row.blendif_boost_factors[idx]-channel->boost_offset);
  json_builder_set_member_name(b,"range");
  json_builder_begin_array(b);
  for(int i=0;i<4;i++)
  {
    row.blendif_parameters[4*idx+i]=slider[i];
    json_builder_add_double_value(b,_to_display(channel,slider[i],factor));
  }
  json_builder_end_array(b);
  if(measure) return TRUE;
  if(form)
  {
    _key_int(b,"formid",id);
    _add_created(b,FALSE);
    if(memcmp(form->points->data,&row,sizeof(row)))
    {
      memcpy(form->points->data,&row,sizeof(row));
      _mask_history(m,b);
    }
    return TRUE;
  }
  form=dt_masks_create(DT_MASKS_PARAMETRIC);
  dt_masks_point_parametric_t *created=g_new(dt_masks_point_parametric_t,1);
  *created=row;
  form->points=g_list_prepend(NULL,created);
  if(!_mask_attach_ext(m,form,op,invert,opacity,key,args,b)) return FALSE;
  _add_created(b,TRUE);
  return TRUE;
}
