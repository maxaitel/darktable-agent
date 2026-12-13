// Object masks store raw-space prompts alongside the raster. A later edit
// projects those prompts into the current crop and restores the last mask
// into the decoder. The native store merges the area outside that crop.
static gboolean _encode_object(const int size,gchar **err)
{
  if(!dt_ai_registry_is_enabled() || _seg_job)
  { *err=g_strdup("object model disabled or busy"); return FALSE; }
  if(!_seg_model(err)) return FALSE;
  _session_t *s=_cur;
  g_autofree uint8_t *rgb=NULL;
  g_autofree gchar *key=NULL;
  int w=0,h=0;
  if(!_seg_input(size,&s,&rgb,&w,&h,&key,err)) return FALSE;
  if(!rgb) return TRUE;
  g_clear_pointer(&_seg_key,g_free);
  dt_seg_reset_encoding(_seg);
  if(!dt_seg_encode_image(_seg,rgb,w,h))
  {
    dt_seg_free(_seg);
    _seg=NULL;
    dt_ai_env_set_provider(_seg_env,DT_AI_PROVIDER_CPU);
    if(!_seg_model(err)) return FALSE;
    if(!dt_seg_encode_image(_seg,rgb,w,h))
    { *err=g_strdup("failed to encode image for segmentation"); return FALSE; }
  }
  _seg_w=w;
  _seg_h=h;
  _seg_key=g_steal_pointer(&key);
  return TRUE;
}

