// The introspection generator rejects doubles because of platform padding.
// Legacy CLAHE v1 stores precisely two adjacent doubles. Keep that XMP layout.
static dt_introspection_field_t *_agent_fields(const dt_iop_module_t *m)
{
  if(m->so->have_introspection) return m->so->get_introspection_linear();
  if(!strcmp(m->op,"clahe") && m->version()==1 && m->params_size==2*sizeof(double))
  {
    static dt_introspection_field_t fields[] = {
      { .Double = { { DT_INTROSPECTION_TYPE_DOUBLE,"double","radius","radius","radius",sizeof(double),0,NULL },
                    0,256,64 } },
      { .Double = { { DT_INTROSPECTION_TYPE_DOUBLE,"double","slope","slope","slope",sizeof(double),sizeof(double),NULL },
                    1,3,1.25 } },
      { .header.type = DT_INTROSPECTION_TYPE_NONE }
    };
    return fields;
  }
  return NULL;
}

// Several legacy parameters are plain integers controlled by a limited
// combobox, scale bar or fixed-size table. The introspection generator
// otherwise advertises the full range of a machine integer.
static gboolean _module_range(const dt_iop_module_t *m, const dt_introspection_field_t *f,
                              double *lo, double *hi, double *def)
{
  if(!_range(f, lo, hi, def)) return FALSE;
  static const struct { const char *op, *name; int lo,hi; } limits[] = {
    {"ashift","last_drawn_lines_count",0,50},
    {"basecurve","exposure_fusion",0,2},
    {"colorchecker","num_patches",1,49},
    {"colortransfer","n",0,5},
    {"filmic","interpolator",0,3}, {"filmic","preserve_color",0,1},
    {"overlay","alignment",0,8}, {"watermark","alignment",0,8},
    {"retouch","num_scales",0,15}, {"retouch","merge_from_scale",0,15},
    {"retouch","curr_scale",0,16},
    {"zonesystem","size",2,24},
  };
  for(int i=0;i<G_N_ELEMENTS(limits);i++)
    if(!strcmp(m->op,limits[i].op) && !strcmp(f->header.name,limits[i].name))
    {
      *lo=limits[i].lo;
      *hi=limits[i].hi;
      break;
    }
  return TRUE;
}

static const char *_value_kind(const dt_introspection_field_t *f)
{
  switch(f->header.type)
  {
    case DT_INTROSPECTION_TYPE_ENUM: return "enum";
    case DT_INTROSPECTION_TYPE_FLOAT:
    case DT_INTROSPECTION_TYPE_DOUBLE: return "number";
    case DT_INTROSPECTION_TYPE_BOOL: return "boolean";
    default: return "integer";
  }
}

static gboolean _check_series(const dt_iop_module_t *m, void *p, JsonObject *values, gchar **err)
{
  if(!strcmp(m->op, "retouch"))
  {
    const int scales=*(int *)m->get_p(p,"num_scales");
    int *merge=m->get_p(p,"merge_from_scale"), *current=m->get_p(p,"curr_scale");
    if(json_object_has_member(values,"num_scales"))
    {
      if(!json_object_has_member(values,"merge_from_scale")) *merge=MIN(*merge,scales);
      if(!json_object_has_member(values,"curr_scale")) *current=MIN(*current,scales+1);
    }
    const float *levels=m->get_p(p,"preview_levels");
    const float *fill=m->get_p(p,"fill_color");
    if(*merge>scales || *current>scales+1)
      *err=_ERR(API_E_PARAMS,"values","merge_from_scale is at most num_scales, curr_scale at most num_scales+1");
    else if(levels[0]<-3 || levels[2]>3 || levels[0]>=levels[1] || levels[1]>=levels[2])
      *err=_ERR(API_E_PARAMS,"values","preview_levels must increase from black to white in -3..3");
    else if(*(int *)m->get_p(p,"max_heal_iter")<0)
      *err=_ERR(API_E_PARAMS,"values","max_heal_iter must be nonnegative");
    else for(int i=0;i<3;i++)
      if(fill[i]<0 || fill[i]>1)
      {
        *err=_ERR(API_E_PARAMS,"values","fill_color is working RGB in 0..1");
        break;
      }
  }
  else if(!strcmp(m->op,"toneequal") && *(float *)m->get_p(p,"smoothing")<=0)
    *err=_ERR(API_E_PARAMS,"values","smoothing stores a positive sigma. Use module_action curve for the slider");
  else if(!strcmp(m->op,"filmicrgb") && json_object_has_member(values,"output_power")
          && json_object_has_member(values,"auto_hardness") && *(gboolean *)m->get_p(p,"auto_hardness")
          && *(float *)m->get_p(p,"output_power")!=*(float *)m->get_p(m->params,"output_power"))
    *err=_ERR(API_E_PARAMS,"auto_hardness","turn off auto_hardness to set output_power or omit the manual value");
  return !*err;
}

// Generated enum tables also contain array-length sentinels. Calibration's
// experimental detector entries are compiled out of the pinned desktop.
static gboolean _menu_option(const dt_introspection_type_enum_tuple_t *e)
{
  return !g_str_has_suffix(e->name,"_LAST")
         && strcmp(e->name,"DT_IOP_CANVAS_COLOR_COUNT")
         && strcmp(e->name,"DT_ILLUMINANT_DETECT_SURFACES")
         && strcmp(e->name,"DT_ILLUMINANT_DETECT_EDGES");
}
