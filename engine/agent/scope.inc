// Keep the measured data unquantized. PFM is sufficient for external
// waveforms, false color, histograms and comparisons, including negatives.
typedef struct
{
  const float *pixels;
  int w,h,stride,n;
  gboolean sensor16;
} _scope_t;

static gboolean _write_scope(const char *path,const _scope_t *s,gchar **err)
{
  FILE *f=g_fopen(path,"wb");
  if(!f) { *err=g_strdup(g_strerror(errno)); return FALSE; }
  g_autofree float *row=g_new(float,(size_t)s->w*s->n);
  gboolean ok=fprintf(f,"P%c\n%d %d\n%s1.0\n",s->n==1 ? 'f':'F',s->w,s->h,
                      G_BYTE_ORDER==G_LITTLE_ENDIAN ? "-" : "")>0;
  for(int y=s->h-1;ok && y>=0;y--)
  {
    const float *in=s->pixels+(size_t)y*s->w*s->stride;
    for(int x=0;x<s->w;x++)
      for(int c=0;c<s->n;c++) row[x*s->n+c]=in[x*s->stride+c];
    ok=fwrite(row,s->n*sizeof(float),s->w,f)==(size_t)s->w;
  }
  if(fclose(f)) ok=FALSE;
  if(!ok) *err=g_strdup("could not write PFM file");
  return ok;
}

static void _scope_stats(const _scope_t *s,int x1,int y1,int x2,int y2,int bins,const float range[2],JsonBuilder *b)
{
  double sum[3]={0},sum2[3]={0};
  float lo[3]={FLT_MAX,FLT_MAX,FLT_MAX},hi[3]={-FLT_MAX,-FLT_MAX,-FLT_MAX};
  gint64 count[3]={0},lower[3]={0},upper[3]={0};
  g_autofree guint64 *hist=bins ? g_new0(guint64,bins*s->n) : NULL;
  const double factor=bins/((double)range[1]-range[0]);
  for(int y=y1;y<y2;y++)
  {
    const float *row=s->pixels+(size_t)y*s->w*s->stride;
    for(int x=x1;x<x2;x++)
      for(int c=0;c<s->n;c++)
      {
        const float v=row[x*s->stride+c];
        if(!isfinite(v)) continue;
        lo[c]=MIN(v,lo[c]); hi[c]=MAX(v,hi[c]);
        sum[c]+=v; sum2[c]+=(double)v*v;
        count[c]++;
        lower[c]+=v<range[0]; upper[c]+=v>range[1];
        if(hist)
        {
          int k=(int)CLAMP(((double)v-range[0])*factor,0,bins-1);
          hist[c*bins+k]++;
        }
      }
  }
  float mean[3],sigma[3];
  for(int c=0;c<s->n;c++)
  {
    double avg=count[c] ? sum[c]/count[c] : NAN;
    mean[c]=avg;
    sigma[c]=count[c] ? sqrt(MAX(0.0,sum2[c]/count[c]-avg*avg)) : NAN;
    if(!count[c]) lo[c]=hi[c]=NAN;
  }
  _key_int(b,"samples",(gint64)(x2-x1)*(y2-y1));
  _key_vector(b,"mean",mean,s->n);
  _key_vector(b,"min",lo,s->n);
  _key_vector(b,"max",hi,s->n);
  _key_vector(b,"stddev",sigma,s->n);
  const char *const keys[]={"below","above","finite"};
  const gint64 *const values[]={lower,upper,count};
  for(int i=0;i<3;i++)
  {
    json_builder_set_member_name(b,keys[i]);
    json_builder_begin_array(b);
    for(int c=0;c<s->n;c++) json_builder_add_int_value(b,values[i][c]);
    json_builder_end_array(b);
  }
  if(hist)
  {
    json_builder_set_member_name(b,"histogram");
    json_builder_begin_array(b);
    for(int c=0;c<s->n;c++)
    {
      json_builder_begin_array(b);
      for(int k=0;k<bins;k++) json_builder_add_int_value(b,hist[c*bins+k]);
      json_builder_end_array(b);
    }
    json_builder_end_array(b);
  }
}

