package main

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

type point [2]float64

func pair(v any) (point, error) {
	if pt, ok := v.(point); ok {
		return pt, nil
	}
	a, ok := v.([]any)
	if !ok || len(a) != 2 {
		return point{}, errors.New("expected [x,y]")
	}
	x, xok := a[0].(float64)
	y, yok := a[1].(float64)
	if !xok || !yok {
		return point{}, errors.New("point coordinates must be numbers")
	}
	return point{x, y}, nil
}
func (e *engine) coords(points []point, from, to string) ([]point, error) {
	if from == to || len(points) == 0 {
		return points, nil
	}
	data, err := e.call("coords", object{"points": points, "from": from, "to": to})
	if err != nil {
		return nil, err
	}
	a, _ := data["points"].([]any)
	if len(a) != len(points) {
		return nil, errors.New("incomplete coordinate transform")
	}
	result := make([]point, len(a))
	for i, p := range a {
		result[i], err = pair(p)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// Shape locations follow the preview. Radii, borders and rotations stay in
// native units, since lens correction can turn a circle into a non-circle.
func (e *engine) transformShape(shape object, from, to string) error {
	if shape == nil {
		return errors.New("expected shape object")
	}
	if shape["x"] != nil || shape["y"] != nil {
		p, err := pair([]any{shape["x"], shape["y"]})
		if err != nil {
			return errors.New("supply both x and y in image space")
		}
		pts, err := e.coords([]point{p}, from, to)
		if err != nil {
			return err
		}
		shape["x"], shape["y"] = pts[0][0], pts[0][1]
	}
	if prompts, ok := shape["prompts"].([]any); ok {
		if err := e.prompts(prompts, from, to); err != nil {
			return err
		}
	}
	// Batch every corner and handle of a path in one trip through the pipeline.
	if nodes, ok := shape["points"].([]any); ok {
		var pts []point
		fields := []string{"corner", "ctrl1", "ctrl2"}
		for i, node := range nodes {
			if data, ok := node.(object); ok {
				if data["corner"] == nil {
					return fmt.Errorf("point %d needs a corner", i)
				}
				for _, key := range fields {
					if v, exists := data[key]; exists {
						p, err := pair(v)
						if err != nil {
							return fmt.Errorf("point %d %s: %w", i, key, err)
						}
						pts = append(pts, p)
					}
				}
			} else {
				p, err := pair(node)
				if err != nil {
					return fmt.Errorf("point %d: %w", i, err)
				}
				pts = append(pts, p)
			}
		}
		mapped, err := e.coords(pts, from, to)
		if err != nil {
			return err
		}
		for i, node := range nodes {
			if data, ok := node.(object); ok {
				for _, key := range fields {
					if _, exists := data[key]; exists {
						data[key], mapped = mapped[0], mapped[1:]
					}
				}
			} else {
				nodes[i], mapped = mapped[0], mapped[1:]
			}
		}
	}
	if children, ok := shape["members"].([]any); ok {
		for _, c := range children {
			child, _ := c.(object)
			if err := e.transformShape(child, from, to); err != nil {
				return err
			}
		}
	}
	return nil
}

func findShape(v any, id float64) object {
	shapes, _ := v.([]any)
	for _, entry := range shapes {
		shape, _ := entry.(object)
		if shape["formid"] == id {
			return shape
		}
		if s := findShape(shape["members"], id); s != nil {
			return s
		}
	}
	return nil
}

// Split the stored Bezier in sensor space using de Casteljau. The two new
// segments describe the same contour, even under a non-linear correction.
func splitNode(nodes []any, i int, brush bool, t float64) ([]any, error) {
	if !(0 < t && t < 1) || i < 0 || i >= len(nodes) || (brush && i+1 == len(nodes)) {
		return nil, errors.New("split needs a following segment and 0 < t < 1")
	}
	a, _ := nodes[i].(object)
	b, _ := nodes[(i+1)%len(nodes)].(object)
	var v [6]point
	for j, raw := range []any{a["corner"], a["ctrl2"], b["ctrl1"], b["corner"], a["border"], b["border"]} {
		p, err := pair(raw)
		if err != nil {
			return nil, err
		}
		v[j] = p
	}
	lerp := func(x, y float64) float64 { return x + (y-x)*t }
	mix := func(x, y point) point { return point{lerp(x[0], y[0]), lerp(x[1], y[1])} }
	p, q, r := mix(v[0], v[1]), mix(v[1], v[2]), mix(v[2], v[3])
	left, right := mix(p, q), mix(q, r)
	node := object{"corner": mix(left, right), "ctrl1": left, "ctrl2": right, "smooth": false,
		"border": point{lerp(v[4][1], v[5][0]), lerp(v[4][1], v[5][0])}}
	if brush {
		for _, key := range []string{"hardness", "density"} {
			x, aok := a[key].(float64)
			y, bok := b[key].(float64)
			if !aok || !bok {
				return nil, errors.New("incomplete brush parameters")
			}
			node[key] = lerp(x, y)
		}
	}
	a["ctrl2"], b["ctrl1"], a["smooth"], b["smooth"] = p, r, false, false
	return slices.Insert(nodes, i+1, any(node)), nil
}

// Retouch spots and blend masks can coexist on one module. They use
// different native ownership and history, even when the geometry is alike.
func (e *engine) shapeAt(p object) (object, string, error) {
	params := moduleRef(p)
	list, err := e.call("mask_list", params)
	if err != nil {
		return nil, "", err
	}
	id, _ := p["formid"].(float64)
	root, _ := list["root"].(object)
	if root != nil && (p["formid"] == nil || root["formid"] == id) {
		return object{"type": "group", "members": list["shapes"]}, "mask_set", nil
	}
	if shape := findShape(list["shapes"], id); shape != nil {
		return shape, "mask_set", nil
	}
	if id != 0 && (p["operation"] == "retouch" || p["operation"] == "spots") {
		rt, err := e.call("retouch_list", params)
		if err != nil {
			return nil, "", err
		}
		if spot := findShape(rt["spots"], id); spot != nil {
			return spot, "retouch_set", nil
		}
	}
	return nil, "", errors.New("no matching form on this instance. See mask_list or retouch_list")
}

func (e *engine) node(p object, space string) (object, error) {
	id, ok := p["formid"].(float64)
	if !ok || id <= 0 {
		return nil, errors.New("formid required. See mask_list")
	}
	idx, ok := p["index"].(float64)
	if !ok || idx < 0 || idx != math.Trunc(idx) {
		return nil, errors.New("index must be a zero-based integer")
	}
	params := moduleRef(p)
	shape, action, err := e.shapeAt(p)
	if err != nil {
		return nil, err
	}
	pts, _ := shape["points"].([]any)
	if idx >= float64(len(pts)) {
		return nil, fmt.Errorf("index %.0f out of range for %d points", idx, len(pts))
	}
	edit := p["edit"]
	brush := shape["type"] == "brush"
	if edit != "split" && p["t"] != nil {
		return nil, errors.New("t requires edit=split")
	}
	params["formid"] = id
	if parent, ok := p["parent"]; ok {
		if action == "retouch_set" {
			return nil, errors.New("retouch spots have one owner")
		}
		params["parent"] = parent
	}
	commit := func() (object, error) {
		params["shape"] = object{"type": shape["type"], "points": pts}
		return e.call(action, params)
	}
	changed := false
	switch edit {
	case "delete":
		if err := checkKeys(p, "operation instance formid parent index edit"); err != nil {
			return nil, err
		}
		if len(pts) <= 2 || (!brush && len(pts) <= 3) {
			return nil, errors.New("a brush needs two points and a path needs three")
		}
		pts = slices.Delete(pts, int(idx), int(idx)+1)
		return commit()
	case "split":
		t := .5
		if v, ok := p["t"]; ok {
			t, _ = v.(float64)
		}
		pts, err = splitNode(pts, int(idx), brush, t)
		if err != nil {
			return nil, err
		}
		idx++
		changed = true
	case nil, "set":
	default:
		return nil, errors.New("edit must be set, split or delete")
	}
	node, ok := pts[int(idx)].(object)
	if !ok {
		return nil, errors.New("missing point data")
	}
	if p["corner"] != nil || p["ctrl1"] != nil || p["ctrl2"] != nil || p["dx"] != nil || p["dy"] != nil {
		if err = e.moveNode(node, p, space); err != nil {
			return nil, err
		}
		changed = true
	}
	if v, ok := p["border"]; ok {
		if x, ok := v.(float64); ok {
			v = []any{x, x}
		}
		b, err := pair(v)
		if space == "pixels" && err == nil {
			f, err := e.rawFrame()
			if err != nil {
				return nil, err
			}
			anchor, err := pair(node["corner"])
			if err != nil {
				return nil, err
			}
			ms, err := e.metrics([]point{anchor}, f)
			if err != nil {
				return nil, err
			}
			l := f.length(ms[0], false)
			b[0] /= l
			b[1] /= l
		}
		if err != nil || b[0] < 0 || b[0] > 1 || b[1] < 0 || b[1] > 1 {
			return nil, errors.New("border must be a fraction or pair in 0..1")
		}
		node["border"] = b
		changed = true
	}
	for _, k := range []string{"hardness", "density"} {
		if val, ok := p[k]; ok {
			f, valid := val.(float64)
			if shape["type"] != "brush" || !valid || f < 0 || f > 1 {
				return nil, fmt.Errorf("%s requires a brush and a fraction in 0..1", k)
			}
			node[k] = f
			changed = true
		}
	}
	if v, ok := p["smooth"]; ok {
		smooth, ok := v.(bool)
		if !ok || p["ctrl1"] != nil || p["ctrl2"] != nil {
			return nil, errors.New("use smooth=true/false or specify handles")
		}
		node["smooth"] = smooth
		delete(node, "ctrl1")
		delete(node, "ctrl2")
		changed = true
	}
	if !changed {
		return nil, errors.New("provide corner, dx/dy, ctrl1/ctrl2, smooth, border, hardness or density")
	}
	res, err := commit()
	if err == nil {
		res["index"] = idx
		if p["smooth"] != nil {
			// When automatic handles are recalculated, return their final values.
			query, key := "mask_list", "shapes"
			if action == "retouch_set" {
				query, key = "retouch_list", "spots"
			}
			current, err := e.call(query, moduleRef(p))
			if err != nil {
				return nil, err
			}
			if shape := findShape(current[key], id); shape != nil {
				if nodes, ok := shape["points"].([]any); ok && int(idx) < len(nodes) {
					node, _ = nodes[int(idx)].(object)
				}
			}
		}
		res["raw_node"] = node
	}
	return res, err
}

func (e *engine) moveNode(node, p object, space string) error {
	keys := []string{"corner", "ctrl1", "ctrl2"}
	raw := make([]point, 3)
	for i, k := range keys {
		v, err := pair(node[k])
		if err != nil {
			return err
		}
		raw[i] = v
	}
	pts, err := e.coords(raw, "raw", space)
	if err != nil {
		return err
	}
	delta := point{}
	if p["dx"] != nil || p["dy"] != nil {
		if (space != "image" && space != "pixels") || p["corner"] != nil {
			return errors.New("dx/dy require image space and cannot be combined with corner")
		}
		geo, err := e.call("geometry_get", nil)
		if err != nil {
			return err
		}
		for i, k := range []string{"dx", "dy"} {
			if p[k] == nil {
				continue
			}
			size, _ := geo[[]string{"width", "height"}[i]].(float64)
			num, ok := p[k].(float64)
			if !ok || size <= 0 {
				return fmt.Errorf("invalid %s or image size", k)
			}
			if space == "pixels" {
				size = 1
			}
			delta[i] = num / size
		}
	} else if v, ok := p["corner"]; ok {
		dest, err := pair(v)
		if err != nil {
			return err
		}
		delta = point{dest[0] - pts[0][0], dest[1] - pts[0][1]}
	}
	// Translate both handles with the anchor, then override only explicit handles.
	before := slices.Clone(pts)
	for i, k := range keys {
		pts[i][0] += delta[0]
		pts[i][1] += delta[1]
		if v, ok := p[k]; ok {
			pts[i], err = pair(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
		}
	}
	if slices.Equal(pts, before) {
		return nil
	}
	mapped, err := e.coords(pts, space, "raw")
	if err != nil {
		return err
	}
	for i, k := range keys {
		if pts[i] != before[i] {
			node[k] = mapped[i]
		}
	}
	node["smooth"] = false
	return nil
}

// Object prompts use the same transforms as paths and brush nodes. They
// remain editable after a crop and through a worker restart.
func (e *engine) prompts(input []any, from, to string) error {
	pts := make([]point, len(input))
	for i, item := range input {
		p, ok := item.(object)
		if !ok {
			return fmt.Errorf("point %d needs x and y", i)
		}
		if err := checkKeys(p, "x y include"); err != nil {
			return err
		}
		if v, exists := p["include"]; exists {
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("point %d include must be boolean", i)
			}
		}
		pt, err := pair([]any{p["x"], p["y"]})
		if err != nil {
			return fmt.Errorf("point %d: %w", i, err)
		}
		pts[i] = pt
	}
	q, err := e.coords(pts, from, to)
	if err != nil {
		return err
	}
	for i, item := range input {
		p := item.(object)
		p["x"], p["y"] = q[i][0], q[i][1]
	}
	return nil
}

func (e *engine) traceOptions(p object, ai bool) error {
	for _, r := range []struct {
		key      string
		min, max float64
		integer  bool
	}{
		{"cleanup", 0, 100, true}, {"smoothing", 0, 1.3, false}, {"feather", .0005, 1, false}, {"passes", 1, 3, true},
		{"iterations", 1, 10, true}, {"sigma_color", 1, 50, false}, {"weight", .5, 30, false}, {"render_size", 1024, 6144, true}, {"formid", 1, 2147483647, true},
	} {
		if v, ok := p[r.key]; ok {
			n, ok := v.(float64)
			if !ok || n < r.min || n > r.max || (r.integer && n != math.Round(n)) {
				return fmt.Errorf("%s must be in %g..%g", r.key, r.min, r.max)
			}
		}
	}
	if !ai {
		return nil
	}
	for _, k := range []string{"append", "refresh", "boundary", "vectorize", "inverted"} {
		if v, exists := p[k]; exists {
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("%s must be boolean", k)
			}
		}
	}
	if p["formid"] != nil && (p["key"] != nil || p["combine"] != nil || p["inverted"] != nil) {
		return errors.New("use mask_set for membership options on existing objects")
	}
	if p["vectorize"] != true && (p["cleanup"] != nil || p["smoothing"] != nil || p["feather"] != nil) {
		return errors.New("cleanup, smoothing and feather require vectorize=true. For pixel objects use mask_set refine")
	}
	if p["boundary"] != true && (p["iterations"] != nil || p["sigma_color"] != nil || p["weight"] != nil) {
		return errors.New("boundary refinement settings require boundary=true")
	}
	space := "image"
	if s, ok := p["space"]; ok {
		if s != "image" && s != "pixels" && s != "raw" && s != "rawpixels" {
			return errors.New("choose image, pixels, raw or rawpixels")
		}
		space = s.(string)
		delete(p, "space")
	}
	input, ok := p["points"].([]any)
	if !ok || len(input) > 2048 || (len(input) == 0 && p["append"] != true) {
		return errors.New("supply points as an array of up to 2048 {x,y,include} prompts")
	}
	return e.prompts(input, space, "image")
}
