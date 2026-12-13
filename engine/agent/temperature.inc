#include "plugin.inc"

// GUI-free use of the actual camera matrices, temperature conversion and
// white balance preset interpolation. Only the matrix storage is needed.
DT_AGENT_HOOK
{
  dt_iop_temperature_params_t *p = params;
  dt_iop_temperature_gui_data_t matrices = { 0 };
  dt_iop_module_t local = *self;
  local.gui_data = &matrices;
  local.params = p;
  _prepare_matrices(&local);
  const dt_image_t *img = &self->dev->image_storage;
  const dt_dev_chroma_t *chr = &self->dev->chroma;
  const gboolean list=!strcmp(action,"assets");
  const gboolean temp=!strcmp(action,"temperature");
  const gboolean preset=!strcmp(action,"preset");
  if(!list && !temp && !preset) return FALSE;
  if(!list && self->hide_enable_button && !self->default_enabled)
  {
    *err = g_strdup("white balance is disabled on this image");
    return FALSE;
  }
  const char *name=json_object_get_string_member_with_default(args,"name","");
  const int tune=json_object_get_int_member_with_default(args,"tuning",0);
  if(preset && json_object_has_member(args,"tuning") &&
     (!_in_range(json_object_get_member(args,"tuning"),-1000,1000) ||
      json_object_get_double_member(args,"tuning")!=tune))
  {
    *err=g_strdup("tuning must be a listed integer or an integer between two tunings");
    return FALSE;
  }
  int mode = _params_mode(p,chr->as_shot,chr->wb.D65coeffs);
  if(temp || list)
  {
    const double *own = _own_coeffs(mode,chr->as_shot,chr->wb.D65coeffs);
    if(own) _temp_params_from_array(p,own);
  }
  if(temp)
  {
    float current_k=6500, current_t=1;
    _mul2temp(&local,p,&current_k,&current_t);
    JsonNode *k=json_object_get_member(args,"kelvin"), *t=json_object_get_member(args,"tint");
    if((!k && !t) || (k && !_in_range(k,DT_IOP_LOWEST_TEMPERATURE,DT_IOP_HIGHEST_TEMPERATURE))
       || (t && !_in_range(t,DT_IOP_LOWEST_TINT,DT_IOP_HIGHEST_TINT)))
    {
      *err=g_strdup("supply kelvin 1901..25000 or tint 0.135..2.326");
      return FALSE;
    }
    double coeffs[4];
    _temp2mul(&local,k ? json_node_get_double(k) : current_k,t ? json_node_get_double(t) : current_t,coeffs);
    for(int i=0;i<4;i++)
    {
      if(i!=1) coeffs[i]/=coeffs[1];
      if(i==3 && !isfinite(coeffs[i])) coeffs[i]=0;
      if(!isfinite(coeffs[i]))
      {
        *err=g_strdup("no usable white balance matrix for this image");
        return FALSE;
      }
    }
    coeffs[1]=1;
    _temp_params_from_array(p,coeffs);
    _update_preset(&local,DT_IOP_TEMP_USER);
  }
  int index=DT_IOP_NUM_OF_STD_TEMP_PRESETS;
  int selected = !g_ascii_strcasecmp(name,"as_shot") ? DT_IOP_TEMP_AS_SHOT :
    !g_ascii_strcasecmp(name,"d65") ? DT_IOP_TEMP_D65 : -1;
  const dt_wb_data *lo=NULL,*hi=NULL;
  const char *current=NULL;
  int match_tune=0;
  if(list)
  {
    _key_str(b,"camera",img->camera_makermodel);
    json_builder_set_member_name(b,"presets");
    json_builder_begin_array(b);
  }
  const int total = dt_image_is_ldr(img) ? 0 : dt_wb_presets_count();
  for(int i=0; i<total;)
  {
    const dt_wb_data *first=dt_wb_preset(i++);
    if(strcmp(img->camera_maker,first->make) || strcmp(img->camera_model,first->model)) continue;
    index++;
    if(list)
    {
      json_builder_begin_object(b);
      _key_str(b,"name",first->name);
      _key_int(b,"preset",index);
      json_builder_set_member_name(b,"tunings");
      json_builder_begin_array(b);
    }
    const gboolean use=preset && (!g_ascii_strcasecmp(name,first->name)
      || index==json_object_get_int_member_with_default(args,"preset",-1));
    if(use) selected=index;
    int j=i-1;
    for(;j<total;j++)
    {
      const dt_wb_data *entry=dt_wb_preset(j);
      if(strcmp(img->camera_maker,entry->make) || strcmp(img->camera_model,entry->model)
         || strcmp(first->name,entry->name)) break;
      if(list) json_builder_add_int_value(b,entry->tuning);
      if(use && entry->tuning<=tune && (!lo || lo->tuning<entry->tuning)) lo=entry;
      if(use && entry->tuning>=tune && (!hi || hi->tuning>entry->tuning)) hi=entry;
    }
    if(index<G_N_ELEMENTS(matrices.preset_num) && mode==index)
    {
      matrices.preset_num[index]=i-1;
      if(_match_camera_preset(&local,p,index,FALSE,&match_tune) ||
         _match_camera_preset(&local,p,index,TRUE,&match_tune)) current=first->name;
    }
    if(list) { json_builder_end_array(b); json_builder_end_object(b); }
    i=j;
  }
  if(list) json_builder_end_array(b);
  if(preset)
  {
    const double *own=_own_coeffs(selected,chr->as_shot,chr->wb.D65coeffs);
    if(own && !tune) _temp_params_from_array(p,own);
    else if(lo && hi)
    {
      if(lo==hi) _temp_params_from_array(p,lo->channels);
      else
      {
        dt_wb_data interpolated = { .tuning=tune };
        dt_wb_preset_interpolate(lo,hi,&interpolated);
        _temp_params_from_array(p,interpolated.channels);
      }
      current=lo->name;
      match_tune=tune;
    }
    else
    {
      *err=g_strdup("choose as_shot, d65 or a camera preset and tuning from asset_list");
      return FALSE;
    }
    _update_preset(&local,selected);
  }
  // A three-channel camera's unused fourth daylight multiplier can
  // be infinite. Only normalize that absent component for serialization.
  if(!isfinite(p->various)) p->various=0;
  mode=_params_mode(p,chr->as_shot,chr->wb.D65coeffs);
  const char *const names[]={"as_shot","spot","user","d65"};
  _key_str(b,"selected",mode>=0 && mode<4 ? names[mode] : current);
  if(mode>=5 && current) _key_int(b,"tuning",match_tune);
  float kelvin,tint;
  _mul2temp(&local,p,&kelvin,&tint);
  _key_float(b,"kelvin",kelvin);
  _key_float(b,"tint",tint);
  _key_vector(b,"coefficients",(const float *)p,4);
  _key_bool(b,"late_correction",p->late_correction && mode!=DT_IOP_TEMP_D65);
  return TRUE;
}
