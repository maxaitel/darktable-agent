#include "probe.inc"

// Chart fitting must run inside the preview pipe. Its upstream exposure
// records and RGB matrices belong to this render, and die with the pipe.
typedef struct
{
  dt_agent_probe_t probe;
  dt_iop_channelmixer_rgb_gui_data_t data;
  float points[8];
  gboolean validate;
  extraction_result_t exposure;
  float avg[3],max[3],delta[3][48];
  dt_aligned_pixel_t lab[48];
  int pixels[48];
  const char *issue;
} _agent_chart_t;

static inline _agent_chart_t *_agent_chart(const dt_dev_pixelpipe_iop_t *piece)
{
  dt_agent_probe_t *probe=dt_agent_probe(piece);
  return probe && probe->stage==-2 ? (_agent_chart_t *)probe : NULL;
}

static gboolean _agent_chart_setup(_agent_chart_t *t,dt_dev_pixelpipe_iop_t *piece,const dt_iop_roi_t *roi)
{
  dt_dev_pixelpipe_t *pipe=piece->pipe;
  dt_iop_channelmixer_rgb_gui_data_t *g=&t->data;
  t->probe.seen=TRUE;
  float xy[8];
  for(int i=0;i<8;i++) xy[i]=t->points[i]*(i%2 ? pipe->processed_height:pipe->processed_width);
  if(!dt_dev_distort_backtransform_plus(piece->module->dev,pipe,piece->module->iop_order,
                                        DT_DEV_TRANSFORM_DIR_FORW_INCL,xy,4))
  {
    t->issue="could not map the chart to color calibration input"; return FALSE;
  }
  for(int i=0;i<4;i++)
  {
    g->ideal_box[i]=(point_t){i==1 || i==2,i>1};
    g->box[i]=(point_t){xy[2*i]*roi->scale-roi->x,xy[2*i+1]*roi->scale-roi->y};
  }
  float first=0;
  for(int i=0;i<4;i++)
  {
    const point_t a=g->box[i],b=g->box[(i+1)%4],c=g->box[(i+2)%4];
    const float cross=(b.x-a.x)*(c.y-b.y)-(b.y-a.y)*(c.x-b.x);
    if(!i) first=cross;
    if(!dt_isfinite(cross) || fabsf(cross)<64 || first*cross<0)
    {
      t->issue="chart corners must describe a convex quadrilateral large enough to measure"; return FALSE;
    }
  }
  if(!get_homography(g->ideal_box,g->box,g->homography) || !get_homography(g->box,g->ideal_box,g->inverse_homography))
  {
    t->issue="degenerate checker geometry"; return FALSE;
  }
  return TRUE;
}

static void _agent_deltas(const dt_dev_pixelpipe_iop_t *piece,int stage,float avg,float max)
{
  _agent_chart_t *t=_agent_chart(piece);
  if(!t) return;
  t->avg[stage]=avg;
  t->max[stage]=max;
  memcpy(t->delta[stage],t->data.delta_E_in,t->data.checker->patches*sizeof(float));
  if(!dt_isfinite(avg) || !dt_isfinite(max)) t->issue="unmeasurable patches or singular profile";
}
