package main

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// Nested keys are checked here as well as top-level action keys. JSON-GLib
// otherwise silently supplies defaults for wrong types and misspelled keys.
func checkKeys(p object, allowed string) error {
	keys := strings.Fields(allowed)
	for k, v := range p {
		if !slices.Contains(keys, k) {
			return fmt.Errorf("unknown field %q. Options: %s", k, allowed)
		}
		if v == nil {
			return fmt.Errorf("%s cannot be null", k)
		}
	}
	return nil
}

var shapes = map[string]string{
	"circle":     "x y r border",
	"ellipse":    "x y ra rb rotation border proportional",
	"gradient":   "x y rotation compression curvature steepness linear",
	"brush":      "points width hardness density corners",
	"path":       "points border corners",
	"group":      "members",
	"parametric": "parametric disabled_ranges",
	"raster":     "raster_source",
}

func validateShape(s object, kind string, depth int) error {
	if depth > 8 || len(s) == 0 {
		return errors.New("expect a nonempty shape, at most eight groups deep")
	}
	if t, ok := s["type"]; ok {
		if kind != "" && t != kind {
			return fmt.Errorf("cannot change shape type %s", kind)
		}
		kind, _ = t.(string)
	}
	fields, ok := shapes[kind]
	if !ok {
		return fmt.Errorf("unknown or missing shape type %q", kind)
	}
	fields += " type"
	if depth > 0 {
		fields += " name combine inverted opacity"
	}
	if err := checkKeys(s, fields); err != nil {
		return err
	}
	for k, v := range s {
		switch k {
		case "type", "name", "combine", "corners":
			t, ok := v.(string)
			if !ok || t == "" || strings.ContainsRune(t, 0) {
				return fmt.Errorf("%s needs text", k)
			}
			if k == "combine" && !slices.Contains([]string{"union", "intersection", "difference", "exclusion", "screen", "product", "sum"}, t) {
				return fmt.Errorf("unknown mask combination %q", t)
			}
			if k == "corners" && s["points"] == nil {
				return errors.New("corners requires new points")
			}
		case "linear", "proportional", "inverted":
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("%s requires true or false", k)
			}
		case "raster_source", "parametric":
			if o, ok := v.(object); !ok || len(o) == 0 {
				return fmt.Errorf("%s needs a nonempty object", k)
			}
		case "members":
			children, ok := v.([]any)
			if !ok || len(children) == 0 {
				return errors.New("members needs an array of shapes")
			}
			for i, c := range children {
				child, _ := c.(object)
				if err := validateShape(child, "", depth+1); err != nil {
					return fmt.Errorf("member %d: %w", i, err)
				}
			}
		case "points":
			points, ok := v.([]any)
			if !ok || len(points) == 0 {
				return errors.New("points needs an array")
			}
			for i, p := range points {
				if err := validateNode(p, kind); err != nil {
					return fmt.Errorf("point %d: %w", i, err)
				}
			}
		default:
			n, ok := v.(float64)
			if !ok || math.IsInf(n, 0) || math.IsNaN(n) {
				return fmt.Errorf("%s must be numeric", k)
			}
			if k == "opacity" && (n < 0 || n > 1) {
				return errors.New("opacity must be in 0..1")
			}
		}
	}
	return nil
}

func validateNode(v any, kind string) error {
	node, ok := v.(object)
	if !ok {
		_, err := pair(v)
		return err
	}
	fields := "corner ctrl1 ctrl2 border smooth"
	if kind == "brush" {
		fields += " hardness density"
	}
	if err := checkKeys(node, fields); err != nil {
		return err
	}
	if node["corner"] == nil {
		return errors.New("missing corner")
	}
	if (node["ctrl1"] == nil) != (node["ctrl2"] == nil) {
		return errors.New("provide both handles or use mask_node")
	}
	for k, x := range node {
		switch k {
		case "smooth":
			if _, ok := x.(bool); !ok {
				return errors.New("smooth must be boolean")
			}
		case "hardness", "density":
			if _, ok := x.(float64); !ok {
				return fmt.Errorf("%s must be numeric", k)
			}
		default:
			_, err := pair(x)
			if err != nil {
				return fmt.Errorf("invalid %s pair", k)
			}
		}
	}
	return nil
}

func moduleRef(p object) object {
	r := object{"operation": p["operation"]}
	if x, ok := p["instance"]; ok {
		r["instance"] = x
	}
	return r
}

func (e *engine) checkShape(p, s object, add bool, space string) error {
	var shape object
	if !add {
		id, _ := p["formid"].(float64)
		list, err := e.call("mask_list", moduleRef(p))
		if err != nil {
			return err
		}
		shape = findShape(list["shapes"], id)
		if shape == nil {
			return fmt.Errorf("formid %.0f not found. See mask_list", id)
		}
		if shape["type"] == "group" {
			return errors.New("set group name, active, operator, opacity, invert_output or refine outside shape")
		}
	}
	return e.convertPatch(s, shape, space)
}