static gboolean _scope_read(const _scope_t *s,JsonObject *p,JsonBuilder *b,gchar **err)
{
  const int bins=json_object_get_int_member_with_default(p,"bins",0);
  float range[]={0,1};
  if(s->sensor16) range[1]=65535;
  if(bins<0 || bins>4096 || (json_object_has_member(p,"range") &&
     (!_read_vector(_arr(p,"range"),range,2,-FLT_MAX,FLT_MAX) || range[0]>=range[1])))
  {
    *err=_ERR(API_E_PARAMS,"bins","bins=0..4096, range=[lo,hi] with lo < hi");
    return FALSE;
  }
  _key_int(b,"width",s->w);
  _key_int(b,"height",s->h);
  _key_int(b,"channels",s->n);
  _key_vector(b,"range",range,2);
  _scope_stats(s,0,0,s->w,s->h,bins,range,b);
  for(int boxes=0;boxes<2;boxes++)
  {
    const char *key=boxes ? "boxes":"points";
    if(!json_object_has_member(p,key)) continue;
    JsonArray *items=_arr(p,key);
    const int n=items ? (int)json_array_get_length(items) : -1;
    if(n<0 || n>(boxes ? 128 : 4096))
    {
      *err=_ERR(API_E_PARAMS,key,"use up to 128 boxes and 4096 points");
      return FALSE;
    }
    json_builder_set_member_name(b,key);
    json_builder_begin_array(b);
    for(int i=0;i<n;i++)
    {
      float q[4];
      JsonNode *node=json_array_get_element(items,i);
      if(!JSON_NODE_HOLDS_ARRAY(node) || !_read_vector(json_node_get_array(node),q,boxes ? 4:2,0,1)
         || (boxes && (q[2]<=q[0] || q[3]<=q[1])))
      {
        *err=_ERR(API_E_PARAMS,key,"use normalized [x,y] or [left,top,right,bottom] within the returned frame");
        return FALSE;
      }
      int x=MIN(s->w-1,(int)(q[0]*s->w)),y=MIN(s->h-1,(int)(q[1]*s->h));
      if(boxes)
      {
        json_builder_begin_object(b);
        const int x2=CLAMP((int)ceilf(q[2]*s->w),x+1,s->w);
        const int y2=CLAMP((int)ceilf(q[3]*s->h),y+1,s->h);
        _scope_stats(s,x,y,x2,y2,0,range,b);
        json_builder_end_object(b);
      }
      else
      {
        const float *px=s->pixels+((size_t)y*s->w+x)*s->stride;
        json_builder_begin_array(b);
        for(int c=0;c<s->n;c++)
          if(isfinite(px[c])) json_builder_add_double_value(b,px[c]);
          else json_builder_add_null_value(b);
        json_builder_end_array(b);
      }
    }
    json_builder_end_array(b);
  }
  const char *path=json_object_get_string_member_with_default(p,"path",NULL);
  return !path || _write_scope(path,s,err);
}

static const dt_colorspaces_color_profile_t *_scope_profile(JsonObject *p)
{
  JsonNode *profile=json_object_get_member(p,"profile");
  if(!profile) return _lookup_profile(DT_COLORSPACE_SRGB,"",DT_PROFILE_DIRECTION_OUT);
  if(json_node_get_value_type(profile)==G_TYPE_STRING)
  {
    const char *name=json_node_get_string(profile);
    const gboolean work=!strcmp(name,"working");
    if(work || !strcmp(name,"module"))
    {
      const dt_iop_module_t *m=dt_iop_get_module_by_op_priority(_cur->dev->iop,work ? "colorin" : "colorout",0);
      if(!m) return NULL;
      const int *type=m->so->get_p(m->params,work ? "type_work" : "type");
      const char *file=m->so->get_p(m->params,work ? "filename_work" : "filename");
      if(!type || !file) return NULL;
      return _lookup_profile(*type,file,work ? DT_PROFILE_DIRECTION_WORK : DT_PROFILE_DIRECTION_OUT);
    }
  }
  return _profile_arg(_cur,profile,DT_PROFILE_DIRECTION_OUT);
}

