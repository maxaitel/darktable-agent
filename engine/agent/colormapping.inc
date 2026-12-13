#include "plugin.inc"
#include "probe.inc"

static void _agent_palette(JsonBuilder *b,const char *name,const int n,const float2 *mean,const float2 *dev,const float *weight)
{
  json_builder_set_member_name(b,name);
  json_builder_begin_array(b);
  for(int i=0;i<n;i++)
  {
    json_builder_begin_object(b);
    _key_vector(b,"ab",mean[i],2);
    _key_vector(b,"stddev",dev[i],2);
    _key_float(b,"weight",weight[i]);
    json_builder_end_object(b);
  }
  json_builder_end_array(b);
}

DT_AGENT_HOOK
{
  dt_iop_colormapping_params_t *p=params;
  const gboolean source=!strcmp(action,"acquire_source"),target=!strcmp(action,"target");
  if(!source && !target && strcmp(action,"stats")) return FALSE;
  if(p->n<1 || p->n>MAXN) { *err=g_strdup("set n to a cluster count from 1 to 5"); return FALSE; }
  if(source || target)
  {
    dt_agent_probe_t t={.module=self,.stage=0};
    if(!dt_agent_preview(&t,NULL,err)) return FALSE;
    const int w=t.roi.width,h=t.roi.height;
    if(t.dsc.channels!=4 || t.dsc.cst!=IOP_CS_LAB)
    {
      dt_free_align(t.pixels);
      *err=g_strdup("color mapping requires Lab input"); return FALSE;
    }
    int hist[HISTN];
    capture_histogram(t.pixels,w,h,hist);
    if(source) invert_histogram(hist,p->source_ihist);
    else memcpy(p->target_hist,hist,sizeof(hist));
    float2 *mean=source?p->source_mean:p->target_mean,*dev=source?p->source_var:p->target_var;
    float *weight=source?p->source_weight:p->target_weight;
    kmeans(t.pixels,w,h,p->n,mean,dev,weight);
    dt_free_align(t.pixels);
    for(int i=0;i<p->n;i++)
      if(!isfinite(mean[i][0]+mean[i][1]+dev[i][0]+dev[i][1]+weight[i]))
      {
        *err=g_strdup("non-finite color cluster. Try a smaller cluster count"); return FALSE;
      }
    p->flag=(p->flag & HAS_SOURCE_TARGET) | (source ? HAS_SOURCE:HAS_TARGET);
    _key_int(b,source?"source_pixels":"target_pixels",w*h);
    if(source) return TRUE;
  }
  const gboolean histogram=json_object_get_boolean_member_with_default(args,"histogram",FALSE);
  const gboolean both=(p->flag & HAS_SOURCE_TARGET)==HAS_SOURCE_TARGET;
  _key_bool(b,"ready",both);
  if(p->flag & HAS_SOURCE)
  {
    _agent_palette(b,"source",p->n,p->source_mean,p->source_var,p->source_weight);
    if(histogram) _key_vector(b,"inverse_source",p->source_ihist,HISTN);
  }
  if(p->flag & HAS_TARGET)
  {
    _agent_palette(b,"target",p->n,p->target_mean,p->target_var,p->target_weight);
    if(histogram)
    {
      json_builder_set_member_name(b,"target_cdf");
      json_builder_begin_array(b);
      for(int i=0;i<HISTN;i++) json_builder_add_int_value(b,p->target_hist[i]);
      json_builder_end_array(b);
    }
  }
  if(both)
  {
    int map[MAXN];
    get_cluster_mapping(p->n,p->target_mean,p->target_weight,p->source_mean,p->source_weight,p->dominance/100.f,map);
    json_builder_set_member_name(b,"target_to_source");
    json_builder_begin_array(b);
    for(int i=0;i<p->n;i++) json_builder_add_int_value(b,map[i]);
    json_builder_end_array(b);
  }
  return TRUE;
}
