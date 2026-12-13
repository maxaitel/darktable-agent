gboolean dt_agent_register_profile(const char *filename, gboolean input);

static const dt_colorspaces_color_profile_t *_lookup_profile(int type, const char *file, int direction)
{
  if(type==DT_COLORSPACE_FILE && (!file || !*file)) return NULL;
  const dt_colorspaces_color_profile_t *p=dt_colorspaces_get_profile(type,file,direction);
  if(!p && type==DT_COLORSPACE_FILE)
  {
    const gboolean input=direction==DT_PROFILE_DIRECTION_IN;
    if(!dt_colorspaces_get_profile(type,file,input ? DT_PROFILE_DIRECTION_IN : DT_PROFILE_DIRECTION_OUT)
       && dt_agent_register_profile(file,input))
      p=dt_colorspaces_get_profile(type,file,direction);
  }
  return p;
}

static GList *_profile_camera_list(dt_iop_module_t *m)
{
  GList *(*profiles)(dt_iop_module_t *)=NULL;
  return !strcmp(m->op,"colorin") && g_module_symbol(m->so->module,"dt_agent_camera_profiles",(gpointer *)&profiles)
    ? profiles(m) : NULL;
}

static gboolean _camera_profile_type(const GList *camera, const int type)
{
  for(const GList *l=camera;l;l=l->next)
    if(((dt_colorspaces_color_profile_t *)l->data)->type==type) return TRUE;
  return FALSE;
}

// Introspection lists every colorspace used anywhere in darktable.
// Limit each selector to the profiles the running pipeline can use.
static void _profile_choice(dt_iop_module_t *m, const GList *camera, const char *field, int type, JsonBuilder *b)
{
  const gboolean input=!strcmp(m->op,"colorin"), work=!strcmp(field,"type_work");
  if((!input && strcmp(m->op,"colorout")) || (!work && strcmp(field,"type"))) return;
  const int direction=work ? DT_PROFILE_DIRECTION_WORK : input ? DT_PROFILE_DIRECTION_IN : DT_PROFILE_DIRECTION_OUT;
  const char *key=work ? "filename_work" : "filename";
  const char *file=type==DT_COLORSPACE_FILE ? m->so->get_p(m->params,key) : "";
  if(type==DT_COLORSPACE_FILE) _key_str(b,"requires",key);
  _key_bool(b,"available",_lookup_profile(type,file,direction)!=NULL
                       || (!work && _camera_profile_type(camera,type)));
}

static const char *_profile_type_name(dt_iop_module_t *m, const char *field, const int value)
{
  const dt_introspection_field_t *f=_field(m,field);
  if(f && f->header.type==DT_INTROSPECTION_TYPE_ENUM)
    for(const dt_introspection_type_enum_tuple_t *e=f->Enum.values; e && e->name; e++)
      if(e->value==value) return e->name;
  return NULL;
}

static void _add_profile_entry(dt_iop_module_t *m, JsonBuilder *b, const dt_colorspaces_color_profile_t *p)
{
  json_builder_begin_object(b);
  _key_str(b,"type",_profile_type_name(m,"type",p->type));
  _key_int(b,"id",p->type);
  _key_str(b,"name",p->name);
  if(p->type==DT_COLORSPACE_FILE) _key_str(b,"filename",p->filename);
  json_builder_end_object(b);
}

static gboolean _profile_list(dt_iop_module_t *m, JsonBuilder *b)
{
  const gboolean input=!strcmp(m->op,"colorin");
  GList *camera=_profile_camera_list(m);
  const char *const keys[]={"input","working","output","histogram"};
  for(int k=input ? 0 : 2; k<(input ? 2 : 4); k++)
  {
    json_builder_set_member_name(b,keys[k]);
    json_builder_begin_array(b);
    if(k==0)
      for(GList *l=camera;l;l=l->next) _add_profile_entry(m,b,l->data);
    for(GList *l=darktable.color_profiles->profiles;l;l=l->next)
    {
      const dt_colorspaces_color_profile_t *p=l->data;
      const int pos=k==0 ? p->in_pos : k==1 ? p->work_pos : k==2 ? p->out_pos : p->category_pos;
      if(pos>=0) _add_profile_entry(m,b,p);
    }
    json_builder_end_array(b);
  }
  g_list_free_full(camera,free);
  return TRUE;
}

