dt_iop_colorspace_type_t dt_agent_channel_space(const dt_masks_point_parametric_t *p);
gboolean dt_agent_channel_range(dt_iop_module_t *module,dt_dev_pixelpipe_t *pipe,
                                const dt_masks_point_parametric_t *p,int in_out,
                                const float *picked_min,const float *picked_max,float *picker_values);
