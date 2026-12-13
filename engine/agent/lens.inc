#include "plugin.inc"

// Keep the same database lock and query as _commit_params_lf. Lensfun owns
// the records, the caller owns just the array of pointers returned by Find*.
static const lfLens *_agent_lens_lookup(lfDatabase *db, const lfCamera *cam, const char *query)
{
  const lfLens **hits = db->FindLenses(cam,NULL,query,0);
  const lfLens *result = hits ? hits[0] : NULL;
  lf_free(hits);
  return result;
}

static const lfLens *_agent_lens_exact(lfDatabase *db, const lfCamera *cam, const char *name)
{
  const lfLens **hits = db->FindLenses(cam,NULL,NULL,LF_SEARCH_SORT_AND_UNIQUIFY);
  const lfLens *result = NULL;
  for(int i = 0; hits && hits[i]; ++i)
    if(!strcmp(hits[i]->Model,name)) { result = hits[i]; break; }
  lf_free(hits);
  return result;
}

static const lfLens *_agent_lens_select(lfDatabase *db, const lfCamera *cam, char *query, size_t size)
{
  const lfLens *found = _agent_lens_lookup(db,cam,query);
  if(found && !strcmp(found->Model,query)) return found;

  // A catalog name like "AF 56/1.4 XF" can fail Lensfun's numeric parser.
  // Store a shorter query only if a fresh renderer lookup picks that record.
  const lfLens *exact = _agent_lens_exact(db,cam,query);
  if(exact)
  {
    g_autofree char *shorter = g_strdup(query);
    for(char *end = shorter + strlen(shorter); end > shorter;)
    {
      --end;
      if(end == shorter || (*end != '/' && *end != ' ')) continue;
      *end = 0;
      if(_agent_lens_lookup(db,cam,shorter) == exact)
      {
        dt_strlcpy_to_fixed(query,shorter,size);
        return exact;
      }
    }
    return NULL;
  }
  if(found && strlen(found->Model) < size && _agent_lens_lookup(db,cam,found->Model) == found)
    dt_strlcpy_to_fixed(query,found->Model,size);
  return found;
}

static void _agent_lens_list(lfDatabase *db, const lfCamera *selected, JsonObject *args, JsonBuilder *b)
{
  const char *camera = json_object_get_string_member_with_default(args,"camera",NULL);
  const char *lens = json_object_get_string_member_with_default(args,"lens",NULL);
  const char *maker = json_object_get_string_member_with_default(args,"maker",NULL);
  const int limit = CLAMP(json_object_get_int_member_with_default(args,"limit",30),1,500);
  const int offset = CLAMP(json_object_get_int_member_with_default(args,"offset",0),0,100000);
  const gboolean all = json_object_get_boolean_member_with_default(args,"all",FALSE);
  dt_pthread_mutex_lock(&darktable.plugin_threadsafe);
  const lfCamera **matches = camera || maker ? db->FindCamerasExt(maker,camera,LF_SEARCH_LOOSE) : NULL;
  const lfCamera *const *cameras = camera || maker ? matches : db->GetCameras();
  json_builder_set_member_name(b,"cameras");
  json_builder_begin_array(b);
  int i=0;
  for(; cameras && cameras[i]; i++)
  {
    if(i<offset || i>=offset+limit) continue;
    const lfCamera *c=cameras[i];
    json_builder_begin_object(b);
    _key_str(b,"maker",c->Maker);
    _key_str(b,"model",c->Model);
    _key_str(b,"variant",c->Variant);
    _key_str(b,"mount",c->Mount);
    _key_float(b,"crop",c->CropFactor);
    json_builder_end_object(b);
  }
  json_builder_end_array(b);
  _key_int(b,"camera_count",i);
  const lfCamera *match = all ? NULL : camera ? (matches ? matches[0] : NULL) : selected;
  _key_str(b,"compatible_with",match ? match->Model : NULL);
  const lfLens **lenses = (camera && !match && !all) ? NULL :
    db->FindLenses(match,NULL,lens,LF_SEARCH_LOOSE | LF_SEARCH_SORT_AND_UNIQUIFY);
  const lfLens *fallback = (!lenses && lens && (!camera || match || all))
    ? _agent_lens_exact(db,match,lens) : NULL;
  const lfLens *single[] = { fallback, NULL };
  const lfLens **items = lenses ? lenses : single;
  json_builder_set_member_name(b,"lenses");
  json_builder_begin_array(b);
  for(i=0; items[i]; i++)
  {
    if(i<offset || i>=offset+limit) continue;
    const lfLens *l=items[i];
    json_builder_begin_object(b);
    _key_str(b,"maker",l->Maker);
    _key_str(b,"model",l->Model);
    _key_float(b,"min_focal",l->MinFocal);
    _key_float(b,"max_focal",l->MaxFocal);
    _key_float(b,"min_aperture",l->MinAperture);
    _key_float(b,"max_aperture",l->MaxAperture);
    _key_float(b,"crop",l->CropFactor);
    json_builder_end_object(b);
  }
  json_builder_end_array(b);
  _key_int(b,"lens_count",i);
  lf_free(lenses);
  lf_free(matches);
  dt_pthread_mutex_unlock(&darktable.plugin_threadsafe);
}