static gboolean _profile_validate(dt_iop_module_t *m, void *params, JsonObject *values, gchar **err)
{
  const gboolean input=!strcmp(m->op,"colorin");
  for(int work=0;work<=(int)input;work++)
  {
    const char *file=work ? "filename_work" : "filename",*key=work ? "type_work" : "type";
    const gboolean has_file=json_object_has_member(values,file);
    const gboolean has_key=json_object_has_member(values,key);
    if(!has_file && !has_key) continue;
    int *type=m->so->get_p(params,key);
    char *name=m->so->get_p(params,file);
    if(!type || !name) { *err=g_strdup("incomplete color profile parameters"); return FALSE; }
    if(has_file && *name && !has_key) *type=DT_COLORSPACE_FILE;
    if(*type!=DT_COLORSPACE_FILE)
    {
      if(has_file && *name)
      {
        *err=_ERR(API_E_PARAMS,file,"only file profiles accept a filename");
        return FALSE;
      }
      if(!_write_text(m,file,params,"",err)) return FALSE;
    }
    const int direction = work ? DT_PROFILE_DIRECTION_WORK : input ? DT_PROFILE_DIRECTION_IN : DT_PROFILE_DIRECTION_OUT;
    const dt_colorspaces_color_profile_t *profile=_lookup_profile(*type,name,direction);
    gboolean valid=profile!=NULL;
    if(!valid && input && !work)
    {
      GList *choices=_profile_camera_list(m);
      valid=_camera_profile_type(choices,*type);
      g_list_free_full(choices,free);
    }
    if(!valid)
    {
      *err=_ERRF(API_E_PARAMS,key,"unavailable %s profile. Choose a profile from asset_list",
                 work ? "working" : input ? "input" : "output");
      return FALSE;
    }
    if(*type==DT_COLORSPACE_FILE && !_write_text(m,file,params,profile->filename,err)) return FALSE;
  }
  return TRUE;
}

static const char *const _intent_names[]={"perceptual","relative","saturation","absolute",NULL};
static inline int _intent_arg(JsonNode *node)
{
  if(!node) return -1;
  if(_in_range(node,0,3) && json_node_get_int(node)==json_node_get_double(node)) return json_node_get_int(node);
  return json_node_get_value_type(node)==G_TYPE_STRING ? _choice(json_node_get_string(node),_intent_names) : -1;
}

static inline const dt_colorspaces_color_profile_t *_profile_arg(_session_t *session, JsonNode *node, int direction)
{
  if(!node) return NULL;
  int type=-1;
  const char *file="";
  if(_number(node)) type=json_node_get_int(node);
  else if(json_node_get_value_type(node)==G_TYPE_STRING)
  {
    const char *s=json_node_get_string(node);
    if(!session) return NULL;
    dt_iop_module_t *m=dt_iop_get_module_by_op_priority(session->dev->iop,"colorout",0);
    if(!m || !*s) return NULL;
    const dt_introspection_field_t *f=_field(m,"type");
    for(const dt_introspection_type_enum_tuple_t *e=f->Enum.values;e && e->name;e++)
    {
      if(!g_ascii_strcasecmp(e->name,s) || (g_str_has_prefix(e->name,"DT_COLORSPACE_")
         && !g_ascii_strcasecmp(e->name+strlen("DT_COLORSPACE_"),s)))
      {
        type=e->value;
        break;
      }
    }
    if(type<0) { file=s; type=DT_COLORSPACE_FILE; }
  }
  return _lookup_profile(type,file,direction);
}