static gboolean _segment(JsonObject *args,dt_iop_module_t *m,JsonBuilder *b,float **out,
                          int *mw,int *mh,float *threshold,gint64 *encoded,gchar **err)
{
  const dt_imgid_t id=m->dev->image_storage.id;
  const int size=json_object_get_int_member_with_default(args,"render_size",dt_conf_get_int("plugins/darkroom/masks/object/render_size"));
  const int passes=json_object_get_int_member_with_default(args,"passes",dt_conf_get_int("plugins/darkroom/masks/object/refine_passes"));
  *threshold=json_object_get_double_member_with_default(args,"threshold",dt_conf_get_float("plugins/darkroom/masks/object/threshold"));
  const dt_mask_id_t formid=json_object_get_int_member_with_default(args,"formid",0);
  const gboolean append=json_object_get_boolean_member_with_default(args,"append",FALSE);
  const gboolean trace=json_object_get_boolean_member_with_default(args,"vectorize",FALSE);
  dt_masks_form_t *old=formid?dt_masks_get_from_id(m->dev,formid):NULL;
  if((append && !formid) || (formid && (trace || !old || !(old->type & DT_MASKS_OBJECT)
      || !_form_holds(m->dev,_blend_root(m),formid,0))))
  { *err=g_strdup("supply an existing pixel object on this module for a prompt edit"); return FALSE; }
  JsonArray *input=_arr(args,"points");
  const int n=input?json_array_get_length(input):0;
  const int prev=append && old->points ? g_list_length(old->points->next) : 0;
  if(n+prev<1 || n+prev>2048 || size<1024 || size>6144 || passes<1 || passes>3
     || *threshold<0.3f || *threshold>0.9f)
  { *err=g_strdup("use 1..2048 prompts, render_size 1024..6144, passes 1..3 and threshold 0.3..0.9"); return FALSE; }
  _pipe_sync(_cur);
  const float pw=_cur->pipe.processed_width,ph=_cur->pipe.processed_height;
  const float iw=_cur->pipe.iwidth,ih=_cur->pipe.iheight;
  g_autofree dt_seg_point_t *raw=g_new0(dt_seg_point_t,n+prev);
  g_autofree dt_seg_point_t *points=g_new0(dt_seg_point_t,n+prev+passes+2);
  int count=0;
  gboolean positive=FALSE;
  GList *prior=prev ? old->points->next : NULL;
  for(int i=0;i<n+prev;i++)
  {
    float xy[2]={0};
    int label;
    if(i<prev)
    {
      dt_masks_point_object_t *p=prior->data;
      prior=prior->next;
      label=p->prompt.label>0;
      raw[i]=(dt_seg_point_t){p->prompt.pos[0],p->prompt.pos[1],label};
      xy[0]=raw[i].x*iw;
      xy[1]=raw[i].y*ih;
      if(!_full_transform(_cur,FALSE,0,DT_DEV_TRANSFORM_DIR_ALL,xy,1)) continue;
      if(!(xy[0]>=0 && xy[0]<=pw && xy[1]>=0 && xy[1]<=ph)) continue;
    }
    else
    {
      JsonNode *node=json_array_get_element(input,i-prev);
      JsonObject *p=JSON_NODE_HOLDS_OBJECT(node)?json_node_get_object(node):NULL;
      if(!p || !_in_range(json_object_get_member(p,"x"),0,1) || !_in_range(json_object_get_member(p,"y"),0,1))
      { *err=g_strdup("each point needs x,y in the frame"); return FALSE; }
      label=json_object_get_boolean_member_with_default(p,"include",TRUE);
      xy[0]=json_object_get_double_member(p,"x")*pw;
      xy[1]=json_object_get_double_member(p,"y")*ph;
      float loc[]={xy[0],xy[1]};
      if(!_full_transform(_cur,TRUE,0,DT_DEV_TRANSFORM_DIR_ALL,loc,1) || !isfinite(loc[0]) || !isfinite(loc[1]))
      { *err=g_strdup("could not locate prompt in the input image"); return FALSE; }
      raw[i]=(dt_seg_point_t){loc[0]/iw,loc[1]/ih,label};
    }
    positive|=label;
    points[count++]=(dt_seg_point_t){xy[0],xy[1],label};
  }
  if(!positive) { *err=g_strdup("include at least one foreground point in the visible frame"); return FALSE; }
  if(json_object_get_boolean_member_with_default(args,"refresh",FALSE)) g_clear_pointer(&_seg_key,g_free);
  if(!_encode_object(size,err)) return FALSE;
  *encoded=g_get_monotonic_time();
  for(int i=0;i<count;i++)
  {
    points[i].x=CLAMP(points[i].x*_seg_grid.scale,0,_seg_w-1);
    points[i].y=CLAMP(points[i].y*_seg_grid.scale,0,_seg_h-1);
  }
  dt_seg_reset_prev_mask(_seg);
  const dt_dtdata_ref_t *existing=old?dt_masks_pixel_ref(old):NULL;
  if(append && existing)
  {
    dt_masks_pixel_cache_t *cache=dt_masks_pixel_get(id,existing,NULL);
    g_autofree float *last=cache?g_try_new(float,(size_t)_seg_w*_seg_h):NULL;
    if(last && dt_masks_pixel_to_render(cache,&_seg_grid,_seg_w,_seg_h,last))
      dt_seg_set_prev_mask(_seg,last,_seg_w,_seg_h);
    else _key_str(b,"warning","previous raster unavailable, recomputing from prompts");
    dt_masks_pixel_release(cache);
  }
  GList *overrides=NULL;
  const char *keys[]={"boundary","iterations","sigma_color","weight"};
  const char *conf[]={"refine_boundary","refine_boundary_iterations","refine_boundary_sigma_color","refine_boundary_weight_bilateral"};
  for(size_t k=0;k<G_N_ELEMENTS(keys);k++)
  {
    JsonNode *v=json_object_get_member(args,keys[k]);
    if(!v) continue;
    g_autofree char *path=g_strconcat("plugins/darkroom/masks/object/",conf[k],NULL);
    g_autofree char *val=json_to_string(v,FALSE);
    _conf_override(&overrides,path,val);
  }
  float *mask=dt_masks_object_decode(_seg,points,count,passes,*threshold,mw,mh);
  _conf_restore(overrides);
  if(!mask || *mw<=0 || *mh<=0)
  { g_free(mask); *err=g_strdup("the model did not produce a mask"); return FALSE; }
  _key_str(b,"model",dt_seg_get_model_id(_seg));
  _key_int(b,"prompt_count",n+prev);
  _key_int(b,"visible_prompts",count);
  if(trace) { *out=mask; return TRUE; }

  size_t selected=0;
  for(size_t k=0;k<(size_t)*mw * *mh;k++) if(mask[k]>=*threshold) selected++;
  _key_float(b,"area",(double)selected/((size_t)*mw * *mh));
  const double d=fmin(1.,fmin(fmax(*mw/pw,*mh/ph),(double)DT_MASKS_PIXEL_MAX_STORED/MAX(iw,ih)));
  const int tw=MAX(1,(int)ceil(d*iw)),th=MAX(1,(int)ceil(d*ih));
  dt_masks_point_object_t *head=g_new0(dt_masks_point_object_t,1);
  const char *model=dt_seg_get_model_id(_seg);
  g_autofree char *producer=g_strdup_printf("%s %s",model,dt_ai_model_get_version(model));
  const gboolean ok=dt_masks_pixel_store(id,mask,*mw,*mh,&_seg_grid,tw,th,existing,producer,&head->ref);
  g_free(mask);
  if(!ok) { g_free(head); *err=g_strdup("could not save object pixels"); return FALSE; }

  dt_masks_form_t *form=old?old:dt_masks_create(DT_MASKS_OBJECT);
  if(old) g_list_free_full(form->points,free);
  form->points=NULL;
  for(int i=n+prev-1;i>=0;i--)
  {
    dt_masks_point_object_t *pt=g_new0(dt_masks_point_object_t,1);
    pt->prompt.pos[0]=raw[i].x;
    pt->prompt.pos[1]=raw[i].y;
    pt->prompt.label=raw[i].label;
    form->points=g_list_prepend(form->points,pt);
  }
  form->points=g_list_prepend(form->points,head);
  _add_ref(b,&head->ref);
  _add_created(b,!old);
  if(old)
  {
    _key_int(b,"formid",formid);
    _mask_history(m,b);
    return TRUE;
  }
  return _mask_attach_ext(m,form,_combine_state(json_object_get_string_member_with_default(args,"combine","union")),
                           json_object_get_boolean_member_with_default(args,"inverted",FALSE),1,
                           json_object_get_string_member_with_default(args,"key",NULL),args,b);
}
