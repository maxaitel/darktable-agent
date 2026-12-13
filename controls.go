package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// These are mode switches from the editing panels. Dormant settings can
// still be saved in a recipe. Tell the caller what turns them on.
func moduleControls(op string, data object) (object, object) {
	values, ids, dormant := object{}, object{}, object{}
	fields, _ := data["fields"].([]any)
	for _, entry := range fields {
		f := entry.(object)
		key := f["name"].(string)
		values[key] = f["value"]
		if choices, ok := f["values"].([]any); ok {
			for _, option := range choices {
				v := option.(object)
				if v["name"] == f["value"] {
					if x, ok := v["id"].(float64); ok {
						ids[key] = int(x)
					}
					break
				}
			}
		}
	}
	when := func(on bool, keys, hint string) {
		if !on {
			for _, k := range strings.Fields(keys) {
				dormant[k] = hint
			}
		}
	}
	mode := ids["mode"]
	switch op {
	case "exposure":
		when(mode == 1, "deflicker_percentile deflicker_target_level", "mode=EXPOSURE_MODE_DEFLICKER")
		when(mode == 0, "exposure", "mode=EXPOSURE_MODE_MANUAL")
	case "highlights":
		recovery := mode == 4 && ids["recovery"] != 0
		when(mode == 3, "iterations scales solid_color", "mode=DT_IOP_HIGHLIGHTS_LAPLACIAN")
		when(mode == 4, "combine candidating recovery", "mode=DT_IOP_HIGHLIGHTS_SEGMENTS")
		when(recovery, "strength", "segmentation with recovery enabled")
		when(mode == 3 || recovery, "noise_level", "Laplacian or segmentation with recovery enabled")
	case "demosaic":
		m, _ := ids["demosaicing_method"].(int)
		when(m&2048 != 0, "dual_thrs", "a dual demosaicing method")
		when(m == 0, "median_thrs", "PPG")
		when(m == 6, "lmmse_refine", "LMMSE")
		when(values["cs_enabled"] == true, "cs_radius cs_thrs cs_boost cs_iter cs_center", "cs_enabled=true")
	case "lens":
		when(ids["method"] == 1, "camera lens scale crop focal aperture distance inverse target_geom tca_override", "method=DT_IOP_LENS_METHOD_LENSFUN")
		when(ids["method"] == 1 && values["tca_override"] == true, "tca_r tca_b", "Lensfun with tca_override=true")
		when(ids["method"] == 0, "scale_md scale_md_v1 cor_dist_ft cor_vig_ft cor_ca_r_ft cor_ca_b_ft md_version", "embedded metadata correction")
	case "ashift":
		when(mode == 1, "f_length crop_factor orthocorr aspect", "mode=ASHIFT_MODE_SPECIFIC")
	case "watermark", "overlay":
		when(values["scale_base"] == "DT_SCALE_MAINMENU_ADVANCED", "scale_img scale_svg", "scale_base=DT_SCALE_MAINMENU_ADVANCED")
	case "retouch":
		when(ids["algorithm"] == 3, "blur_type blur_radius", "new blur spots. Use retouch_set for an existing spot")
		when(ids["algorithm"] == 4, "fill_color fill_brightness fill_mode", "new fill spots. Use retouch_set for an existing spot")
	case "blurs":
		when(ids["type"] == 0, "blades linearity rotation concavity", "type=DT_BLUR_LENS")
		when(ids["type"] == 1, "angle offset curvature", "type=DT_BLUR_MOTION")
	case "channelmixerrgb":
		k := ids["illuminant"]
		when(k == 7, "x y", "illuminant=DT_ILLUMINANT_CUSTOM")
		when(k == 4, "illum_fluo", "illuminant=DT_ILLUMINANT_F")
		when(k == 5, "illum_led", "illuminant=DT_ILLUMINANT_LED")
		when(k == 2 || k == 6, "temperature", "daylight or black body illuminant")
	case "colorequal":
		when(values["use_filter"] == true, "threshold contrast chroma_size param_size", "use_filter=true")
	case "satcurvergb":
		ucs := values["formula"] == "DT_IOP_SATCURVE_DTUCS"
		when(ucs, "use_guided_filter", "formula=DT_IOP_SATCURVE_DTUCS")
		when(ucs && values["use_guided_filter"] == true, "gf_radius gf_feathering gf_protect_from gf_protect_to noise_protection", "formula=DT_IOP_SATCURVE_DTUCS and use_guided_filter=true")
	case "bilat":
		when(mode == 1, "midtone", "setting midtone selects local Laplacian mode")
	case "colorharmonizer":
		when(ids["rule"] == 9, "num_custom_nodes custom_hue", "rule=DT_COLORHARMONIZER_CUSTOM")
	case "basecurve":
		when(values["exposure_fusion"] != float64(0), "exposure_stops exposure_bias", "exposure_fusion=1 or 2")
	case "rgblevels":
		when(ids["autoscale"] == 0, "preserve_colors", "linked channels")
	case "agx":
		pre := values["disable_primaries_adjustments"] == false
		when(pre, "red_inset red_rotation green_inset green_rotation blue_inset blue_rotation", "disable_primaries_adjustments=false")
		when(pre && values["completely_reverse_primaries"] == false, "red_outset red_unrotation green_outset green_unrotation blue_outset blue_unrotation master_outset_ratio master_unrotation_ratio", "enable primaries adjustments and set completely_reverse_primaries=false")
		when(values["auto_gamma"] == false, "curve_gamma", "auto_gamma=false")
		when(values["target_white_from_output"] == true, "hdr_purity", "target_white_from_output=true")
	case "sigmoid":
		when(ids["color_processing"] == 0, "hue_preservation red_inset red_rotation green_inset green_rotation blue_inset blue_rotation purity base_primaries", "per-channel color processing")
	case "filmicrgb":
		when(values["auto_hardness"] == false, "output_power", "auto_hardness=false. Changing output_power turns it off")
		when(values["custom_grey"] == true, "grey_point_source", "custom_grey=true")
		when(values["enable_highlight_reconstruction"] == true, "reconstruct_threshold reconstruct_feather reconstruct_bloom_vs_details reconstruct_grey_vs_color reconstruct_structure_vs_texture noise_level noise_distribution high_quality_reconstruction", "enable_highlight_reconstruction=true")
	case "levels":
		when(mode == 0, "levels", "mode=LEVELS_MODE_MANUAL")
		when(mode == 1, "black gray white", "mode=LEVELS_MODE_AUTOMATIC")
	case "dither":
		when(ids["dither_type"] == 0, "random.damping", "dither_type=DITHER_RANDOM")
	}
	return values, dormant
}