// Report a repeating tile anchored at the top left of this buffer. Do
// not carry the sensor pattern through demosaic onto RGB or Lab buffers.
#include "develop/imageop_math.h"
static void _scope_cfa(JsonBuilder *b,const dt_iop_buffer_dsc_t *d,const dt_iop_roi_t *roi)
{
  const gboolean xtrans=d->filters==9;
  const gboolean four=_cur->dev->image_storage.flags & DT_IMAGE_4BAYER;
  const int w=xtrans ? 6:2;
  const int h=xtrans ? 6:((d->filters & 0xffffu)==(d->filters>>16) && (d->filters & 0xffu)==((d->filters>>8)&0xffu) ? 2:8);
  _key_int(b,"cfa",d->filters);
  _key_str(b,"sensor",xtrans ? "x-trans" : four ? "four-color" : "bayer");
  if(!four) _key_str(b,"cfa_labels","RGBG");
  json_builder_set_member_name(b,"cfa_pattern");
  json_builder_begin_array(b);
  for(int y=0;y<h;y++)
  {
    json_builder_begin_array(b);
    for(int x=0;x<w;x++)
      json_builder_add_int_value(b,fcol(roi->y+y,roi->x+x,d->filters,d->xtrans));
    json_builder_end_array(b);
  }
  json_builder_end_array(b);
}

