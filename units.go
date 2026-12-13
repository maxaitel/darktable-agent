package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Numeric arguments always use native parameters. A unit suffix explicitly
// selects the slider's display conversion. These are the factors and offsets
// from the pinned iop GUIs, including Bauhaus's automatic % factor.
type slider struct {
	native, suffix string
	factor, offset float64
}

var sliders = func() map[string]slider {
	m := make(map[string]slider)
	bind := func(s slider, groups ...string) {
		for _, group := range groups {
			k := strings.Fields(group)
			for _, name := range k[1:] {
				m[k[0]+"."+name] = s
			}
		}
	}
	direct := func(unit string, groups ...string) {
		bind(slider{unit, unit, 1, 0}, groups...)
	}
	direct("EV", "exposure exposure deflicker_target_level", "basicadj exposure",
		"toneequal noise ultra_deep_blacks deep_blacks blacks shadows midtones highlights whites speculars contrast_boost exposure_boost quantization",
		"graduatednd density", "profile_gamma shadows_range dynamic_range", "colorequal white_level",
		"colorbalancergb white_fulcrum", "agx range_white_relative_ev range_black_relative_ev",
		"filmic black_point_source white_point_source latitude_stops",
		"filmicrgb black_point_source white_point_source reconstruct_threshold reconstruct_feather",
		"spektrafilm exposure_ev print_exposure_ev boost_ev protect_ev push_pull_stops", "relight ev", "soften brightness")
	direct("px", "rawprepare left top right bottom", "demosaic cs_radius cs_boost",
		"retouch blur_radius", "diffuse radius radius_center", "blurs radius",
		"colorequal chroma_size param_size", "satcurvergb gf_radius")
	direct("mm", "lens focal", "ashift f_length", "spektrafilm film_format_mm")
	direct("um", "spektrafilm couplers_diffusion_um couplers_tail_um")
	direct("min", "spektrafilm development_min print_development_min")
	direct("CC", "spektrafilm filter_m filter_y preflash_m_shift preflash_y_shift")
	direct("m", "lens distance")
	direct("K", "channelmixerrgb temperature")
	direct("dB", "negadoctor D_max offset", "dither random.damping")
	direct("%", "ashift orthocorr", "enlargecanvas percent_left percent_right percent_top percent_bottom",
		"overlay opacity scale", "watermark opacity scale", "exposure deflicker_percentile", "tonemap Fsize",
		"toneequal blending", "graduatednd hardness offset", "profile_gamma grey_point security_factor",
		"nlmeans strength", "highpass sharpness contrast", "colormapping dominance equalization",
		"basicadj middle_grey", "colorbalance grey", "sigmoid hue_preservation display_white_target display_black_target",
		"filmic grey_point_source security_factor balance global_saturation saturation black_point_target grey_point_target white_point_target",
		"filmicrgb grey_point_source security_factor reconstruct_structure_vs_texture reconstruct_bloom_vs_details reconstruct_grey_vs_color latitude balance saturation black_point_target grey_point_target white_point_target",
		"spektrafilm glare_percent", "levels black gray white", "shadhi compress shadows_ccorrect highlights_ccorrect",
		"velvia strength", "vibrance amount", "colorzones strength", "bloom size threshold strength",
		"colorize lightness source_lightness_mix", "lowlight blueness", "grain strength midtones_bias",
		"soften size saturation amount", "splittoning compress", "vignette scale falloff_scale")
	pct := slider{"fraction", "%", 100, 0}
	bind(pct, "highlights candidating strength solid_color", "demosaic cs_center", "lens v_strength v_radius v_steepness",
		"clipping cx cy", "crop cx cy", "retouch fill_brightness", "graduatednd saturation",
		"contrastntexture gain_coarse gain_medium gain_fine halo_control",
		"diffuse first second third fourth anisotropy_first anisotropy_second anisotropy_third anisotropy_fourth sharpness threshold",
		"negadoctor Dmin black soft_clip", "primaries achromatic_tint_purity", "nlmeans luma chroma",
		"colorharmonizer node_saturation", "colorbalance saturation saturation_out", "colorequal threshold",
		"colorbalancergb vibrance contrast chroma_global chroma_shadows chroma_midtones chroma_highlights saturation_global saturation_shadows saturation_midtones saturation_highlights brilliance_global brilliance_shadows brilliance_midtones brilliance_highlights global_Y global_C shadows_Y shadows_C highlights_Y highlights_C midtones_Y midtones_C shadows_weight mask_grey_fulcrum highlights_weight grey_fulcrum",
		"satcurvergb noise_protection", "sigmoid red_inset green_inset blue_inset purity",
		"agx look_saturation look_original_hue_mix_ratio dynamic_range_scaling curve_pivot_y_linear_output curve_linear_ratio_above_pivot curve_linear_ratio_below_pivot curve_target_display_black_ratio curve_target_display_white_ratio hdr_purity red_inset green_inset blue_inset red_outset green_outset blue_outset master_outset_ratio master_unrotation_ratio",
		"colorize saturation", "splittoning shadow_saturation highlight_saturation", "borders size frame_size frame_offset")
	relative := slider{"ratio", "%", 100, -100}
	bind(relative, "primaries red_purity green_purity blue_purity")
	bind(slider{"fraction", "%", -100, 100}, "crop cw ch", "clipping cw ch", "splittoning balance", "colorbalance contrast")
	bind(slider{"fraction", "%", 100, 100}, "bilat detail")
	direct("deg", "rotatepixels angle", "colorequal hue_shift", "colorbalancergb hue_angle global_H shadows_H highlights_H midtones_H")
	bind(slider{"deg", "deg", -1, 0}, "ashift rotation", "overlay rotate", "watermark rotate", "clipping angle", "graduatednd rotation")
	bind(slider{"turn", "deg", 360, 0}, "graduatednd hue", "colorharmonizer anchor_hue custom_hue",
		"colorize hue", "splittoning shadow_hue highlight_hue", "colorreconstruct hue")
	bind(slider{"rad", "deg", 180 / math.Pi, 0}, "blurs rotation", "primaries red_hue green_hue blue_hue achromatic_tint_hue",
		"sigmoid red_rotation green_rotation blue_rotation", "agx red_rotation green_rotation blue_rotation red_unrotation green_unrotation blue_unrotation")
	bind(slider{"rad", "deg", -180 / math.Pi, 0}, "blurs angle")
	bind(slider{"scale", "ISO", 213.2, 0}, "grain scale")
	for _, name := range strings.Fields("red orange yellow green cyan blue lavender magenta") {
		bind(relative, "colorequal sat_"+name+" bright_"+name)
		direct("deg", "colorequal hue_"+name)
	}
	return m
}()