// Convert only the geometry being edited. A single-axis movement in display
// space can change both native coordinates after a rotation or lens warp.
func (e *engine) convertPatch(s, shape object, space string) error {
	kind, _ := shape["type"].(string)
	add := shape == nil
	if err := validateShape(s, kind, 0); err != nil {
		return err
	}
	if space == "raw" || kind == "parametric" || kind == "raster" {
		return nil
	}
	if !add && s["points"] != nil {
		return e.convertPoints(s, shape, space)
	}
	if space == "image" {
		if !add && shape["x"] != nil && (s["x"] != nil || s["y"] != nil) {
			// Preserve a center read back from mask_list through non-linear
			// lens and perspective transforms, including single-axis edits.
			ref := object{"x": shape["x"], "y": shape["y"]}
			if err := e.transformShape(ref, "raw", space); err != nil {
				return err
			}
			if fillCenter(s, ref) {
				s["x"], s["y"] = shape["x"], shape["y"]
				return nil
			}
		}
		return e.transformShape(s, space, "raw")
	}
	f, err := e.rawFrame()
	if err != nil {
		return err
	}
	if add {
		return e.pixelShape(s, f, true)
	}
	if kind == "brush" || kind == "path" {
		// A common feather width in display pixels may have a different
		// native width at every node. Keep anchors and handles untouched.
		width := "border"
		if kind == "brush" {
			width = "width"
		}
		w, given := s[width].(float64)
		if !given {
			return nil
		}
		nodes := shape["points"].([]any)
		anchors := make([]point, len(nodes))
		for i, v := range nodes {
			anchors[i], err = pair(v.(object)["corner"])
			if err != nil {
				return err
			}
		}
		ms, err := e.metrics(anchors, f)
		if err != nil {
			return err
		}
		for i, v := range nodes {
			node := v.(object)
			r := w / f.length(ms[i], false)
			node["border"] = point{r, r}
			for _, field := range []string{"density", "hardness"} {
				if s[field] != nil {
					node[field] = s[field]
				}
			}
		}
		delete(s, width)
		s["points"] = nodes
		return nil
	}
	// Context for the local length and angle conversion is not part of
	// the patch. Only send properties the caller actually supplied.
	ref := geometry(shape)
	if err := e.pixelShape(ref, f, false); err != nil {
		return err
	}
	patch := maps.Clone(s)
	stationary := fillCenter(patch, ref)
	for _, key := range []string{"type", "rotation", "proportional"} {
		if patch[key] == nil && ref[key] != nil {
			patch[key] = ref[key]
		}
	}
	if err := e.pixelShape(patch, f, true); err != nil {
		return err
	}
	if s["x"] != nil || s["y"] != nil {
		s["x"], s["y"] = patch["x"], patch["y"]
		if stationary {
			s["x"], s["y"] = shape["x"], shape["y"]
		}
	}
	for k, v := range s {
		if k != "x" && k != "y" {
			s[k] = patch[k]
			if v == ref[k] && shape[k] != nil {
				s[k] = shape[k]
			}
		}
	}
	return nil
}

// A path or brush is written as a complete list. Keep every untouched
// coordinate bit-for-bit, even if just one handle or a density changed.
// The forward and inverse lens models are not exact numerical inverses.
func (e *engine) convertPoints(s, shape object, space string) error {
	f := frame{}
	if space == "pixels" {
		var err error
		f, err = e.rawFrame()
		if err != nil {
			return err
		}
	}
	convert := func(g object, toRaw bool) error {
		if space == "pixels" {
			return e.pixelShape(g, f, toRaw)
		}
		if toRaw {
			return e.transformShape(g, space, "raw")
		}
		return e.transformShape(g, "raw", space)
	}
	src, _ := shape["points"].([]any)
	nodes, _ := s["points"].([]any)
	if len(nodes) != len(src) {
		return convert(s, true)
	}
	ref := make([]any, len(src))
	for i, v := range src {
		ref[i] = maps.Clone(v.(object))
	}
	if err := convert(object{"points": ref}, false); err != nil {
		return err
	}
	type keep struct {
		node  object
		key   string
		value any
	}
	var same []keep
	for i, v := range nodes {
		node, ok := v.(object)
		if !ok {
			continue
		}
		for _, k := range []string{"corner", "ctrl1", "ctrl2", "border"} {
			if node[k] == nil {
				continue
			}
			old, err := pair(ref[i].(object)[k])
			given, _ := pair(node[k])
			if err == nil && old == given {
				same = append(same, keep{node, k, src[i].(object)[k]})
			}
		}
	}
	if err := convert(s, true); err != nil {
		return err
	}
	for _, a := range same {
		a.node[a.key] = a.value
	}
	return nil
}

