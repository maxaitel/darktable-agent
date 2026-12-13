#include "probe.inc"

gboolean dt_agent_preview(dt_agent_probe_t *probe, float *box, gchar **err)
{
  dt_iop_module_t *m=probe->module;
  dt_develop_t *dev=m->dev;
  dt_mipmap_buffer_t mb;
  dt_mipmap_cache_get(&mb, dev->image_storage.id, DT_MIPMAP_F, DT_MIPMAP_BLOCKING, 'r');
  if(!mb.buf || mb.width<=0 || mb.height<=0)
  {
    dt_mipmap_cache_release(&mb);
    *err=g_strdup("cannot load the image preview");
    return FALSE;
  }
  dt_dev_pixelpipe_t pipe;
  dt_dev_pixelpipe_init_preview(&pipe);
  _pipe_output(&pipe,DT_FRAME_RGB24);
  dt_dev_pixelpipe_set_input(&pipe,dev,(float *)mb.buf,mb.width,mb.height,mb.iscale);
  dt_dev_pixelpipe_create_nodes(&pipe,dev);
  pipe.agent=probe;
  dt_dev_pixelpipe_synch_all(&pipe,dev);
  dt_dev_pixelpipe_iop_t *piece=_piece_in(&pipe,m);
  gboolean ok=FALSE;
  if(piece)
  {
    // Structure detection sees the whole uncorrected source, independent
    // of any previous fit and subsequent crop, like the focused module.
    if(!strcmp(m->op,"ashift"))
    {
      dt_dev_pixelpipe_disable_after(&pipe,m->op);
      m->commit_params(m,m->default_params,&pipe,piece);
    }
    piece->enabled=TRUE;
    piece->process_cl_ready=FALSE;
    piece->process_tiling_ready=FALSE;
    dt_dev_pixelpipe_get_dimensions(&pipe,dev,pipe.iwidth,pipe.iheight,&pipe.processed_width,&pipe.processed_height);
    int w=pipe.processed_width,h=pipe.processed_height;
    dt_dev_pixelpipe_mask_tap_t tap={.module=m};
    if(probe->stage<0 && !strcmp(m->op,"toneequal")) pipe.mask_tap=&tap;
    ok=w>0 && h>0 && !dt_dev_pixelpipe_process(&pipe,dev,0,0,w,h,1.0f,DT_DEVICE_NONE);
    pipe.mask_tap=NULL;
    if(tap.mask)
    {
      probe->pixels=tap.mask;
      probe->roi=(dt_iop_roi_t){.x=tap.x,.y=tap.y,.width=tap.width,.height=tap.height,.scale=1};
      probe->seen=TRUE;
    }
    ok=ok && probe->seen;
    if(ok && box)
    {
      float pts[]={box[0]*w,box[1]*h,box[2]*w,box[1]*h,box[0]*w,box[3]*h,box[2]*w,box[3]*h};
      ok=dt_dev_distort_backtransform_plus(dev,&pipe,m->iop_order,
         probe->stage<=0 ? DT_DEV_TRANSFORM_DIR_FORW_INCL : DT_DEV_TRANSFORM_DIR_FORW_EXCL,pts,4);
      const dt_iop_roi_t *roi=&probe->roi;
      box[0]=box[1]=1;
      box[2]=box[3]=0;
      for(int k=0;k<4;k++)
      {
        const float x=CLIP((pts[2*k]*roi->scale-roi->x)/roi->width);
        const float y=CLIP((pts[2*k+1]*roi->scale-roi->y)/roi->height);
        box[0]=MIN(box[0],x); box[1]=MIN(box[1],y);
        box[2]=MAX(box[2],x); box[3]=MAX(box[3],y);
      }
    }
  }
  pipe.agent=NULL;
  dt_dev_pixelpipe_cleanup(&pipe);
  dt_mipmap_cache_release(&mb);
  if(!ok)
  {
    dt_free_align(probe->pixels);
    probe->pixels=NULL;
    *err=g_strdup_printf("no preview data at %s",m->op);
  }
  return ok;
}

gboolean dt_agent_map(dt_iop_module_t *m, gboolean inverse, float *points, size_t n)
{
  if(!_cur || !m || m->dev!=_cur->dev) return FALSE;
  dt_dev_pixelpipe_t *pipe=&_cur->pipe;
  const dt_dev_pixelpipe_iop_t *piece=_piece_in(pipe,m);
  if(!piece || !piece->buf_in.width || !piece->buf_in.height || !pipe->processed_width || !pipe->processed_height) return FALSE;
  const float w=piece->buf_in.width, h=piece->buf_in.height;
  for(size_t i=0;i<n;i++)
  {
    points[i*2]*=inverse ? pipe->processed_width : w;
    points[i*2+1]*=inverse ? pipe->processed_height : h;
  }
  if(!_full_transform(_cur,inverse,m->iop_order,DT_DEV_TRANSFORM_DIR_FORW_INCL,points,n)) return FALSE;
  for(size_t i=0;i<n;i++)
  {
    points[i*2]/=inverse ? w : pipe->processed_width;
    points[i*2+1]/=inverse ? h : pipe->processed_height;
  }
  return TRUE;
}
