#include "plugin.inc"
#include "probe.inc"

static gboolean _agent_selection(dt_iop_ashift_gui_data_t *g,JsonObject *args,const char *key,gboolean select)
{
  if(!json_object_has_member(args,key)) return TRUE;
  JsonArray *ids=_arr(args,key);
  if(!ids) return FALSE;
  if(select)
    for(int i=0;i<g->lines_count;i++) g->lines[i].type &= ~ASHIFT_LINE_SELECTED;
  for(guint k=0;k<json_array_get_length(ids);k++)
  {
    JsonNode *v=json_array_get_element(ids,k);
    if(!_in_range(v,0,g->lines_count-1) || json_node_get_double(v)!=floor(json_node_get_double(v))) return FALSE;
    dt_iop_ashift_line_t *line=g->lines+json_node_get_int(v);
    if(!(line->type & ASHIFT_LINE_RELEVANT)) return FALSE;
    if(select) line->type |= ASHIFT_LINE_SELECTED;
    else line->type &= ~ASHIFT_LINE_SELECTED;
  }
  return TRUE;
}

DT_AGENT_HOOK
{
  if(strcmp(action,"detect")) return FALSE;
  const char *const enhancements[]={"none","edges","detail","both",NULL};
  const int enhance=_choice(json_object_get_string_member_with_default(args,"enhance","none"),enhancements);
  const char *const fits[]={"none","auto","vertical","horizontal","both",NULL};
  const int fit=_choice(json_object_get_string_member_with_default(args,"fit","none"),fits);
  const int limit=CLAMP(json_object_get_int_member_with_default(args,"limit",40),0,1000);
  const int offset=CLAMP(json_object_get_int_member_with_default(args,"offset",0),0,G_MAXINT);
  if(enhance<0 || fit<0)
  {
    *err=g_strdup("choose enhance=none/edges/detail/both and fit=none/auto/vertical/horizontal/both");
    return FALSE;
  }
  dt_agent_probe_t t={.module=self,.stage=0};
  if(!dt_agent_preview(&t,NULL,err)) return FALSE;
  const int w=t.roi.width,h=t.roi.height;
  dt_iop_ashift_gui_data_t g={.lines_in_width=w,.lines_in_height=h,
    .rotation_range=ROTATION_RANGE_SOFT, .lensshift_v_range=LENSSHIFT_RANGE_SOFT,
    .lensshift_h_range=LENSSHIFT_RANGE_SOFT,.shear_range=SHEAR_RANGE_SOFT};
  gboolean ok=t.dsc.channels==4 && w>8 && h>8 &&
    line_detect(t.pixels,w,h,0,0,1.f,&g.lines,&g.lines_count,&g.vertical_count,&g.horizontal_count,
                &g.vertical_weight,&g.horizontal_weight,enhance,dt_image_is_raw(&self->dev->image_storage));
  dt_free_align(t.pixels);
  g_autofree dt_iop_ashift_line_t *lines=g.lines;
  if(!ok) { *err=g_strdup("could not detect structural lines"); return FALSE; }
  dt_iop_module_t work=*self;
  work.gui_data=&g;
  if(json_object_get_boolean_member_with_default(args,"ransac",TRUE) && !_remove_outliers(&work))
  {
    *err=g_strdup("could not reject outliers"); return FALSE;
  }
  g_autofree gboolean *inlier=g_new(gboolean,g.lines_count);
  for(int i=0;i<g.lines_count;i++) inlier[i]=!!(lines[i].type & ASHIFT_LINE_SELECTED);
  if(!_agent_selection(&g,args,"select",TRUE) || !_agent_selection(&g,args,"exclude",FALSE))
  {
    *err=g_strdup("select and exclude need arrays of detected line IDs"); return FALSE;
  }
  _update_lines_count(lines,g.lines_count,&g.vertical_count,&g.horizontal_count);
  float axis[]={0,0,1,0};
  if(!dt_agent_map(self,FALSE,axis,2)) { *err=g_strdup("cannot map perspective coordinates"); return FALSE; }
  const gboolean flipped=fabsf((axis[3]-axis[1])*pipe->processed_height) >
                         fabsf((axis[2]-axis[0])*pipe->processed_width);
  const int nv=flipped ? g.horizontal_count:g.vertical_count,nh=flipped ? g.vertical_count:g.horizontal_count;
  _key_int(b,"vertical",nv);
  _key_int(b,"horizontal",nh);
  json_builder_set_member_name(b,"selected");
  json_builder_begin_array(b);
  for(int i=0;i<g.lines_count;i++)
    if(lines[i].type & ASHIFT_LINE_SELECTED) json_builder_add_int_value(b,i);
  json_builder_end_array(b);
  int total=0;
  json_builder_set_member_name(b,"lines");
  json_builder_begin_array(b);
  for(int i=0;i<g.lines_count;i++)
  {
    const dt_iop_ashift_line_t *l=lines+i;
    if(!(l->type & ASHIFT_LINE_RELEVANT)) continue;
    if(total++<offset || total-offset>limit) continue;
    float xy[]={l->p1[0]/w,l->p1[1]/h,l->p2[0]/w,l->p2[1]/h};
    if(!dt_agent_map(self,FALSE,xy,2))
    {
      *err=g_strdup("cannot project a detected line"); return FALSE;
    }
    json_builder_begin_object(b);
    _key_int(b,"id",i);
    _key_str(b,"axis",!!(l->type&ASHIFT_LINE_DIRVERT)!=flipped ? "vertical":"horizontal");
    _key_vector(b,"points",xy,4);
    _key_float(b,"weight",l->weight);
    _key_bool(b,"inlier",inlier[i]);
    _key_bool(b,"selected",l->type & ASHIFT_LINE_SELECTED);
    json_builder_end_object(b);
  }
  json_builder_end_array(b);
  _key_int(b,"total",total);
  if(!fit) return TRUE;

  gboolean v=fit==1 ? nv>=MINIMUM_FITLINES : fit==2 || fit==4;
  gboolean hfit=fit==1 ? nh>=MINIMUM_FITLINES : fit==3 || fit==4;
  if(flipped) { const gboolean tmp=v;v=hfit;hfit=tmp; }
  const gboolean rotate=json_object_get_boolean_member_with_default(args,"rotation",TRUE);
  const gboolean lens=json_object_get_boolean_member_with_default(args,"lens_shift",TRUE);
  const gboolean shear=json_object_get_boolean_member_with_default(args,"shear",FALSE);
  if((!v && !hfit) || (v && g.vertical_count<MINIMUM_FITLINES) || (hfit && g.horizontal_count<MINIMUM_FITLINES))
  {
    *err=g_strdup_printf("need two selected lines per axis, found %d vertical and %d horizontal",nv,nh); return FALSE;
  }
  if((shear && !(v && hfit)) || !(rotate || lens || shear))
  {
    *err=g_strdup("choose rotation, lens_shift or shear. Shear requires both axes"); return FALSE;
  }
  const int dir=(rotate ? ASHIFT_FIT_ROTATION:0) | (shear ? ASHIFT_FIT_SHEAR:0)
    | (v ? ASHIFT_FIT_LINES_VERT:0) | (hfit ? ASHIFT_FIT_LINES_HOR:0)
    | (lens && v ? ASHIFT_FIT_LENS_VERT:0) | (lens && hfit ? ASHIFT_FIT_LENS_HOR:0);
  if(_nmsfit(&g,params,dir,FALSE)!=NMS_SUCCESS)
  {
    *err=g_strdup("fit did not converge safely. Refine the line selection or reduce the fit axes");
    return FALSE;
  }
  _key_bool(b,"autocrop_fitted",dt_iop_ashift_fit_crop(params,w,h));
  return TRUE;
}
