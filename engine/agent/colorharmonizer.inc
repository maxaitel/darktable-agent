#include "plugin.inc"
#include "probe.inc"
#include "common/image_cache.h"

#define HARMONY_SYNC "plugins/darkroom/colorharmonizer/sync_to_vectorscope"

static const char *const _agent_rules[]={"none","monochromatic","analogous","analogous_complementary",
  "complementary","split_complementary","dyad","triad","tetrad","square",NULL};
static const char *const _agent_widths[]={"normal","large","narrow","line",NULL};

static void _agent_push(const dt_iop_colorharmonizer_params_t *p,dt_color_harmony_guide_t *v)
{
  v->custom_n=0;
  if(p->rule==DT_COLORHARMONIZER_CUSTOM)
  {
    v->type=DT_COLOR_HARMONY_NONE;
    v->custom_n=CLAMP(p->num_custom_nodes,2,COLORHARMONIZER_MAX_NODES);
    for(int i=0;i<v->custom_n;i++) v->custom_angles[i]=_ucs_to_ryb_fast(p->custom_hue[i]);
  }
  else
  {
    v->type=p->rule+1;
    v->rotation=(int)roundf(_ucs_to_ryb_fast(p->anchor_hue)*360.f)%360;
  }
}

static void _agent_guide(JsonBuilder *b,const char *key,const dt_color_harmony_guide_t *v)
{
  json_builder_set_member_name(b,key);
  json_builder_begin_object(b);
  _key_str(b,"type",v->custom_n ? "custom":_agent_rules[v->type]);
  _key_str(b,"width",_agent_widths[v->width]);
  float nodes[COLORHARMONIZER_MAX_NODES]={0};
  int n=0;
  if(v->custom_n)
  {
    n=v->custom_n;
    memcpy(nodes,v->custom_angles,n*sizeof(float));
  }
  else if(v->type)
  {
    _key_int(b,"rotation",v->rotation);
    dt_color_harmony_get_sector_angles(v->type,v->rotation,nodes,&n);
  }
  for(int i=0;i<n;i++) nodes[i]*=360.f;
  _key_vector(b,"angles",nodes,n);
  json_builder_end_object(b);
}

