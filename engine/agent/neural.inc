#include "common/ai_models.h"
#include <json-glib/json-glib.h>
#include "imageio/imageio_jpeg.h"
#include "plugin.inc"

// Reuse both desktop preview workers. Each returns its buffers directly
// instead of enqueuing an idle callback when capture is set.
static gboolean _agent_restore_preview(dt_imgid_t id,dt_neural_job_t *j,const char *path,
                                        JsonObject *p,JsonBuilder *b,gchar **err)
{
  const char *view=json_object_get_string_member_with_default(p,"preview","");
  const gboolean raw=j->task==NEURAL_TASK_RAW_DENOISE;
  dt_lib_neural_restore_t state={0};
  dt_lib_module_t panel={.data=&state};
  dt_pthread_mutex_init(&state.ctx_lock);
  dt_neural_preview_data_t *pd=g_new0(dt_neural_preview_data_t,1);
  pd->self=&panel;
  pd->capture=TRUE;
  pd->imgid=id;
  pd->task=j->task;
  pd->env=j->env;
  pd->scale=j->scale;
  pd->preview_w=json_object_get_int_member_with_default(p,"width",512);
  pd->preview_h=json_object_get_int_member_with_default(p,"height",512);
  pd->patch_center[0]=json_object_get_double_member_with_default(p,"x",.5);
  pd->patch_center[1]=json_object_get_double_member_with_default(p,"y",.5);
  int w=0,h=0;
  g_autofree float *before=NULL,*after=NULL;
  if(raw)
  {
    dt_neural_preview_result_raw_t *r=_preview_thread_raw(pd);
    if(r)
    {
      w=r->width; h=r->height;
      before=r->src_rgb; after=r->denoised_rgb;
      g_free(r->take_full_cfa);
      dt_free_align(r->take_full_lin);
      g_free(r->take_export_pixels);
      g_free(r);
    }
  }
  else
  {
    dt_neural_preview_result_t *r=_preview_thread(pd);
    if(r)
    {
      w=r->width; h=r->height;
      before=r->before; after=r->after;
      _key_int(b,"input_width",r->export_w);
      _key_int(b,"input_height",r->export_h);
      g_free(r->export_pixels);
      g_free(r);
    }
  }
  dt_restore_unref(state.cached_ctx);
  dt_pthread_mutex_destroy(&state.ctx_lock);
  if(!before || !after || w<=0 || h<=0)
  { *err=g_strdup("neural preview failed. Check sensor and active model"); return FALSE; }
  const int panels=!strcmp(view,"both")?2:1;
  float *detail=!raw && j->scale==1 && j->strength<100
    ? dt_restore_compute_dwt_detail(before,after,w,h):NULL;
  g_autofree uint8_t *pixels=g_new(uint8_t,(size_t)w*h*panels*4);
  for(int side=0;side<panels;side++)
  {
    const gboolean original=side==0 && (panels==2 || !strcmp(view,"before"));
    for(int y=0;y<h;y++) for(int x=0;x<w;x++)
    {
      const size_t i=(size_t)y*w+x,k=4*((size_t)y*w*panels+side*w+x);
      for(int c=0;c<3;c++)
      {
        const float src=before[3*i+c],dst=after[3*i+c];
        const float v=original?src:raw?src+(dst-src)*j->raw_strength:
                      detail?dst+detail[i]*(1-j->strength/100.f):dst;
        pixels[k+c]=(uint8_t)(_linear_to_srgb(v)*255.f+.5f);
      }
      pixels[k+3]=255;
    }
  }
  dt_free_align(detail);
  if(dt_imageio_jpeg_write(path,pixels,w*panels,h,96,NULL,0))
  { *err=g_strdup("could not write neural preview"); return FALSE; }
  _key_int(b,"width",w*panels);
  _key_int(b,"height",h);
  _key_str(b,"preview",view);
  return TRUE;
}