static gboolean _scope(JsonObject *p,JsonBuilder *b,gchar **err)
{
  int w=json_object_get_int_member_with_default(p,"width",1200);
  int h=json_object_get_int_member_with_default(p,"height",1200);
  if(w<1 || h<1 || w>32768 || h>32768)
  {
    *err=_ERR(API_E_PARAMS,"width","width and height must be 1..32768");
    return FALSE;
  }
  _pipe_sync(_cur);
  dt_dev_pixelpipe_t *pipe=&_cur->pipe;
  dt_agent_probe_t probe={0};
  dt_dev_pixelpipe_iop_t *piece=NULL;
  const dt_display_output_t output=pipe->output;
  const dt_colorspaces_color_profile_t *cp=NULL;
  if(json_object_has_member(p,"operation"))
  {
    dt_iop_module_t *m=_find_module(p,err);
    if(!m) return FALSE;
    static const char *const stages[]={"input","processed","output",NULL};
    probe.module=m;
    probe.stage=_choice(json_object_get_string_member_with_default(p,"stage","input"),stages);
    if(probe.stage<0 || dt_iop_module_is_gamma(m))
    {
      *err=_ERR(API_E_PARAMS,"stage","use input, processed or output on an editing module");
      return FALSE;
    }
    piece=_piece_in(pipe,m);
    if(!piece || !piece->enabled)
    {
      *err=_ERRF(API_E_PARAMS,"operation","%s is inactive. Enable it first to inspect its pixels",m->op);
      return FALSE;
    }
    _key_str(b,"operation",m->op);
    _key_str(b,"stage",stages[probe.stage]);
    pipe->agent=&probe;
  }
  else
  {
    cp=_scope_profile(p);
    int intent=json_object_has_member(p,"intent") ? _intent_arg(json_object_get_member(p,"intent")) : DT_INTENT_RELATIVE_COLORIMETRIC;
    JsonNode *target=json_object_get_member(p,"profile");
    if(!json_object_has_member(p,"intent") && target && json_node_get_value_type(target)==G_TYPE_STRING
       && !strcmp(json_node_get_string(target),"module"))
    {
      const dt_iop_module_t *out=dt_iop_get_module_by_op_priority(_cur->dev->iop,"colorout",0);
      if(out) intent=(int)_param(out,"intent");
    }
    if(!cp || !cp->profile || cmsGetColorSpace(cp->profile)!=cmsSigRgbData || intent<0 || intent>3)
    {
      *err=_ERR(API_E_PARAMS,"profile","choose an RGB profile and valid intent");
      return FALSE;
    }
    pipe->output.image.type=cp->type;
    pipe->output.image.profile=cp->profile;
    pipe->output.image.intent=(dt_iop_color_intent_t)intent;
    g_strlcpy(pipe->output.image.filename,cp->filename,sizeof(pipe->output.image.filename));
    _cur->pipe_changed=TRUE;
  }
  pipe->output.format=DT_FRAME_FLOAT;
  dt_dev_pixelpipe_cache_flush(pipe);
  _view_t v={0};
  gboolean ok=_process_view(p,w,h,&v,err);
  if(ok)
  {
    json_builder_set_member_name(b,"view");
    json_builder_begin_object(b);
    _add_view(b,&v);
    json_builder_end_object(b);
    _scope_t s={0};
    if(piece && probe.pixels)
    {
      const dt_iop_roi_t *roi=&probe.roi;
      const dt_iop_buffer_dsc_t *d=&probe.dsc;
      s=(_scope_t){probe.pixels,roi->width,roi->height,d->channels,MIN(d->channels,3),d->datatype==TYPE_UINT16};
      _key_int(b,"x",roi->x);
      _key_int(b,"y",roi->y);
      _key_float(b,"scale",roi->scale);
      _key_str(b,"colorspace",dt_iop_colorspace_to_name(d->cst));
      _key_str(b,"source_format",d->datatype==TYPE_UINT16 ? "uint16":"float");
      if(d->channels==1 && d->filters && d->cst==IOP_CS_RAW)
        _scope_cfa(b,d,roi);
      if(d->cst==IOP_CS_RGB)
      {
        const char *op=probe.module->op;
        const dt_iop_order_iccprofile_info_t *prof=
          probe.stage==0 && !strcmp(op,"colorin") ? dt_ioppr_get_pipe_input_profile_info(pipe) :
          probe.stage==0 && !strcmp(op,"colorout") ? dt_ioppr_get_pipe_work_profile_info(pipe) :
          dt_ioppr_get_pipe_current_profile_info(probe.module,pipe);
        if(prof)
        {
          _key_str(b,"profile",dt_colorspaces_get_name(prof->type,prof->filename));
          _key_int(b,"profile_id",prof->type);
          if(prof->type==DT_COLORSPACE_FILE) _key_str(b,"filename",prof->filename);
        }
      }
    }
    else if(!piece)
    {
      s=(_scope_t){_pipe_pixels(pipe,v.w,v.h,DT_FRAME_FLOAT),v.w,v.h,4,3,FALSE};
      const dt_color_encoding_t *actual=dt_frame_encoding(pipe->frame);
      _key_str(b,"colorspace","RGB");
      _key_str(b,"profile",cp->name);
      _key_int(b,"profile_id",actual->type);
      if(actual->type==DT_COLORSPACE_FILE) _key_str(b,"filename",actual->filename);
      if((unsigned)actual->intent<4) _key_str(b,"intent",_intent_names[actual->intent]);
      _key_float(b,"headroom",actual->headroom);
      if(actual->profile!=cp->profile)
      {
        *err=g_strdup("output profile was replaced by the native color transform");
        ok=FALSE;
      }
    }
    else
    {
      *err=g_strdup("module produced no pixels at this zoom or on this input");
      ok=FALSE;
    }
    if(ok) ok=_scope_read(&s,p,b,err);
  }
  dt_free_align(probe.pixels);
  pipe->agent=NULL;
  pipe->output=output;
  _pipe_drop_frame(pipe);
  dt_dev_pixelpipe_cache_flush(pipe);
  _cur->pipe_changed=TRUE;
  _pipe_sync(_cur);
  return ok;
}
