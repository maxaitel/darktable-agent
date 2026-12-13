typedef gboolean (*_agent_hook_t)(dt_iop_module_t *, const char *, void *, JsonObject *, JsonBuilder *, gchar **, dt_dev_pixelpipe_t *);
static gboolean _plugin_call(dt_iop_module_t *m, const char *action, void *params,
                             JsonObject *args, JsonBuilder *b, gchar **err)
{
  _agent_hook_t fn = NULL;
  if(!g_module_symbol(m->so->module,"dt_agent_operation",(gpointer *)&fn))
  {
    *err = _ERRF(API_E_UNAVAILABLE,"operation","'%s' does not provide %s",m->op,action);
    return FALSE;
  }
  if(fn(m,action,params,args,b,err,_cur ? &_cur->pipe : NULL)) return TRUE;
  if(!*err) *err = _ERRF(API_E_PARAMS,"operation","'%s' could not perform %s",m->op,action);
  return FALSE;
}

// Never expose arbitrary byte arrays as paths, LUT contents or struct
// payloads. Only these strings may be set by name. Validate the complete
// proposed module before committing it to the edit.
static gboolean _string_setting(const dt_iop_module_t *m, const char *key)
{
  return (!strcmp(m->op,"colorin") && (!strcmp(key,"filename") || !strcmp(key,"filename_work")))
      || (!strcmp(m->op,"colorout") && !strcmp(key,"filename"))
      || (!strcmp(m->op,"watermark") && (!strcmp(key,"filename") || !strcmp(key,"text") || !strcmp(key,"font")))
      || (!strcmp(m->op,"lens") && (!strcmp(key,"camera") || !strcmp(key,"lens")))
      || (!strcmp(m->op,"lut3d") && (!strcmp(key,"filepath") || !strcmp(key,"lutname")));
}

static const dt_introspection_field_t *_char_array(const dt_iop_module_t *m, const char *name)
{
  if(!m->so->have_introspection) return NULL;
  for(dt_introspection_field_t *f=m->so->get_introspection_linear();
      f && f->header.type!=DT_INTROSPECTION_TYPE_NONE; f++)
    if(f->header.type==DT_INTROSPECTION_TYPE_ARRAY && f->Array.field->header.type==DT_INTROSPECTION_TYPE_CHAR
       && !strcmp(f->header.name,name) && f->header.offset+f->header.size<=m->params_size)
      return f;
  return NULL;
}

static void _read_text(JsonBuilder *b, const char *key, const dt_introspection_field_t *f, const void *params)
{
  const char *value=(const char *)params+f->header.offset;
  g_autofree char *v=g_utf8_make_valid(value,strnlen(value,f->header.size));
  _key_str(b,key,v);
}

static gboolean _write_text(const dt_iop_module_t *m, const char *name, void *params, const char *s, gchar **err)
{
  const dt_introspection_field_t *f = _char_array(m,name);
  if(!f || !s || strlen(s)>=f->header.size || !g_utf8_validate(s,-1,NULL))
  {
    *err = _ERRF(API_E_PARAMS,name,"field '%s' needs a UTF-8 string of at most %zu bytes",name,f ? f->header.size-1 : 0);
    return FALSE;
  }
  char *dest = (char *)params+f->header.offset;
  memset(dest,0,f->header.size);
  memcpy(dest,s,strlen(s));
  return TRUE;
}

static void _string_fields(const dt_iop_module_t *m, JsonBuilder *b)
{
  if(!m->so->have_introspection) return;
  for(dt_introspection_field_t *f=m->so->get_introspection_linear();
      f && f->header.type!=DT_INTROSPECTION_TYPE_NONE; f++)
  {
    const char *key=f->header.name;
    if(!_string_setting(m,key) && strcmp(m->op, "rasterfile")
       && (strcmp(m->op, "overlay") || strcmp(key, "filename"))) continue;
    if(f->header.type!=DT_INTROSPECTION_TYPE_ARRAY || !_char_array(m,key)) continue;
    json_builder_begin_object(b);
    _key_str(b,"name",key);
    _key_str(b,"type","string");
    _key_int(b,"max_bytes",f->header.size-1);
    _read_text(b,"value",f,m->params);
    _read_text(b,"default",f,m->default_params);
    json_builder_end_object(b);
  }
}

#include "profiles.inc"

static gboolean _check_assets(dt_iop_module_t *m, void *proposed, JsonObject *values, JsonBuilder *b, gchar **err)
{
  if(!strcmp(m->op,"colorin") || !strcmp(m->op,"colorout")) return _profile_validate(m,proposed,values,err);
  if(!strcmp(m->op,"temperature") && json_object_has_member(values,"preset"))
  {
    const int preset=*(int *)m->get_p(proposed,"preset");
    if(preset==*(int *)m->get_p(m->params,"preset") || preset==0 || preset==2 || preset==3) return TRUE;
    if(preset>4) return _plugin_call(m,"preset",proposed,values,b,err);
    *err=_ERR(API_E_PARAMS,"preset","use 0 (as shot), 2 (manual), 3 (D65), a camera preset from asset_list or picker_apply for a spot");
    return FALSE;
  }
  if(!strcmp(m->op,"overlay") && json_object_has_member(values,"imgid"))
  {
    const dt_imgid_t target=m->dev->image_storage.id;
    const dt_imgid_t source=*(dt_imgid_t *)m->so->get_p(proposed,"imgid");
    char path[PATH_MAX]={ 0 };
    if(dt_is_valid_imgid(source))
    {
      if(!_image_exists(source) || source==target || dt_overlay_used_by(source,target))
      {
        *err = _ERR(API_E_PARAMS,"imgid","unknown overlay source, self-reference or circular dependency");
        return FALSE;
      }
      dt_image_full_path(source,path,sizeof(path),NULL);
      if(!g_file_test(path,G_FILE_TEST_IS_REGULAR))
      {
        *err = _ERR(API_E_NOT_FOUND,"imgid","overlay file is missing, relink it to a valid image");
        return FALSE;
      }
    }
    _key_str(b,"filename",path);
    return _write_text(m,"filename",proposed,path,err);
  }
  if(!strcmp(m->op,"lens") || !strcmp(m->op,"spektrafilm") || (!strcmp(m->op,"watermark") && (json_object_has_member(values,"filename")
         || json_object_has_member(values,"text") || json_object_has_member(values,"font")))
     || (!strcmp(m->op,"lut3d") && (json_object_has_member(values,"filepath") || json_object_has_member(values,"lutname"))))
    return _plugin_call(m,"validate",proposed,values,b,err);
  return TRUE;
}
