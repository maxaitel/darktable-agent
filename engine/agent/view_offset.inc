// Full headless previews operate directly on a scaled grid. Match the
// integer copies performed by crop and dt_iop_setup_binfo. A query of
// saved points overrides this scale while it walks the distortion chain.
static inline float _agent_view_scale(const dt_dev_pixelpipe_iop_t *piece)
{
  return dt_pipe_is_full(piece->pipe) && !piece->module->dev->gui_attached
           ? piece->processed_roi_out.scale : 0.f;
}

static inline float _agent_border_offset(const dt_dev_pixelpipe_iop_t *piece,
                                          float extent, float pos)
{
  const float scale = _agent_view_scale(piece);
  return scale > 0 ? roundf(ceilf(extent * scale) * pos) / scale : (int)(extent * pos);
}
