package main

import (
	"errors"
	"fmt"
	"slices"
)

func (e *engine) warpNode(p object) (object, error) {
	args := object{}
	for _, key := range []string{"space", "instance"} {
		if v, ok := p[key]; ok {
			args[key] = v
		}
	}
	state, err := e.call("liquify_get", args)
	if err != nil {
		return nil, err
	}
	nodes, _ := state["nodes"].([]any)
	idx := slices.IndexFunc(nodes, func(n any) bool { return n.(object)["id"] == p["id"] })
	mode, _ := p["edit"].(string)
	values, _ := p["values"].(object)
	if mode != "append" && idx < 0 {
		return nil, errors.New("use an id from liquify_get")
	}
	switch mode {
	case "delete":
		if values != nil || p["dx"] != nil || p["dy"] != nil {
			return nil, errors.New("delete takes only id")
		}
		if nodes[idx].(object)["segment"] == "move" && idx+1 < len(nodes) {
			next := nodes[idx+1].(object)
			next["segment"] = "move"
			delete(next, "ctrl1")
			delete(next, "ctrl2")
		}
		nodes = slices.Delete(nodes, idx, idx+1)
	case "insert", "append":
		if len(values) == 0 || values["id"] != nil || p["dx"] != nil || p["dy"] != nil {
			return nil, errors.New("supply a new node in values without an id or offsets")
		}
		if mode == "append" {
			idx = len(nodes) - 1
		}
		nodes = slices.Insert(nodes, idx+1, any(values))
	case "", "set":
		if len(values) == 0 && p["dx"] == nil && p["dy"] == nil {
			return nil, errors.New("supply values or dx/dy")
		}
		if values["id"] != nil {
			return nil, errors.New("ids are managed by darktable")
		}
		v := nodes[idx].(object)
		for j, key := range []string{"dx", "dy"} {
			if p[key] == nil {
				continue
			}
			delta, ok := p[key].(float64)
			if !ok || values["center"] != nil {
				return nil, fmt.Errorf("%s requires a number without center", key)
			}
			shift := func(obj object, name string) {
				if ab, ok := obj[name].([]any); ok {
					ab[j] = ab[j].(float64) + delta
				}
			}
			for _, k := range []string{"center", "strength", "radius", "ctrl2"} {
				shift(v, k)
			}
			if idx+1 < len(nodes) {
				shift(nodes[idx+1].(object), "ctrl1")
			}
		}
		for k, val := range values {
			v[k] = val
		}
		if v["segment"] != "curve" && values["ctrl1"] == nil && values["ctrl2"] == nil {
			delete(v, "ctrl1")
			delete(v, "ctrl2")
		}
	default:
		return nil, errors.New("edit must be set, delete, insert or append")
	}
	args["nodes"] = nodes
	return e.call("liquify_set", args)
}
