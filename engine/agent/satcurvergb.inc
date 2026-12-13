#include "plugin.inc"

DT_AGENT_HOOK
{
  if(!strcmp(action,"protection"))
  {
    dt_iop_satcurve_params_t *p=params;
    JsonNode *c=json_object_get_member(args,"center"), *w=json_object_get_member(args,"width");
    if((c && !_in_range(c,0,50)) || (w && !_in_range(w,0,30)))
    {
      *err=g_strdup("protection percentages require center 0..50 and width 0..30");
      return FALSE;
    }
    float center,width;
    protect_from_to_to_center_width(p->gf_protect_from,p->gf_protect_to,&center,&width);
    if(c || w)
    {
      if(c) center=json_node_get_double(c)/100;
      if(w) width=json_node_get_double(w)/100;
      protect_center_width_to_from_to(center,width,&p->gf_protect_from,&p->gf_protect_to);
      protect_from_to_to_center_width(p->gf_protect_from,p->gf_protect_to,&center,&width);
    }
    _key_bool(b,"use_guided_filter",p->use_guided_filter);
    _key_bool(b,"active",p->formula==DT_IOP_SATCURVE_DTUCS && p->use_guided_filter && p->gf_radius>=0.5f);
    _key_float(b,"center",center*100);
    _key_float(b,"width",width*100);
    return TRUE;
  }
  const gboolean meter = !strcmp(action, "meter");
  if(!meter && strcmp(action, "histogram")) return FALSE;
  const dt_iop_order_iccprofile_info_t *profile = dt_ioppr_get_iop_work_profile_info(self, self->dev->iop);
  if(!profile)
  {
    *err = g_strdup("saturation requires a working profile");
    return FALSE;
  }
  dt_colormatrix_t matrix = {{0}}, transpose;
  dt_colormatrix_mul(matrix, XYZ_D50_to_D65_CAT16, profile->matrix_in);
  dt_colormatrix_transpose(transpose, matrix);
  dt_iop_satcurve_data_t d = { .formula = ((dt_iop_satcurve_params_t *)params)->formula,
                               .gamut_lut = dt_alloc_align_float(LUT_ELEM) };
  if(!d.gamut_lut) return FALSE;
  build_gamut_lut(&d, profile);
  if(meter)
  {
    const float white = Y_to_dt_UCS_L_star(1.f);
    const float *samples[] = { self->picked_color_min, self->picked_color, self->picked_color_max };
    float positions[3];
    for(int i = 0; i < 3; i++)
    {
      dt_aligned_pixel_t rgb = { samples[i][0], samples[i][1], samples[i][2], 0 };
      positions[i] = pixel_s_in_norm(d.formula, rgb, transpose, d.gamut_lut, white, NULL);
    }
    _key_vector(b, "saturation", positions, 3);
  }
  else
  {
    dt_agent_probe_t t = { .module = self, .stage = 0 };
    if(!dt_agent_preview(&t, NULL, err))
    {
      dt_free_align(d.gamut_lut);
      return FALSE;
    }
    int bins[DT_IOP_SATCURVE_HIST_RES] = {0};
    _sat_bins(&d, transpose, t.pixels, (size_t)t.roi.width*t.roi.height, bins);
    dt_free_align(t.pixels);
    _key_int(b, "width", t.roi.width);
    _key_int(b, "height", t.roi.height);
    json_builder_set_member_name(b, "bins");
    json_builder_begin_array(b);
    for(int i = 0; i < DT_IOP_SATCURVE_HIST_RES; i++) json_builder_add_int_value(b, bins[i]);
    json_builder_end_array(b);
  }
  dt_free_align(d.gamut_lut);
  return TRUE;
}
