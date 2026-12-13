static void _pick_help(dt_iop_module_t *m,const dt_api_picker_t *pk,JsonBuilder *b)
{
  _key_bool(b,"read_only",!pk->apply);
  _key_bool(b,"output",pk->output);
  const char *why = !_applicable(m) ? "module unavailable for this image"
                     : pk->unavailable ? pk->unavailable(m) : NULL;
  _key_bool(b,"available",!why);
  if(why) _key_str(b,"unavailable",why);
  if(!strcmp(m->op,"exposure")) _key_str(b,"target","L* 0..100");
  else if(!strcmp(m->op,"channelmixerrgb")) _key_str(b,"target","[L*,C*,hue degrees], optional mixing boolean");
  else if(!strcmp(m->op,"colorbalancergb") && g_str_has_suffix(pk->control,"/hue"))
    _key_str(b,"modifier","opposite same");
  else if(!strcmp(m->op,"colorzones") || !strcmp(m->op,"rgbcurve") || !strcmp(m->op,"rgblevels"))
  {
    _key_str(b,"channel",!strcmp(m->op,"colorzones") ? "lightness chroma hue" : "red green blue");
    if(!strcmp(pk->control,"pickers/create curve")) _key_str(b,"modifier","flat positive negative");
  }
}

static gboolean _pick_options(dt_iop_module_t *m, const dt_api_picker_t *pk, JsonObject *p,
                               dt_api_pick_t *pick, gchar **err)
{
  const gboolean mixer=!strcmp(m->op,"channelmixerrgb"), zones=!strcmp(m->op,"colorzones");
  const gboolean rgb=!strcmp(m->op,"rgbcurve"), levels=!strcmp(m->op,"rgblevels");
  JsonNode *target=json_object_get_member(p,"target"), *mixing=json_object_get_member(p,"mixing");
  JsonNode *channel=json_object_get_member(p,"channel"), *modifier=json_object_get_member(p,"modifier");
  if(target)
  {
    if(!strcmp(m->op,"exposure") && _in_range(target,0,100))
      pick->target[0]=json_node_get_double(target);
    else if(!mixer || !_read_vector(_arr(p,"target"),pick->target,3,0,360)
            || pick->target[0]>100 || pick->target[1]>128)
    {
      *err=_ERR(API_E_PARAMS,"target","exposure takes L* 0..100. channelmixerrgb takes [L*,C*,hue degrees]");
      return FALSE;
    }
    pick->has_target=TRUE;
  }
  if(mixing)
  {
    if(!mixer || json_node_get_value_type(mixing)!=G_TYPE_BOOLEAN)
    {
      *err=_ERR(API_E_PARAMS,"mixing","mixing is a boolean for channelmixerrgb");
      return FALSE;
    }
    pick->has_mixing=TRUE;
    pick->mixing=json_node_get_boolean(mixing);
  }
  if(channel)
  {
    const char *chs=zones ? "lightness chroma hue":"red green blue";
    int ch=_in_range(channel,0,2) && json_node_get_double(channel)==json_node_get_int(channel)
      ? (int)json_node_get_int(channel) : _word_index(chs,json_object_get_string_member_with_default(p,"channel",""));
    if((!rgb && !levels && !zones) || ch<0)
    {
      *err=_ERR(API_E_PARAMS,"channel","choose a channel from picker_list");
      return FALSE;
    }
    if(ch>0 && pk->apply && ((rgb && !_param(m,"curve_autoscale")) || (levels && !_param(m,"autoscale"))))
    {
      *err=_ERR(API_E_PARAMS,"channel","choose independent channel mode first");
      return FALSE;
    }
    pick->channel=ch;
  }
  if(modifier)
  {
    const char *mod=json_object_get_string_member_with_default(p,"modifier","");
    int val=-1;
    if(!strcmp(m->op,"colorbalancergb") && g_str_has_suffix(pk->control,"/hue"))
      val=_word_index("opposite same",mod);
    if(!strcmp(pk->control,"pickers/create curve"))
      val=_word_index("flat positive negative",mod);
    if(val<0)
    {
      *err=_ERR(API_E_PARAMS,"modifier","choose a modifier from picker_list");
      return FALSE;
    }
    pick->modifier=val==2 ? -1:val;
  }
  return TRUE;
}

static gboolean _pick_report(dt_iop_module_t *m,const dt_api_pick_t *pick,JsonObject *p,JsonBuilder *b,gchar **err)
{
  if(!strcmp(m->op,"exposure") || !strcmp(m->op,"channelmixerrgb") || !strcmp(m->op,"colorchecker")
     || !strcmp(m->op,"satcurvergb"))
    return _plugin_call(m,"meter",m->params,p,b,err);
  if(!strcmp(m->op,"relight"))
    _key_vector(b,"lightness",(float[]){CLIP(pick->min[0]/100),CLIP(pick->mean[0]/100),CLIP(pick->max[0]/100)},3);
  if(!strcmp(m->op,"colorequal") && !strcmp(json_object_get_string_member_with_default(p,"control",""),"hue"))
  {
    int k=pick->max[2]-pick->min[2] > pick->max[3]-pick->min[3] ? 3 : 2;
    float hue[]={pick->min[k],pick->mean[k],pick->max[k]};
    for(int i=0;i<3;i++) hue[i]=360*(k==2 ? hue[i] : hue[i]<0.5f ? hue[i]+0.5f : hue[i]-0.5f);
    _key_vector(b,"hue_degrees",hue,3);
    _key_bool(b,"rotated",k==3);
  }
  if(json_object_has_member(p,"channel")) _key_int(b,"channel",pick->channel);
  return TRUE;
}
