package main

import (
	"fmt"
	"math"
)

type operationAction struct {
	Options     string `json:"options,omitempty"`
	Description string `json:"description"`
}

var moduleActions = map[string]map[string]operationAction{
	"graduatednd":  {"line": {"start end space", "Read the gradient or set it through two distinct [x,y] endpoints. Direction matters. Returns two equivalent handles. space=image (visible fractions) or pixels."}},
	"vignette":     {"center": {"point space", "Read or place the center at point=[x,y]. space=image (visible fractions) or pixels."}},
	"colorbalance": {"wheel": {"band hue saturation factor", "Read or update band=lift, gamma or gain using the panel's hue in degrees, saturation 0..100 and factor -100..100 percent. Set hue and saturation together on a neutral wheel."}},
	"satcurvergb": {
		"protection": {"center width", "Read or set the near-neutral protection sliders in percent. Center 0..50 and transition width 0..30. The panel clips the interval to 0..50. Enable use_guided_filter to see the effect."},
		"histogram":  {"", "Count input saturation in the native curve's 256 bins. picker_apply control=saturation reports the curve x positions from min, mean and max RGB."}},
	"spektrafilm": {
		"select":   {"film paper table format", "Choose film, paper, spectral table or format by name from asset_list. Paper also accepts auto or scan, table accepts auto. Applies the stock's development defaults."},
		"reset":    {"section", "Reset a section listed by asset_list with stock-specific defaults. Preserve the grain, halation and diffusion switches."},
		"download": {"latest", "Download and verify the spectral data needed by this edit into the private catalog. latest=true chooses the current default."},
	},
	"channelmixerrgb": {
		"illuminant":     {"hue chroma", "Read the illuminant or choose a custom one with hue in degrees and chroma 0..300 as on the panel. Chromatic adaptation must be enabled."},
		"charts":         {"chart", "List supported charts and optimizers. Supply a chart ID for patch centers and reference Lab values."},
		"profile":        {"chart quad margin optimize patches apply", "Fit the input chart and report ΔE, matrix, illuminant and exposure. quad is an array of four [x,y] image fractions in chart order TL TR BR BL, or reuse the saved box. chart defaults to xrite_2014, margin to 0.5. patches=true for readings. apply=true commits."},
		"validate_chart": {"chart quad margin patches", "Measure ΔE after processing. Same chart and quad as profile."},
	},
	"colorharmonizer": {
		"detect": {"apply histogram", "Detect the best rule and anchor using the input UCS chroma histogram. apply=false measures only. histogram=true returns 360 bins."},
		"guide":  {"sync type width rotation angles", "Read or set the vectorscope guide in RYB degrees. sync=push, pull, on or off. Named type=none, monochromatic, analogous, analogous_complementary, complementary, split_complementary, dyad, triad, tetrad or square with rotation. width=normal, large, narrow or line. For custom guides, angles=[...] with 2..4 values. Pull to store custom angles in the module."},
	},
	"colormapping": {
		"source":   {"source instance histogram", "Acquire the reference palette only. source is an image ID or local file, default this image. instance selects the reference module."},
		"target":   {"histogram", "Acquire the current target palette and apply any saved source."},
		"transfer": {"source instance histogram", "Acquire both palettes in one edit. source is a reference image ID or local file. Set n, equalization and dominance via module_set."},
		"stats":    {"histogram", "Read Lab clusters and assignments. histogram=true includes the 2048-bin inverse source and cumulative target tables."},
	},
	"ashift": {"detect": {"enhance ransac select exclude fit rotation lens_shift shear limit offset", "Detect structural lines in the uncropped input. Endpoints use image fractions before fitting. enhance=none, edges, detail or both. RANSAC is on by default. Reuse selected IDs in select, optionally exclude IDs. To apply, add fit=vertical, horizontal, both or auto. rotation and lens_shift default on. shear needs both axes. limit (default 40) and offset page the lines."}},
	"agx": {
		"read_exposure": {"instance", "Set black/white EV and gamma from the first enabled, preferably unmasked exposure. Optionally choose an exposure instance."},
		"primaries":     {"name", "Set blender, smooth or unmodified primaries. from_pre copies the pre-curve adjustments to the post-curve controls."},
		"curve":         {"", "Sample the displayed AgX curve at x=0..1 by 1/256, with nodes, pivot EV and toe/shoulder fallback flags."},
	},
	"filmicrgb":  {"curve": {"", "Sample the spline at x=0..1 by 1/256 before output power, with nodes, contrast clamp and range warnings."}},
	"colorequal": {"adjust": {"point hue channel delta", "Measure a UCS hue at point=[x,y] or specify a hue in degrees. Optional Gaussian-weighted delta in degrees for hue or fractions for saturation and brightness."}},
	"colorzones": {"adjust": {"channel x y radius", "Edit lightness, chroma or hue at curve x toward y, weighted by radius. Values in 0..1."}},
	"toneequal": {
		"auto_exposure": {"", "Center the filtered mask histogram."},
		"auto_contrast": {"", "Spread the filtered mask histogram."},
		"adjust":        {"point ev delta", "Adjust around a point [x,y] or a band ev using native interpolation. delta in stops."},
		"curve":         {"smoothing", "Measure correction at 1/8-stop intervals from -8 to 0 EV. Optionally set desktop smoothing -2.33..1.67."},
	},
	"rgblevels":    {"auto": {"box channel", "Run native auto levels on the whole frame or box=[left,top,right,bottom] in visible fractions. channel=all or red, green, blue in independent mode."}},
	"basicadj":     {"auto": {"box", "Run native auto exposure, optionally for box=[left,top,right,bottom] in visible fractions."}},
	"levels":       {"auto": {"box", "Set manual black, gray and white from the native Lab histogram. Optional normalized box."}},
	"exposure":     {"effective": {"", "Get the effective EV, computed deflicker correction, camera compensation, adjusted black and scale."}},
	"colorchecker": {"patch": {"index lch", "Read zero-based source/target patch. Optionally set target lch=[L*,C*,hue degrees]."}},
	"highlights":   {"auto_disable": {"", "Test the uncropped image with the inpaint opposed solver. Disable only when it found no clipped pixels."}},
	"temperature": {
		"temperature": {"kelvin tint", "Set white balance from Kelvin (1901..25000) and tint (0.135..2.326). Omit one to keep the current value. asset_list converts back."},
		"preset":      {"name tuning", "Choose as_shot, d65 or a camera white balance from asset_list. tuning can interpolate between listed integers."},
	},
	"denoiseprofile": {"profile": {"name", "Select auto, generic or the exact name of an ISO profile from asset_list."}},
	"lens": {
		"autoscale": {"", "Use native Lensfun autoscaling or reset the embedded scale."},
		"upgrade":   {"", "Use version 2 of the embedded correction, when available."},
	},
}

