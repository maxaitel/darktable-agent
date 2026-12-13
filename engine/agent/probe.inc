#pragma once

// A request can observe one processing stage on one pipe. Its lifetime is
// bounded by the synchronous run. Other windows, exports and workers never
// see it. Diagnostic modes can supply a native single-channel view too.
typedef struct dt_agent_probe_t
{
  dt_iop_module_t *module;
  const char *view;
  int stage; // 0 before, 1 after processing, 2 after blending, -1 diagnostic
  int mode;
  float args[8];
  gint64 count, secondary;
  gboolean seen;
  dt_iop_roi_t roi;
  dt_iop_buffer_dsc_t dsc;
  float *pixels;
} dt_agent_probe_t;

static inline dt_agent_probe_t *dt_agent_probe(const dt_dev_pixelpipe_iop_t *piece)
{
  dt_agent_probe_t *p=piece->pipe->agent;
  return p && p->module==piece->module ? p : NULL;
}

static inline dt_agent_probe_t *dt_agent_view(const dt_dev_pixelpipe_iop_t *piece)
{
  dt_agent_probe_t *p=dt_agent_probe(piece);
  return p && p->view ? p : NULL;
}

// Module actions use a new preview pipe like the darkroom picker. Pass a
// normalized visible selection to receive its bounds in the captured ROI.
#ifdef __cplusplus
extern "C"
#endif
G_MODULE_EXPORT gboolean dt_agent_preview(dt_agent_probe_t *probe, float *box, gchar **err);

static inline int dt_agent_mode(const dt_dev_pixelpipe_iop_t *piece)
{
  dt_agent_probe_t *p=dt_agent_view(piece);
  if(!p) return 0;
  p->seen=TRUE;
  return p->mode;
}

// Transform fractions of the module input to/from visible normalized
// positions through the current full-resolution pipeline.
#ifdef __cplusplus
extern "C"
#endif
G_MODULE_EXPORT gboolean dt_agent_map(dt_iop_module_t *m, gboolean inverse,
                                       float *points, size_t n);