G_MODULE_EXPORT gboolean dt_agent_restore(dt_imgid_t id,JsonObject *p,JsonBuilder *b,
                                           const dt_colorspaces_color_profile_t *profile,gchar **err);
G_MODULE_EXPORT gboolean dt_agent_restore(dt_imgid_t id,JsonObject *p,JsonBuilder *b,
                                           const dt_colorspaces_color_profile_t *profile,gchar **err)
{
  const char *path=json_object_get_string_member_with_default(p,"path",NULL);
  const char *task=json_object_get_string_member_with_default(p,"task",NULL);
  const gboolean raw=!g_strcmp0(task,"rawdenoise"),up=!g_strcmp0(task,"upscale");
  const int scale=json_object_get_int_member_with_default(p,"scale",up?2:1);
  const int bits=json_object_get_int_member_with_default(p,"bpp",16);
  const float strength=json_object_get_double_member_with_default(p,"strength",100);
  const int compression=_choice(json_object_get_string_member_with_default(p,"compression","predictor"),
                                 (const char *const[]){"off","deflate","predictor",NULL});
  if(!path || !*path || !task || (!up && !raw && strcmp(task,"denoise")) || compression<0)
  { *err=g_strdup("expected task denoise, rawdenoise or upscale and a valid output"); return FALSE; }
  dt_neural_job_t j={
    .task=raw?NEURAL_TASK_RAW_DENOISE:!up?NEURAL_TASK_DENOISE:scale==2?NEURAL_TASK_UPSCALE_2X:NEURAL_TASK_UPSCALE_4X,
    .scale=scale,.strength=strength,.raw_strength=strength/100.f,
    .bpp=bits==32?NEURAL_BPP_32:bits==8?NEURAL_BPP_8:NEURAL_BPP_16,
    .compression=compression,
    .icc_type=profile?profile->type:DT_COLORSPACE_NONE,
    .icc_filename=profile?(char *)profile->filename:NULL,
    .preserve_wide_gamut=json_object_get_boolean_member_with_default(p,"preserve_gamut",TRUE)
  };
  g_autofree char *model=dt_ai_models_get_active_for_task(task);
  if(!model || !(j.env=dt_restore_env_init()) || !_task_model_available(j.env,j.task))
  {
    if(j.env) dt_restore_env_destroy(j.env);
    *err=g_strdup_printf("no active %s model. Use models to download or activate one",task);
    return FALSE;
  }
  _key_str(b,"model",model);
  _key_int(b,"scale",scale);
  gboolean ok=FALSE;
  if(json_object_has_member(p,"preview"))
    ok=_agent_restore_preview(id,&j,path,p,b,err);
  else if(raw)
  {
    char src[PATH_MAX]={0};
    dt_image_full_path(id,src,sizeof(src),NULL);
    ok=!_process_raw_denoise_one(&j,id,path,src);
  }
  else if((j.ctx=_load_for_task(j.env,j.task)))
  {
    dt_imageio_module_format_t fmt={.mime=_ai_get_mime,.levels=_ai_check_levels,
                                    .bpp=_ai_check_bpp,.write_image=_ai_write_image};
    dt_neural_format_params_t params={.job=&j};
    ok=!dt_imageio_export_with_flags(id,path,&fmt,(dt_imageio_module_data_t *)&params,
        FALSE,FALSE,TRUE,TRUE,FALSE,1.,FALSE,NULL,FALSE,FALSE,
        DT_COLORSPACE_LIN_REC2020,NULL,DT_INTENT_PERCEPTUAL,NULL,NULL,1,1,NULL,-1);
    _key_int(b,"width",params.parent.width*scale);
    _key_int(b,"height",params.parent.height*scale);
    _key_int(b,"bpp",bits);
  }
  if(j.ctx) dt_restore_unref(j.ctx);
  dt_restore_env_destroy(j.env);
  if(!ok && !*err) *err=g_strdup("neural restore failed. Check active model, input and output");
  return ok;
}