// Resource metadata is derived by darktable. Returning its owner in the
// same schema prevents clients from constructing invalid parameter blobs.
func derivedBy(op, key string) string {
	switch op {
	case "lut3d":
		if key == "nb_keypoints" {
			return "module_set with filepath and optional lutname"
		}
	case "rasterfile":
		if key != "mode" {
			return "mask_import operation=rasterfile"
		}
	case "spektrafilm":
		if key == "lut_hash" || key == "pack_hash" {
			return "module_action action=select"
		}
	}
	return ""
}

func addModuleHelp(p, data object) {
	name, _ := p["operation"].(string)
	if actions := moduleActions[name]; len(actions) > 0 {
		data["actions"] = actions
	}
	fields, _ := data["fields"].([]any)
	for _, v := range fields {
		f, _ := v.(object)
		key, _ := f["name"].(string)
		if scale, ok := sliders[name+"."+key]; ok {
			f["unit"], f["display"] = scale.native, scale.display(f["value"])
		}
		if owner := derivedBy(name, key); owner != "" {
			f["read_only"], f["via"] = true, owner
		}
		if name == "overlay" && key == "filename" {
			f["alias_for"] = "imgid"
		}
		if name == "colormapping" && f["name"] == "source_ihist" && p["raw"] != true {
			delete(f, "value")
			delete(f, "default")
			f["read"] = "module_action action=stats options={\"histogram\":true} or module_get raw=true"
		}
		if name == "negadoctor" && key == "exposure" {
			if x, ok := f["value"].(float64); ok && x > 0 {
				f["print_ev"] = math.Log2(x)
				f["display"] = (slider{"EV", "EV", 1, 0}).display(math.Log2(x))
			}
			f["unit"] = "linear"
		}
		if name == "borders" {
			switch f["name"] {
			case "aspect", "pos_h", "pos_v":
				x, _ := f["value"].(float64)
				label := fmt.Sprintf("%.6g", x)
				for i := 1; i <= 200; i++ {
					num := math.Round(float64(i) * x)
					if math.Abs(x-num/float64(i)) < 1e-6 {
						label = fmt.Sprintf("%.0f/%d", num, i)
						break
					}
				}
				if f["name"] == "aspect" {
					f["special"] = object{"constant": -1, "image": 0}
					if x == -1 {
						label = "constant"
					}
					if x == 0 {
						label = "image"
					}
				}
				f["display"] = label
			}
		}
	}
}

func (e *engine) operation(p object) (object, error) {
	name, _ := p["operation"].(string)
	action, _ := p["action"].(string)
	spec, ok := moduleActions[name][action]
	if !ok {
		return nil, fmt.Errorf("unknown %s action %q. See module_get", name, action)
	}
	if _, ok := p["options"]; !ok {
		p["options"] = object{}
	}
	args, ok := p["options"].(object)
	if !ok {
		return nil, fmt.Errorf("options must be an object")
	}
	if err := checkKeys(args, spec.Options); err != nil {
		return nil, err
	}
	if name == "colormapping" && (action == "source" || action == "transfer") {
		if x, ok := args["source"]; ok {
			switch v := x.(type) {
			case string:
				id, err := e.importOne(v)
				if err != nil {
					return nil, err
				}
				args["source"] = id
			case float64:
				if v < 1 || v > math.MaxInt32 || v != math.Round(v) {
					return nil, fmt.Errorf("invalid source image ID")
				}
			default:
				return nil, fmt.Errorf("source must be an image ID or local file")
			}
		} else if action == "transfer" {
			return nil, fmt.Errorf("transfer requires a source image ID or local file")
		}
	}
	if name == "highlights" && action == "auto_disable" {
		diag := moduleRef(p)
		diag["view"] = "detect"
		data, err := e.call("sample", object{"diagnostic": diag, "width": 768, "height": 768, "uncropped": true, "points": []point{{.5, .5}}})
		if err != nil {
			return nil, err
		}
		check, ok := data["diagnostic"].(object)
		if !ok || check["clipped"] == nil {
			return nil, fmt.Errorf("no clipping measurement")
		}
		check["applied"] = false
		if check["clipped"] == false {
			req := moduleRef(p)
			req["enabled"] = false
			if _, err = e.call("module_enable", req); err != nil {
				return nil, err
			}
			check["applied"] = true
		}
		return check, nil
	}
	data, err := e.call("module_action", p)
	if name == "colormapping" && err == nil {
		if changed, ok := data["changed"].(object); ok {
			delete(changed, "source_ihist")
		}
	}
	return data, err
}