DT_AGENT_HOOK
{
  dt_iop_colorharmonizer_params_t *p=params;
  dt_color_harmony_guide_t guide=self->dev->image_storage.color_harmony_guide;
  if((unsigned)guide.type>=DT_COLOR_HARMONY_N || (unsigned)guide.width>=DT_COLOR_HARMONY_WIDTH_N
     || (unsigned)guide.custom_n>4) dt_color_harmony_init(&guide);
  guide.rotation=(guide.rotation%360+360)%360;
  gboolean linked=dt_conf_get_bool(HARMONY_SYNC),write=FALSE;
  if(linked && !guide.type && p->rule==DT_COLORHARMONIZER_CUSTOM) _agent_push(p,&guide);
  if(!strcmp(action,"detect"))
  {
    dt_agent_probe_t t={.module=self,.stage=0};
    if(!dt_agent_preview(&t,NULL,err)) return FALSE;
    const dt_iop_order_iccprofile_info_t *profile=dt_ioppr_get_pipe_work_profile_info(pipe);
    if(!profile || t.dsc.channels!=4)
    {
      dt_free_align(t.pixels);
      *err=g_strdup("harmony detection requires a working RGB profile"); return FALSE;
    }
    float hist[COLORHARMONIZER_HUE_BINS]={0};
    _chroma_histogram(t.pixels,&t.roi,4,profile,hist);
    dt_free_align(t.pixels);
    dt_iop_colorharmonizer_params_t best=*p;
    _auto_detect_harmony(hist,COLORHARMONIZER_HUE_BINS,&best.rule,&best.anchor_hue);
    if(json_object_get_boolean_member_with_default(args,"histogram",FALSE)) _key_vector(b,"histogram",hist,COLORHARMONIZER_HUE_BINS);
    _key_str(b,"rule",_agent_rules[best.rule+1]);
    _key_float(b,"anchor_hue",best.anchor_hue);
    dt_color_harmony_guide_t detected=guide;
    _agent_push(&best,&detected);
    _agent_guide(b,"detected",&detected);
    if(json_object_get_boolean_member_with_default(args,"apply",TRUE))
    {
      *p=best;
      if(linked) { guide=detected; write=TRUE; }
    }
  }
  else if(!strcmp(action,"sync")) { _agent_push(p,&guide); write=TRUE; }
  else if(!strcmp(action,"guide"))
  {
    const char *const modes[]={"read","push","pull","on","off",NULL};
    const int sync=_choice(json_object_get_string_member_with_default(args,"sync","read"),modes);
    const gboolean edit=json_object_has_member(args,"type") || json_object_has_member(args,"angles") ||
                        json_object_has_member(args,"rotation");
    if(sync<0 || ((sync==1 || sync==3) && edit))
    {
      *err=g_strdup("sync=push or on copies the module to the guide. Use pull to import a guide"); return FALSE;
    }
    if(json_object_has_member(args,"width"))
    {
      const int width=_choice(json_object_get_string_member_with_default(args,"width",""),_agent_widths);
      if(width<0) { *err=g_strdup("choose width normal, large, narrow or line"); return FALSE; }
      guide.width=width;
      write=TRUE;
    }
    if(json_object_has_member(args,"angles"))
    {
      JsonArray *a=_arr(args,"angles");
      const int n=a?json_array_get_length(a):0;
      if(n<2 || n>4 || !_read_vector(a,guide.custom_angles,n,0,360) ||
         json_object_has_member(args,"type") || json_object_has_member(args,"rotation"))
      {
        *err=g_strdup("supply 2 to 4 custom RYB angles in degrees without type or rotation"); return FALSE;
      }
      guide.custom_n=n;
      guide.type=DT_COLOR_HARMONY_NONE;
      for(int i=0;i<n;i++) guide.custom_angles[i]=fmodf(guide.custom_angles[i],360.f)/360.f;
    }
    else if(edit)
    {
      int type=_choice(json_object_get_string_member_with_default(args,"type",_agent_rules[guide.type]),_agent_rules);
      JsonNode *rot=json_object_get_member(args,"rotation");
      if(type<0 || (rot && (!type || !_in_range(rot,0,360))))
      {
        *err=g_strdup("choose a named guide and rotation 0..360 degrees"); return FALSE;
      }
      guide.custom_n=0;
      guide.type=type;
      if(rot) guide.rotation=lround(json_node_get_double(rot))%360;
    }
    if(sync==1 || sync==3) { _agent_push(p,&guide); write=TRUE; }
    if(sync==3 || sync==4)
    {
      linked=sync==3;
      dt_conf_set_bool(HARMONY_SYNC,linked);
      if(!linked && guide.custom_n && !edit) { guide.custom_n=0; write=TRUE; }
    }
    if(sync==2 || (edit && linked && (guide.custom_n || guide.type)))
    {
      if(guide.custom_n)
      {
        p->rule=DT_COLORHARMONIZER_CUSTOM;
        p->num_custom_nodes=guide.custom_n;
        for(int i=0;i<guide.custom_n;i++) p->custom_hue[i]=_ryb_to_ucs_fast(guide.custom_angles[i]);
      }
      else if(guide.type)
      {
        p->rule=guide.type-1;
        p->anchor_hue=_ryb_to_ucs_fast(guide.rotation/360.f);
      }
      else { *err=g_strdup("choose a guide or push an existing rule first"); return FALSE; }
    }
    write|=edit;
  }
  else return FALSE;
  if(write)
  {
    dt_image_t *im=dt_image_cache_get(self->dev->image_storage.id,'w');
    if(!im) { *err=g_strdup("unable to save harmony guide"); return FALSE; }
    im->color_harmony_guide=self->dev->image_storage.color_harmony_guide=guide;
    dt_image_cache_write_release(im,DT_IMAGE_CACHE_RELAXED);
  }
  if(b)
  {
    _key_bool(b,"sync",linked);
    _key_bool(b,"guide_updated",write);
    _agent_guide(b,"guide",&guide);
    dt_color_harmony_guide_t model=guide;
    _agent_push(p,&model);
    _agent_guide(b,"module_guide",&model);
  }
  return TRUE;
}