DT_AGENT_HOOK
{
  auto *p = (dt_iop_lens_params_t *)params;
  const auto *def = (const dt_iop_lens_params_t *)self->default_params;
  const gboolean list = !strcmp(action,"assets");
  const gboolean validate = !strcmp(action,"validate");
  const gboolean auto_scale = !strcmp(action,"autoscale");
  const gboolean upgrade = !strcmp(action,"upgrade");
  const gboolean select = validate && (json_object_has_member(args,"camera") || json_object_has_member(args,"lens"));
  if(!list && !validate && !auto_scale && !upgrade) return FALSE;
  if((list || auto_scale || upgrade) && !p->has_been_set)
  {
    const auto method = _get_method(self,p->method);
    *p = *def;
    p->method = method;
  }
  if(upgrade)
  {
    if(!_have_embedded_metadata(self))
    {
      *err = g_strdup("no embedded corrections for this image");
      return FALSE;
    }
    p->method = DT_IOP_LENS_METHOD_EMBEDDED_METADATA;
    p->md_version = DT_IOP_LENS_EMBEDDED_METADATA_VERSION_2;
    p->scale_md_v1 = 0.f;
    p->has_been_set = TRUE;
  }
  p->camera[sizeof(p->camera)-1] = 0;
  p->lens[sizeof(p->lens)-1] = 0;
  auto *db = ((dt_iop_lens_global_data_t *)self->global_data)->db;
  if(!db) { *err = g_strdup("no Lensfun database"); return FALSE; }
  const auto *old = (const dt_iop_lens_params_t *)self->params;
  const gboolean change_camera = select && strcmp(old->camera,p->camera);
  const gboolean change_lens = select && strcmp(old->lens,p->lens);
  dt_pthread_mutex_lock(&darktable.plugin_threadsafe);
  const lfCamera **cams = *p->camera ? db->FindCamerasExt(NULL,p->camera,0) : NULL;
  const lfCamera *cam = cams ? cams[0] : NULL;
  const lfLens *lens = !*p->lens ? NULL : change_lens
    ? _agent_lens_select(db,cam,p->lens,sizeof(p->lens))
    : _agent_lens_lookup(db,cam,p->lens);
  lf_free(cams);
  dt_pthread_mutex_unlock(&darktable.plugin_threadsafe);
  if(select)
  {
    if((change_camera && *p->camera && !cam) || (change_lens && *p->lens && !lens))
    {
      *err = g_strdup("no matching Lensfun camera or compatible lens. Use asset_list to see model names");
      return FALSE;
    }
    if(change_camera || change_lens)
    {
      if(cam)
      {
        dt_strlcpy_to_fixed(p->camera,cam->Model,sizeof(p->camera));
        if(!json_object_has_member(args,"crop")) p->crop=cam->CropFactor;
      }
      if(lens)
      {
        if(lens->MinFocal>=lens->MaxFocal && !json_object_has_member(args,"focal")) p->focal=lens->MinFocal;
      }
      if(!json_object_has_member(args,"method")) p->method=DT_IOP_LENS_METHOD_LENSFUN;
      if(!json_object_has_member(args,"scale")) p->scale=_get_autoscale_lf(self,p,cam);
    }
  }
  if(auto_scale)
  {
    if(p->method==DT_IOP_LENS_METHOD_LENSFUN && lens)
      p->scale=_get_autoscale_lf(self,p,cam);
    else if(p->method==DT_IOP_LENS_METHOD_EMBEDDED_METADATA && _have_embedded_metadata(self))
      p->scale_md=1.0f;
    else
    {
      *err=g_strdup("select a matching lens or embedded correction before autoscaling");
      return FALSE;
    }
    p->has_been_set = TRUE;
  }
  if(validate && !select) return TRUE;
  _key_bool(b,"embedded",_have_embedded_metadata(self));
  _key_bool(b,"automatic",!p->has_been_set && (!validate || json_object_has_member(args,"has_been_set")));
  _key_str(b,"matched_camera",cam ? cam->Model : NULL);
  _key_str(b,"matched_lens",lens ? lens->Model : NULL);
  _key_str(b,"default_camera",def->camera);
  _key_str(b,"default_lens",def->lens);
  if(list)
  {
    char data[PATH_MAX]={0};
    dt_loc_get_datadir(data,sizeof(data));
    g_autofree char *dbfile=g_build_filename(data,"..","lensfun","version_1","timestamp.txt",NULL);
    g_autofree char *timestamp=NULL;
    if(g_file_get_contents(dbfile,&timestamp,NULL,NULL))
      _key_int(b,"calibration_timestamp",g_ascii_strtoll(timestamp,NULL,10));
    _agent_lens_list(db,cam,args,b);
    if(lens) _key_float(b,"autoscale",_get_autoscale_lf(self,p,cam));
  }
  if(p->method==DT_IOP_LENS_METHOD_LENSFUN && !lens)
    _key_str(b,"warning","no compatible Lensfun correction");
  if(p->method==DT_IOP_LENS_METHOD_EMBEDDED_METADATA && !_have_embedded_metadata(self))
    _key_str(b,"warning","no embedded corrections");
  dt_dev_pixelpipe_iop_t piece = {};
  dt_iop_lens_params_t active = *p;
  active.has_been_set=TRUE;
  init_pipe(self,NULL,&piece);
  commit_params(self,&active,NULL,&piece);
  auto *d = (dt_iop_lens_data_t *)piece.data;
  int applied = 0;
  if(p->method==DT_IOP_LENS_METHOD_EMBEDDED_METADATA)
    applied = _check_corrections_md(d);
  if(p->method==DT_IOP_LENS_METHOD_LENSFUN && lens)
  {
    dt_pthread_mutex_lock(&darktable.plugin_threadsafe);
    int mods=0;
    const int flags=dt_image_is_monochrome(&self->dev->image_storage) ? LF_MODIFY_ALL & ~LF_MODIFY_TCA : LF_MODIFY_ALL;
    delete _get_modifier(&mods,self->dev->image_storage.width,self->dev->image_storage.height,d,flags,FALSE);
    dt_pthread_mutex_unlock(&darktable.plugin_threadsafe);
    applied = _modflags_from_lensfun_mods(mods);
  }
  _key_bool(b,"tca",applied & DT_IOP_LENS_MODIFY_FLAG_TCA);
  _key_bool(b,"vignetting",applied & DT_IOP_LENS_MODIFY_FLAG_VIGNETTING);
  _key_bool(b,"distortion",applied & DT_IOP_LENS_MODIFY_FLAG_DISTORTION);
  cleanup_pipe(self,NULL,&piece);
  return TRUE;
}
