package main

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// JSON-GLib coerces e.g. a text instance, history position or coordinate to
// zero. Check the shared controls before sending anything to the catalog.
func whole(v any, min int) bool {
	if i, ok := v.(int); ok {
		return i >= min && i <= math.MaxInt32
	}
	n, ok := v.(float64)
	return ok && n >= float64(min) && n <= math.MaxInt32 && math.Trunc(n) == n
}

func checkReference(o object) error {
	if name, ok := o["operation"].(string); !ok || name == "" || strings.ContainsRune(name, 0) {
		return errors.New("operation requires a module name, e.g. exposure")
	}
	if v, set := o["instance"]; set && !whole(v, 0) {
		return errors.New("instance must be a nonnegative integer from module_list")
	}
	return nil
}

func checkBox(v any, partial, pixels bool) error {
	o, ok := v.(object)
	if !ok {
		return errors.New("expected {left,top,right,bottom}")
	}
	if err := checkKeys(o, "left top right bottom"); err != nil {
		return err
	}
	limit := 1.
	if pixels {
		limit = math.MaxInt32
	}
	q := [4]float64{0, 0, limit, limit}
	for i, key := range []string{"left", "top", "right", "bottom"} {
		x, exists := o[key]
		if partial && !exists {
			continue
		}
		value, ok := x.(float64)
		if !ok || value < 0 || value > limit {
			if pixels {
				return fmt.Errorf("%s needs a nonnegative pixel coordinate", key)
			}
			return fmt.Errorf("%s needs a fraction 0..1", key)
		}
		q[i] = value
	}
	if q[0] >= q[2] || q[1] >= q[3] {
		return errors.New("expected left < right and top < bottom")
	}
	return nil
}

func checkArgs(action string, p object) error {
	for k, v := range p {
		if v == nil {
			if k == "crop" || k == "refine" {
				continue
			}
			return fmt.Errorf("%s cannot be null", k)
		}
		if s, ok := v.(string); ok && strings.ContainsRune(s, 0) {
			return fmt.Errorf("%s contains a NUL", k)
		}
		switch k {
		case "compare", "original":
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("%s requires true or false", k)
			}
		case "space":
			if action == "sample" && v != "image" && v != "pixels" && v != "preview" {
				return errors.New("sample space must be image, pixels or preview")
			}
		case "autocrop":
			if toggle, ok := v.(bool); ok {
				p[k] = "ASHIFT_CROP_OFF"
				if toggle {
					p[k] = "ASHIFT_CROP_LARGEST"
				}
			}
		case "after", "before", "moves", "show_mask", "blend_of", "diagnostic":
			o, _ := v.(object)
			if err := checkReference(o); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			if k != "diagnostic" {
				keys := op
				if k == "show_mask" {
					keys += " channel"
				}
				if err := checkKeys(o, keys); err != nil {
					return fmt.Errorf("%s: %w", k, err)
				}
			}
			if err := checkArgs(k, o); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
		case "options":
			if _, ok := v.(bool); action == "blend_get" && !ok {
				return errors.New("blend_get options requires true or false")
			}
		case "proof":
			o, ok := v.(object)
			if !ok {
				return errors.New("proof needs {profile,intent,bpc,gamut}")
			}
			if err := checkArgs(k, o); err != nil {
				return err
			}
		case "box", "crop":
			if err := checkBox(v, false, false); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
		case "points", "boxes":
			if action != "sample" {
				continue
			}
			list, ok := v.([]any)
			if !ok {
				return fmt.Errorf("%s needs an array", k)
			}
			pixels := p["space"] == "pixels" || p["space"] == "preview"
			for i, item := range list {
				if k == "boxes" {
					if err := checkBox(item, true, pixels); err != nil {
						return fmt.Errorf("%s[%d]: %w", k, i, err)
					}
				} else if pt, err := pair(item); err != nil || pt[0] < 0 || pt[1] < 0 || pt[0] > math.MaxInt32 || pt[1] > math.MaxInt32 {
					return fmt.Errorf("points[%d] needs nonnegative [x,y] coordinates", i)
				} else if !pixels && (pt[0] > 1 || pt[1] > 1) {
					return fmt.Errorf("points[%d] needs [x,y] in image fractions 0..1", i)
				}
			}
		case "point":
			if _, err := pair(v); err != nil {
				return fmt.Errorf("point: %w", err)
			}
		case "instance", "history_end", "end", "index", "count", "offset", "limit", "passes", "cleanup", "render_size", "zone", "dpi", "bpp", "max_width", "max_height", "input_size", "radius", "bins", "quality":
			if !whole(v, 0) {
				return fmt.Errorf("%s must be a nonnegative integer", k)
			}
		case "width", "height", "formid", "parent", "leader", "film_id":
			if !whole(v, 1) {
				return fmt.Errorf("%s must be a positive integer", k)
			}
		case "from", "to":
			if action != "coords" && !whole(v, 0) {
				return fmt.Errorf("%s must be a nonnegative integer", k)
			}
		case "enabled", "all", "append", "autoapply", "automatic", "bpc", "clear", "copy", "details", "full", "gamut", "geometry", "high_quality", "include", "inverted", "keep_mask", "lens_shift", "mark", "measure", "mixing", "module_order", "omit_pixels", "on", "preserve_gamut", "private", "raw", "recursive", "refresh", "remote", "resolve", "rotation", "shear", "smooth", "style_append", "suppress", "truncate", "uncropped", "unused", "upscale", "vectorize", "virgin", "active", "bypass", "invert_output", "masks", "filter":
			if k == "filter" && action != "preset_manage" || k == "masks" && action != "export" {
				continue
			}
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("%s requires true or false", k)
			}
		case "zoom", "center_x", "center_y", "dx", "dy", "opacity", "feather", "smoothing", "threshold", "boost", "angle", "x", "y", "sx", "sy", "r", "source_angle", "strength", "lower", "upper":
			if _, ok := v.(float64); !ok {
				return fmt.Errorf("%s must be numeric", k)
			}
		}
	}
	return nil
}
