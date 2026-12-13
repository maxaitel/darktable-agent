#include "plugin.inc"

// Same transform as the spot measurement in _auto_set_illuminant.
// Illuminant, white balance and profiles come from the session pipe.
static gboolean _agent_spot(dt_iop_module_t *self,dt_iop_channelmixer_rgb_params_t *p,
                            dt_dev_pixelpipe_t *pipe,JsonObject *args,JsonBuilder *b)
{
  const dt_iop_order_iccprofile_info_t *wp=dt_ioppr_get_pipe_work_profile_info(pipe);
  if(!wp) return FALSE;
  const gboolean mixing=json_object_get_boolean_member_with_default(args,"mixing",
     !dt_conf_key_exists("darkroom/modules/channelmixerrgb/use_mixing")
     || dt_conf_get_bool("darkroom/modules/channelmixerrgb/use_mixing"));
  dt_aligned_pixel_t xyz={0},lab={0},lch={0},white={0},lms={0},out={0};
  dot_product(self->picked_color,wp->matrix_in,xyz);
  dt_XYZ_to_Lab(xyz,lab);
  dt_Lab_2_LCH(lab,lch);
  lch[2]*=360;
  _key_vector(b,"input_lch",lch,3);
  float x=p->x,y=p->y;
  _get_corrected_illuminant_xy(self,&pipe->wb,p,&x,&y);
  dt_adaptation_t kind=p->adaptation;
  if(p->illuminant==DT_ILLUMINANT_CAMERA || p->illuminant==DT_ILLUMINANT_FROM_WB)
    _check_if_close_to_daylight(x,y,NULL,NULL,&kind);
  illuminant_xy_to_XYZ(x,y,white);
  convert_any_XYZ_to_LMS(white,lms,kind);
  chroma_adapt_pixel(xyz,out,lms,kind,powf(0.818155f/MAX(NORM_MIN,lms[2]),0.0834f));
  if(mixing)
  {
    dt_colormatrix_t mix={{0}};
    float *rows[]={p->red,p->green,p->blue};
    gboolean norm[]={p->normalize_R,p->normalize_G,p->normalize_B};
    for_three_channels(i)
    {
      const float *row=rows[i];
      const float divisor=norm[i] ? MAX(NORM_MIN,row[0]+row[1]+row[2]) : 1;
      for_three_channels(j) mix[i][j]=row[j]/divisor;
    }
    dt_aligned_pixel_t mixed={0};
    convert_any_XYZ_to_LMS(out,lms,kind);
    dot_product(lms,mix,mixed);
    convert_any_LMS_to_XYZ(mixed,out,kind);
  }
  dt_XYZ_to_Lab(out,lab);
  dt_Lab_2_LCH(lab,lch);
  lch[2]*=360;
  _key_bool(b,"mixing",mixing);
  _key_vector(b,"output_lch",lch,3);
  return TRUE;
}

static void _agent_chart_patch(JsonBuilder *b,const dt_color_checker_patch *v)
{
  _key_str(b,"name",v->name);
  const float center[]={v->x,v->y};
  _key_vector(b,"center",center,2);
  _key_vector(b,"reference_lab",v->Lab,3);
}

