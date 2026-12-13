#include "plugin.inc"

static void _agent_noise(JsonBuilder *b, const dt_noiseprofile_t *profile, const char *name)
{
  json_builder_begin_object(b);
  _key_str(b,"name",name);
  _key_int(b,"iso",profile->iso);
  _key_vector(b,"a",profile->a,3);
  _key_vector(b,"b",profile->b,3);
  json_builder_end_object(b);
}

DT_AGENT_HOOK
{
  dt_iop_denoiseprofile_params_t *p=params;
  const gboolean list=!strcmp(action,"assets");
  if(!list && strcmp(action,"profile")) return FALSE;
  const dt_image_t *img=&self->dev->image_storage;
  GList *profiles=dt_noiseprofile_get_matching(img);
  gchar name[512]={ 0 };
  gboolean detected=FALSE;
  dt_noiseprofile_t automatic=dt_iop_denoiseprofile_get_auto_profile(self,profiles,name,sizeof(name),&detected,p->compensate_hilite_pres);
  _key_int(b,"image_iso",img->exif_iso);
  _key_str(b,"camera",img->camera_makermodel);
  _key_bool(b,"autodetected",detected);
  json_builder_set_member_name(b,"automatic");
  _agent_noise(b,&automatic,name);
  const char *want=json_object_get_string_member_with_default(args,"name","");
  const dt_noiseprofile_t *choice=NULL;
  if(!strcmp(want,"auto")) choice=&automatic;
  if(!strcmp(want,"generic")) choice=&dt_noiseprofile_generic;
  if(list)
  {
    json_builder_set_member_name(b,"profiles");
    json_builder_begin_array(b);
    _agent_noise(b,&dt_noiseprofile_generic,"generic");
  }
  const char *active=NULL;
  for(GList *l=profiles;l;l=l->next)
  {
    const dt_noiseprofile_t *profile=l->data;
    if(list) _agent_noise(b,profile,profile->name);
    if(!strcmp(want,profile->name)) choice=profile;
    if(!memcmp(p->a,profile->a,sizeof(p->a)) && !memcmp(p->b,profile->b,sizeof(p->b)))
      active=profile->name;
  }
  if(list) json_builder_end_array(b);
  else if(choice)
  {
    memcpy(p->a,choice->a,sizeof(p->a));
    memcpy(p->b,choice->b,sizeof(p->b));
    if(choice==&automatic) p->a[0]=-1.0f;
    active=want;
  }
  else *err=g_strdup("select auto, generic or a profile name from asset_list");
  if(!active && !memcmp(p->a,dt_noiseprofile_generic.a,sizeof(p->a))
     && !memcmp(p->b,dt_noiseprofile_generic.b,sizeof(p->b))) active="generic";
  _key_str(b,"selected",p->a[0]==-1.f ? "auto" : active ? active : "custom");
  g_list_free_full(profiles,dt_noiseprofile_free);
  return !*err;
}