func fillCenter(s, current object) bool {
	for _, key := range []string{"x", "y"} {
		if s[key] == nil {
			s[key] = current[key]
		}
	}
	return s["x"] == current["x"] && s["y"] == current["y"]
}

func (e *engine) patchSpot(p object, space string) error {
	if p["shape"] == nil && p["x"] == nil && p["y"] == nil && p["r"] == nil && p["sx"] == nil && p["sy"] == nil {
		return nil
	}
	list, err := e.call("retouch_list", moduleRef(p))
	if err != nil {
		return err
	}
	id, _ := p["formid"].(float64)
	spot := findShape(list["spots"], id)
	if spot == nil {
		return fmt.Errorf("spot %.0f not found. See retouch_list", id)
	}
	if v, ok := p["shape"]; ok {
		sh, _ := v.(object)
		if err := e.convertPatch(sh, spot, space); err != nil {
			return err
		}
	} else if p["x"] != nil || p["y"] != nil || p["r"] != nil {
		if spot["type"] != "circle" {
			return errors.New("x, y and r are circle shortcuts. Use shape for other spots")
		}
		sh := object{}
		for _, key := range []string{"x", "y", "r"} {
			if v, ok := p[key]; ok {
				sh[key] = v
			}
		}
		if err := e.convertPatch(sh, spot, space); err != nil {
			return err
		}
		maps.Copy(p, sh)
	}
	if p["sx"] != nil || p["sy"] != nil {
		if spot["sx"] == nil || spot["sy"] == nil {
			return errors.New("this spot has no source")
		}
		old := object{"type": "circle", "x": spot["sx"], "y": spot["sy"]}
		src := object{}
		for _, key := range []string{"x", "y"} {
			if v, ok := p["s"+key]; ok {
				src[key] = v
			}
		}
		if err := e.convertPatch(src, old, space); err != nil {
			return fmt.Errorf("source: %w", err)
		}
		for k, v := range src {
			p["s"+k] = v
		}
	}
	return nil
}

func (e *engine) retouch(r request) (object, error) {
	p := r.args
	// Keep the original raw default for existing recipes. In image space
	// transform source and destination independently through the actual pipe.
	space := "raw"
	if v, ok := p["space"]; ok {
		if v != "image" && v != "raw" && v != "pixels" {
			return nil, errors.New("space must be pixels, image or raw")
		}
		space = v.(string)
		delete(p, "space")
	}
	if r.action == "retouch_set" {
		if err := e.patchSpot(p, space); err != nil {
			return nil, err
		}
		return e.call(r.action, p)
	}
	var f frame
	if space == "pixels" {
		var err error
		if f, err = e.rawFrame(); err != nil {
			return nil, err
		}

	}
	convert := func(s object, from, to string) error {
		if space == "pixels" {
			return e.pixelShape(s, f, to == "raw")
		}
		return e.transformShape(s, from, to)
	}
	transform := func(s object, from, to string) error {
		if from == to {
			return nil
		}
		if err := convert(s, from, to); err != nil {
			return err
		}
		if s["sx"] != nil || s["sy"] != nil {
			src := object{"x": s["sx"], "y": s["sy"]}
			if err := e.transformShape(src, from, to); err != nil {
				return fmt.Errorf("source sx,sy: %w", err)
			}
			s["sx"], s["sy"] = src["x"], src["y"]
		}
		if shape, ok := s["shape"].(object); ok {
			return convert(shape, from, to)
		}
		return nil
	}
	if r.action == "retouch_list" {
		out, err := e.call(r.action, p)
		if err != nil {
			return nil, err
		}
		out["space"] = space
		spots, _ := out["spots"].([]any)
		for _, spot := range spots {
			s, _ := spot.(object)
			if err := transform(s, "raw", space); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	spots, _ := p["spots"].([]any)
	for i, spot := range spots {
		s, ok := spot.(object)
		if !ok {
			return nil, fmt.Errorf("spot %d must be an object", i)
		}
		if err := checkKeys(s, "key algorithm scale shape x y r sx sy source_angle opacity blur_type blur_radius fill_mode fill_color fill_brightness"); err != nil {
			return nil, err
		}
		if v, yes := s["shape"]; yes {
			sh, _ := v.(object)
			if err := validateShape(sh, "", 0); err != nil {
				return nil, err
			}
		}
		if err := transform(s, space, "raw"); err != nil {
			return nil, err
		}
	}
	return e.call(r.action, p)
}