static gboolean _agent_profile(dt_iop_module_t *self,dt_iop_channelmixer_rgb_params_t *p,const char *action,
                              JsonObject *args,JsonBuilder *b,gchar **err)
{
  static const char *const names[]={"xrite_2000","xrite_2014","spyder24","spyder48","spyder_photo",NULL};
  static const char *const opts[]={"none","low_saturation","high_saturation","skin","foliage","sky","average","maximum",NULL};
  const int index=_choice(json_object_get_string_member_with_default(args,"chart","xrite_2014"),names);
  const int opt=_choice(json_object_get_string_member_with_default(args,"optimize","none"),opts);
  if(index<0 || opt<0)
  {
    *err=g_strdup("use action=charts to see chart and optimizer names"); return FALSE;
  }
  if(!strcmp(action,"charts"))
  {
    json_builder_set_member_name(b,"charts");
    json_builder_begin_array(b);
    for(int i=0;names[i];i++)
    {
      const dt_color_checker_t *checker=dt_get_color_checker(i);
      json_builder_begin_object(b);
      _key_str(b,"id",names[i]);
      _key_str(b,"name",checker->name);
      _key_float(b,"height_over_width",checker->ratio);
      _key_int(b,"patches",checker->patches);
      _key_float(b,"radius",checker->radius);
      json_builder_end_object(b);
    }
    json_builder_end_array(b);
    json_builder_set_member_name(b,"optimizers");
    json_builder_begin_array(b);
    for(int i=0;opts[i];i++) json_builder_add_string_value(b,opts[i]);
    json_builder_end_array(b);
    if(json_object_has_member(args,"chart"))
    {
      const dt_color_checker_t *checker=dt_get_color_checker(index);
      json_builder_set_member_name(b,"patches");
      json_builder_begin_array(b);
      for(size_t i=0;i<checker->patches;i++)
      {
        json_builder_begin_object(b);
        _agent_chart_patch(b,&checker->values[i]);
        json_builder_end_object(b);
      }
      json_builder_end_array(b);
    }
    return TRUE;
  }
  _agent_chart_t t={.probe={.module=self,.stage=-2},.validate=!strcmp(action,"validate_chart")};
  dt_iop_channelmixer_rgb_gui_data_t *g=&t.data;
  g->checker=dt_get_color_checker(index);
  g->optimization=opt;
  g->safety_margin=json_object_get_double_member_with_default(args,"margin",.5);
  if(!(g->safety_margin>0 && g->safety_margin<=1) || g->checker->patches>G_N_ELEMENTS(t.pixels))
  {
    *err=g_strdup("set a patch scale margin in (0,1]"); return FALSE;
  }
  JsonArray *a=_arr(args,"quad");
  if(!a && !json_object_has_member(args,"quad") && p->checker_box_set)
    memcpy(t.points,p->checker_box,sizeof(t.points));
  else
    for(int i=0;i<4;i++)
    {
      JsonNode *v=a && json_array_get_length(a)==4 ? json_array_get_element(a,i):NULL;
      if(!v || !JSON_NODE_HOLDS_ARRAY(v) || !_read_vector(json_node_get_array(v),t.points+2*i,2,0,1))
      {
        *err=g_strdup("quad needs four [x,y] image fractions at chart guide corners, TL TR BR BL");
        return FALSE;
      }
    }
  const gboolean ok=dt_agent_preview(&t.probe,NULL,err);
  dt_free_align(g->delta_E_in);
  g_free(g->delta_E_label_text);
  if(!ok) return FALSE;
  if(t.issue) { *err=g_strdup(t.issue); return FALSE; }
  _key_str(b,"chart",names[index]);
  _key_vector(b,"checker_box",t.points,8);
  _key_float(b,"margin",g->safety_margin);
  _key_str(b,"normalization",t.exposure.normalization==DT_NORMALIZATION_KNOWN ? "known" :
    t.exposure.normalization==DT_NORMALIZATION_BAD_FIT ? "bad_fit":"upstream_unknown");
  if(t.exposure.normalization==DT_NORMALIZATION_KNOWN)
  {
    _key_float(b,"exposure",t.exposure.exposure_ev);
    _key_float(b,"black",t.exposure.black);
  }
  const char *const stages[]={"input","white_balance","output"};
  json_builder_set_member_name(b,"delta_e");
  json_builder_begin_object(b);
  for(int i=0;i<(t.validate?1:3);i++)
  {
    json_builder_set_member_name(b,t.validate?"output":stages[i]);
    json_builder_begin_object(b);
    _key_float(b,"mean",t.avg[i]);
    _key_float(b,"max",t.max[i]);
    json_builder_end_object(b);
  }
  json_builder_end_object(b);
  const float d=t.avg[t.validate?0:2];
  _key_str(b,"quality",d<=1.2f?"very good":d<=2.3f?"good":d<=3.4f?"passable":"bad");
  if(json_object_get_boolean_member_with_default(args,"patches",FALSE))
  {
    json_builder_set_member_name(b,"patches");
    json_builder_begin_array(b);
    for(size_t i=0;i<g->checker->patches;i++)
    {
      json_builder_begin_object(b);
      _agent_chart_patch(b,&g->checker->values[i]);
      _key_vector(b,"measured_lab",t.lab[i],3);
      _key_int(b,"pixels",t.pixels[i]);
      for(int k=0;k<(t.validate?1:3);k++) _key_float(b,t.validate?"output":stages[k],t.delta[k][i]);
      json_builder_end_object(b);
    }
    json_builder_end_array(b);
  }
  if(!t.validate)
  {
    if(!g->profile_ready || !dt_isfinite(g->colorchecker_xy[0]+g->colorchecker_xy[1]))
    {
      *err=g_strdup("color checker solver could not determine the illuminant"); return FALSE;
    }
    dt_iop_channelmixer_rgb_params_t proposed=*p;
    _commit_chart_profile(&proposed,g);
    _key_vector(b,"xy",g->colorchecker_xy,2);
    _key_str(b,"optimize",opts[opt]);
    _key_float(b,"temperature",proposed.temperature);
    const char *const rows[]={"red","green","blue"};
    for(int i=0;i<3;i++)
    {
      for(int j=0;j<3;j++)
        if(!dt_isfinite(g->mix[i][j])) { *err=g_strdup("singular chart fit"); return FALSE; }
      _key_vector(b,rows[i],g->mix[i],3);
    }
    if(json_object_get_boolean_member_with_default(args,"apply",FALSE))
    {
      proposed.checker_box_set=TRUE;
      memcpy(proposed.checker_box,t.points,sizeof(t.points));
      *p=proposed;
    }
  }
  return TRUE;
}