func (s slider) display(v any) any {
	switch n := v.(type) {
	case float64:
		// Shortest readable decimal that writes back to the same native
		// float. A blanket precision limit can lose subtle hue adjustments.
		x := n*s.factor + s.offset
		for digits := 0; digits <= 7; digits++ {
			text := strconv.FormatFloat(x, 'f', digits, 64)
			rounded, _ := strconv.ParseFloat(text, 64)
			if float32((rounded-s.offset)/s.factor) == float32(n) {
				if text == "-0" {
					text = "0"
				}
				return text + s.suffix
			}
		}
		return strconv.FormatFloat(x, 'g', -1, 64) + s.suffix
	case []any:
		values := make([]any, len(n))
		for i, el := range n {
			values[i] = s.display(el)
		}
		return values
	}
	return v
}

func (s slider) parse(value any) (any, error) {
	switch v := value.(type) {
	case string:
		text := strings.TrimSpace(strings.ReplaceAll(strings.ToLower(v), "°", "deg"))
		unit := strings.ToLower(s.suffix)
		if strings.HasSuffix(text, unit) {
			x, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(text, unit)), 64)
			if err == nil && !math.IsNaN(x) && !math.IsInf(x, 0) {
				return (x - s.offset) / s.factor, nil
			}
		}
		return nil, fmt.Errorf("use a native number or a display value with suffix %s", s.suffix)
	case []any:
		for i, el := range v {
			x, err := s.parse(el)
			if err != nil {
				return nil, err
			}
			v[i] = x
		}
	}
	return value, nil
}
