package main

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// Positions go through the actual distortion chain. A native circle stays
// a circle in sensor space under a lens warp. For lengths use the local
// derivative at its center (or each brush/path node), never preview size.
type frame struct{ w, h float64 }
type metric struct{ x, y point }

func (e *engine) rawFrame() (frame, error) {
	data, err := e.call("coords", object{"points": []point{}, "from": "image", "to": "raw"})
	if err != nil {
		return frame{}, err
	}
	w, _ := data["raw_width"].(float64)
	h, _ := data["raw_height"].(float64)
	if !(w > 0 && h > 0) {
		return frame{}, errors.New("missing input dimensions")
	}
	return frame{w, h}, nil
}

func (e *engine) metrics(anchors []point, f frame) ([]metric, error) {
	const step = 4
	var p []point
	for _, q := range anchors {
		// Darktable stores normalized positions as floats. Evaluate both
		// directions at that exact anchor, including a newly converted one.
		x, y := float64(float32(q[0]))*f.w, float64(float32(q[1]))*f.h
		p = append(p, point{x - step, y}, point{x + step, y}, point{x, y - step}, point{x, y + step})
	}
	out, err := e.coords(p, "rawpixels", "pixels")
	if err != nil {
		return nil, err
	}
	m := make([]metric, len(anchors))
	for i := range m {
		for j := range 2 {
			m[i].x[j] = (out[4*i+1][j] - out[4*i][j]) / (2 * step)
			m[i].y[j] = (out[4*i+3][j] - out[4*i+2][j]) / (2 * step)
		}
		if math.Abs(m[i].det()) < 1e-10 {
			return nil, fmt.Errorf("singular geometry at point %d. Use raw space", i)
		}
	}
	return m, nil
}

func (m metric) det() float64 { return m.x[0]*m.y[1] - m.y[0]*m.x[1] }
func (m metric) inverse() metric {
	d := m.det()
	return metric{x: point{m.y[1] / d, -m.x[1] / d}, y: point{-m.y[0] / d, m.x[0] / d}}
}

func (m metric) axis(degrees float64) (float64, float64) {
	s, c := math.Sincos(degrees * math.Pi / 180)
	x, y := c*m.x[0]+s*m.y[0], c*m.x[1]+s*m.y[1]
	return math.Atan2(y, x) * 180 / math.Pi, math.Hypot(x, y)
}

func multiply(s object, key string, k float64) {
	if v, ok := s[key].(float64); ok {
		s[key] = v * k
	}
}
func (f frame) length(m metric, toRaw bool) float64 {
	d := math.Sqrt(math.Abs(m.det()))
	if toRaw {
		return 1 / (d * math.Min(f.w, f.h))
	}
	return d * math.Min(f.w, f.h)
}
func (e *engine) sizes(s object, f frame, toRaw bool) error {
	if children, ok := s["members"].([]any); ok {
		for _, v := range children {
			child, _ := v.(object)
			if err := e.sizes(child, f, toRaw); err != nil {
				return err
			}
		}
		return nil
	}
	var anchors []point
	nodes, _ := s["points"].([]any)
	if s["x"] != nil && s["y"] != nil {
		a, err := pair([]any{s["x"], s["y"]})
		if err != nil {
			return err
		}
		anchors = append(anchors, a)
	}
	for _, v := range nodes {
		if n, ok := v.(object); ok {
			v = n["corner"]
		}
		a, err := pair(v)
		if err != nil {
			return err
		}
		anchors = append(anchors, a)
	}
	if len(anchors) == 0 {
		return nil
	}
	ms, err := e.metrics(anchors, f)
	if err != nil {
		return err
	}
	for i, v := range nodes {
		n, ok := v.(object)
		if toRaw && (!ok || n["border"] == nil) {
			// A single display width needs different native widths at each
			// point when the lens or perspective correction varies.
			width := "border"
			if s["width"] != nil {
				width = "width"
			}
			if w, supplied := s[width].(float64); supplied {
				if !ok {
					n = object{"corner": v}
					nodes[i] = n
				}
				n["border"] = point{w, w}
			}
		}
		if n["border"] != nil {
			b, err := pair(n["border"])
			if err != nil {
				return err
			}
			l := f.length(ms[i], toRaw)
			n["border"] = point{b[0] * l, b[1] * l}
		}
	}
	m := ms[0]
	factor := f.length(m, toRaw)
	for _, k := range []string{"r", "border", "width"} {
		if k == "border" && s["proportional"] == true {
			continue
		}
		multiply(s, k, factor)
	}
	if s["type"] == "ellipse" || s["type"] == "gradient" {
		angle, _ := s["rotation"].(float64)
		r, a, b, compression := ms[0].axes(angle, s["type"] == "gradient", toRaw)
		s["rotation"] = r
		d := math.Min(f.w, f.h)
		diagonal := math.Hypot(f.w, f.h)
		if toRaw {
			d = 1 / d
			diagonal = 1 / diagonal
		}
		multiply(s, "ra", a*d)
		multiply(s, "rb", b*d)
		multiply(s, "compression", compression*diagonal)
	}
	return nil
}