DT_AGENT_HOOK
{
  if(!strcmp(action,"illuminant"))
  {
    dt_iop_channelmixer_rgb_params_t *p=params;
    JsonNode *hue=json_object_get_member(args,"hue"), *chroma=json_object_get_member(args,"chroma");
    if(p->adaptation==DT_ADAPTATION_RGB || p->adaptation==DT_ADAPTATION_LAST)
    {
      *err=g_strdup("choose a chromatic adaptation method before adjusting the illuminant");
      return FALSE;
    }
    if((hue && !_in_range(hue,0,ILLUM_X_MAX)) || (chroma && !_in_range(chroma,0,ILLUM_Y_MAX)))
    {
      *err=g_strdup("illuminant hue 0..360 and chroma 0..300");
      return FALSE;
    }
    dt_aligned_pixel_t xyY={p->x,p->y,1},lch={0};
    _get_corrected_illuminant_xy(self,&pipe->wb,p,&xyY[0],&xyY[1]);
    dt_xyY_to_Lch(xyY,lch);
    if(hue || chroma)
    {
      lch[0]=100;
      if(hue) lch[2]=deg2radf(json_node_get_double(hue));
      if(chroma) lch[1]=json_node_get_double(chroma);
      dt_Lch_to_xyY(lch,xyY);
      if(!dt_isfinite(xyY[0]) || !dt_isfinite(xyY[1]) || xyY[1]<=0)
      {
        *err=g_strdup("hue and chroma give an invalid illuminant");
        return FALSE;
      }
      p->x=xyY[0];
      p->y=xyY[1];
      p->illuminant=DT_ILLUMINANT_CUSTOM;
      float t=xy_to_CCT(p->x,p->y);
      if(t<3000.f) t=CCT_reverse_lookup(p->x,p->y);
      p->temperature=CLAMP(t,TEMP_MIN,TEMP_MAX);
      dt_xyY_to_Lch(xyY,lch);
    }
    _key_float(b,"hue",rad2degf(lch[2]));
    _key_float(b,"chroma",lch[1]);
    _key_vector(b,"xy",xyY,2);
    _key_bool(b,"custom",p->illuminant==DT_ILLUMINANT_CUSTOM);
    return TRUE;
  }
  if(!strcmp(action,"charts") || !strcmp(action,"profile") || !strcmp(action,"validate_chart"))
    return _agent_profile(self,params,action,args,b,err);
  if(!strcmp(action,"meter")) return _agent_spot(self,params,pipe,args,b);
  return FALSE;
}
