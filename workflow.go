package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
)

// Don't allow omitted or misspelled target lists to fall through to a
// worker's current photo. These operations can replace persistent edits.
func checkTargets(r request) error {
	p := r.args
	switch r.action {
	case "history_paste", "image_remove", "style_apply", "group", "set_metadata", "set_location", "set_tags":
		ids, ok := p["imgids"].([]any)
		if !ok || len(ids) == 0 {
			return errors.New("supply imgids as an array of image IDs")
		}
		for _, id := range ids {
			if !whole(id, 1) || whole(id, videoIDBase) {
				return fmt.Errorf("invalid image ID %v", id)
			}
		}
	}
	if r.action == "history_paste" && whole(p["from"], videoIDBase) {
		return errors.New("use video_grade from=... to copy a video grade")
	}
	if r.action == "history_paste" || r.action == "style_create" {
		if modules, ok := p["modules"]; ok {
			list, ok := modules.([]any)
			if !ok || len(list) == 0 {
				return errors.New("modules must be a non-empty list of names or {operation,instance}")
			}
			for _, v := range list {
				if m, ok := v.(object); ok {
					if err := checkKeys(m, "operation instance"); err != nil {
						return err
					}
					if err := checkReference(m); err != nil {
						return err
					}
					v = m["operation"]
				}
				if name, ok := v.(string); !ok || name == "" {
					return errors.New("each module needs an operation name")
				}
			}
		}
	}
	return nil
}

func (w workspace) variants(e *engine, p object) (object, error) {
	variants, ok := p["variants"].([]any)
	if !ok || len(variants) < 1 || len(variants) > 12 {
		return nil, errors.New("supply 1 to 12 variants")
	}
	for i, item := range variants {
		v, ok := item.(object)
		if !ok || checkKeys(v, "label path steps") != nil || v["path"] == nil {
			return nil, fmt.Errorf("variant %d requires {label,path,steps}", i)
		}
		steps, ok := v["steps"].([]any)
		if !ok && v["steps"] != nil {
			return nil, fmt.Errorf("variant %d needs a list of steps", i)
		}
		for j, x := range steps {
			step, _ := x.(object)
			method, _ := step["method"].(string)
			args, ok := step["params"].(object)
			if !ok || checkKeys(step, "method params") != nil || !slices.Contains([]string{"module_set", "module_enable", "preset_apply", "blend_set", "curve_set", "geometry_set"}, method) {
				return nil, fmt.Errorf("invalid variant %d step %d, use {method,params} with a supported edit", i, j)
			}
			if method != "geometry_set" {
				if err := checkReference(args); err != nil {
					return nil, fmt.Errorf("variant %d step %d: %w", i, j, err)
				}
			}
			if err := checkArgs(method, args); err != nil {
				return nil, fmt.Errorf("variant %d step %d: %w", i, j, err)
			}
			if err := checkKeys(args, methods[method].keys); err != nil {
				return nil, fmt.Errorf("variant %d step %d: %w", i, j, err)
			}
		}
	}
	results := make([]object, 0, len(variants))
	for _, item := range variants {
		v := item.(object)
		data, err := writeNew(v, []string{".jpg", ".jpeg"}, func(file string) (object, error) {
			steps, _ := v["steps"].([]any)
			for j, item := range steps {
				step := item.(object)
				if step["method"] == "module_set" {
					staged, err := w.prepareModule(step["params"].(object), e)
					if err != nil {
						return nil, fmt.Errorf("step %d: %w", j, err)
					}
					if staged != "" {
						defer os.Remove(staged)
					}
				}
			}
			q, x := maps.Clone(p), maps.Clone(v)
			x["path"] = file
			q["variants"] = []object{x}
			res, err := e.call("render_variants", q)
			if err != nil {
				return nil, err
			}
			rows, _ := res["variants"].([]any)
			if len(rows) != 1 {
				return nil, errors.New("engine returned no variant")
			}
			row, _ := rows[0].(object)
			if msg, ok := row["error"].(string); ok {
				return nil, errors.New(msg)
			}
			if row == nil {
				return nil, errors.New("invalid variant result")
			}
			return row, nil
		})
		if err != nil {
			data = object{"label": v["label"], "error": err.Error()}
		}
		results = append(results, data)
	}
	return object{"variants": results}, nil
}