// A perspective warp needn't preserve right angles. Measure both ellipse
// axes along the original perpendicular directions in the sensor. For a
// gradient, the separation of two parallel lines is normal to the lines.
func (m metric) axes(angle float64, gradient, toRaw bool) (float64, float64, float64, float64) {
	if gradient {
		if toRaw && m.det() < 0 {
			angle += 180
		}
		if !toRaw {
			angle = -angle
		}
	}
	if toRaw {
		angle, _ = m.inverse().axis(angle)
	}
	view, a := m.axis(angle)
	_, b := m.axis(angle + 90)
	c := math.Abs(m.det()) / a
	if toRaw {
		view, a, b, c = angle, 1/a, 1/b, 1/c
	}
	if gradient {
		if toRaw {
			view = -view
		} else if m.det() < 0 {
			view += 180
		}
	}
	return math.Mod(view+360, 360), a, b, c
}

func geometry(s object) object {
	kind, _ := s["type"].(string)
	g := object{"type": kind}
	for _, k := range strings.Fields(shapes[kind]) {
		if v, ok := s[k]; ok {
			g[k] = v
		}
	}
	return g
}

func (e *engine) pixelShape(s object, f frame, toRaw bool) error {
	// Both directions use the same local derivative at the raw anchor.
	if toRaw {
		if err := e.transformShape(s, "pixels", "raw"); err != nil {
			return err
		}
		return e.sizes(s, f, true)
	}
	if err := e.sizes(s, f, false); err != nil {
		return err
	}
	return e.transformShape(s, "raw", "pixels")
}

func (e *engine) transformMask(p object) (object, error) {
	args := moduleRef(p)
	shape, action, err := e.shapeAt(p)
	if err != nil {
		return nil, err
	}
	f, err := e.rawFrame()
	if err != nil {
		return nil, err
	}
	scale, dx, dy, angle := 1., 0., 0., 0.
	for key, dest := range map[string]*float64{"scale": &scale, "dx": &dx, "dy": &dy, "rotate": &angle} {
		if v, has := p[key]; has {
			n, ok := v.(float64)
			if !ok {
				return nil, fmt.Errorf("%s requires a number", key)
			}
			*dest = n
		}
	}
	if !(scale > 0) || (scale == 1 && dx == 0 && dy == 0 && angle == 0) {
		return nil, errors.New("supply dx, dy, positive scale or rotate")
	}
	var pivot point
	if scale != 1 || angle != 0 {
		pivot, err = pair(p["pivot"])
		if err != nil {
			return nil, errors.New("rotation and scaling require pivot=[x,y] in rendered pixels")
		}
	}
	sn, cs := math.Sincos(angle * math.Pi / 180)
	move := func(pt point) point {
		x, y := pt[0]-pivot[0], pt[1]-pivot[1]
		return point{pivot[0] + dx + scale*(cs*x-sn*y), pivot[1] + dy + scale*(sn*x+cs*y)}
	}
	seen := map[float64]bool{}
	var forms []object
	var visit func(object) error
	visit = func(s object) error {
		if s["type"] == "group" {
			members, _ := s["members"].([]any)
			for _, v := range members {
				child, _ := v.(object)
				if err := visit(child); err != nil {
					return err
				}
			}
			return nil
		}
		if s["type"] == "raster" || s["type"] == "parametric" || s["type"] == "object" {
			return nil
		}
		key, _ := s["formid"].(float64)
		if seen[key] {
			return nil
		}
		seen[key] = true
		g := geometry(s)
		if err := e.pixelShape(g, f, false); err != nil {
			return err
		}
		if x, ok := g["x"].(float64); ok {
			y, _ := g["y"].(float64)
			q := move(point{x, y})
			g["x"], g["y"] = q[0], q[1]
		}
		if a, ok := g["rotation"].(float64); ok {
			g["rotation"] = a + angle
		}
		for _, k := range []string{"r", "ra", "rb", "border", "compression"} {
			if k == "border" && g["proportional"] == true {
				continue
			}
			multiply(g, k, scale)
		}
		nodes, _ := g["points"].([]any)
		for _, v := range nodes {
			node, _ := v.(object)
			for _, k := range []string{"corner", "ctrl1", "ctrl2", "border"} {
				u, err := pair(node[k])
				if err != nil {
					return err
				}
				if k == "border" {
					node[k] = point{u[0] * scale, u[1] * scale}
				} else {
					node[k] = move(u)
				}
			}
		}
		if err := e.pixelShape(g, f, true); err != nil {
			return err
		}
		forms = append(forms, object{"formid": key, "shape": g})
		return nil
	}
	if err := visit(shape); err != nil {
		return nil, err
	}
	if len(forms) == 0 {
		return nil, errors.New("no drawn shapes in this selection")
	}
	if action == "retouch_set" {
		args["formid"], args["shape"] = forms[0]["formid"], forms[0]["shape"]
		result, err := e.call(action, args)
		if err == nil {
			result["transformed"] = 1
		}
		return result, err
	}
	args["forms"] = forms
	return e.call("mask_batch", args)
}