// Local contrast uses the same storage for two pairs of sliders.
// Mode changes swap their meaning and their hard limits.
func contrastSlider(mode any, name string) (slider, string, int, int) {
	if mode == "s_mode_local_laplacian" || mode == float64(1) {
		label := "highlights"
		if name == "sigma_s" {
			label = "shadows"
		}
		return slider{"fraction", "%", 100, 0}, label, 0, 2
	}
	if name == "sigma_s" {
		return slider{"px", "px", 1, 0}, "coarseness", 3, 100
	}
	return slider{"L*", "L*", 1, 0}, "contrast", 1, 100
}

func pivotScale(values object) slider {
	lo, _ := values["range_black_relative_ev"].(float64)
	hi, _ := values["range_white_relative_ev"].(float64)
	return slider{"fraction", "EV", hi - lo, lo}
}

// Scope a schema response for small-context clients without adding a tool.
func (e *engine) moduleGet(p object) (object, error) {
	want := map[string]bool{}
	if arg, ok := p["fields"]; ok {
		switch v := arg.(type) {
		case string:
			for _, k := range strings.Split(v, ",") {
				want[strings.TrimSpace(k)] = true
			}
		case []any:
			for _, k := range v {
				name, _ := k.(string)
				want[name] = true
			}
		}
		if len(want) == 0 || want[""] {
			return nil, fmt.Errorf("fields takes a list of field names or a comma-separated string")
		}
		delete(p, "fields")
	}
	data, err := e.call("module_get", p)
	if err != nil {
		return nil, err
	}
	addModuleHelp(p, data)
	op, _ := p["operation"].(string)
	values, dormant := moduleControls(op, data)
	fields, _ := data["fields"].([]any)
	filter := len(want) > 0
	selected := fields[:0]
	for _, entry := range fields {
		f := entry.(object)
		k := f["name"].(string)
		if filter && !want[k] {
			continue
		}
		delete(want, k)
		if hint := dormant[k]; hint != nil {
			f["active_when"] = hint
		}
		if op == "temperature" && k == "preset" {
			f["via"] = "0 as shot, 2 manual, 3 D65, or a camera ID from asset_list. Use module_action preset for tuning and picker_apply for a spot"
		}
		if op == "retouch" && (k == "merge_from_scale" || k == "curr_scale") {
			scales, _ := values["num_scales"].(float64)
			if k == "curr_scale" {
				scales++
			}
			f["max"] = scales
		}
		if op == "bilat" && (k == "sigma_r" || k == "sigma_s") {
			scale, label, lo, hi := contrastSlider(values["mode"], k)
			f["unit"], f["display"] = scale.native, scale.display(f["value"])
			f["description"], f["min"], f["max"] = label, lo, hi
		}
		if op == "agx" && k == "curve_pivot_x" {
			scale := pivotScale(values)
			f["unit"], f["display"] = scale.native, scale.display(f["value"])
		}
		if op == "toneequal" && k == "smoothing" {
			if sigma, ok := f["value"].(float64); ok && sigma > 0 {
				f["slider"] = 2*math.Log2(sigma) - 1
				f["via"] = "module_action action=curve options={\"smoothing\":0}"
			}
		}
		selected = append(selected, entry)
	}
	if len(want) > 0 {
		var names []string
		for k := range want {
			names = append(names, k)
		}
		sort.Strings(names)
		return nil, fmt.Errorf("unknown %s fields %s", op, strings.Join(names, ", "))
	}
	if filter {
		data["fields"] = selected
		delete(data, "actions")
		delete(data, "diagnostic")
	}
	return data, nil
}
