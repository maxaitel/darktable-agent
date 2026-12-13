package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

func digestFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// Darktable stores LUT paths relative to a root and watermark filenames
// relative to its two template directories. Keep external inputs unchanged.
func (w workspace) stageAsset(path, dir string, extensions []string) (name, created string, err error) {
	q := object{"path": path}
	if err = inputPath(q, "path", extensions...); err != nil {
		return
	}
	src := q["path"].(string)
	digest, err := digestFile(src)
	if err != nil {
		return
	}
	dir = w.path("config/" + dir)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return
	}
	ext := filepath.Ext(src)
	base := strings.TrimSuffix(filepath.Base(src), ext)
	if len(base) > 170 {
		base = digest
	}
	for _, suffix := range []string{"", "-" + digest[:16]} {
		name = base + suffix + strings.ToLower(ext)
		target := filepath.Join(dir, name)
		if old, check := digestFile(target); check == nil {
			if old == digest {
				return name, "", nil
			}
			continue
		} else if !os.IsNotExist(check) {
			return "", "", check
		}
		_, err = writeNew(object{"path": target}, extensions, func(f string) (object, error) { return object{}, copyFileTo(src, f) })
		if err != nil {
			return "", "", err
		}
		return name, target, nil
	}
	return "", "", errors.New("conflicting asset names")
}

func (w workspace) assetList(r request, e *engine) (object, error) {
	if _, ok := r.args["path"]; ok {
		if r.args["operation"] != "lut3d" {
			return nil, errors.New("path inspects a .gmz LUT collection")
		}
		if err := inputPath(r.args, "path", ".gmz"); err != nil {
			return nil, err
		}
	}
	data, err := e.call(r.action, r.args)
	if err != nil {
		return nil, err
	}
	if len(r.args) == 0 {
		assets, _ := data["resources"].([]any)
		for _, a := range assets {
			item, _ := a.(object)
			if path, ok := item["path"].(string); ok {
				if hash, err := digestFile(path); err == nil {
					item["sha256"] = hash
				}
			}
		}
		return data, nil
	}
	op := r.args["operation"]
	var dirs []string
	var allowed []string
	switch op {
	case "watermark":
		root, _ := data["data_dir"].(string)
		dirs = []string{w.path("config/watermarks"), filepath.Join(root, "watermarks")}
		allowed = []string{".svg", ".png"}
	case "lut3d":
		dirs = []string{w.path("config/luts")}
		allowed = []string{".cube", ".3dl", ".png", ".gmz"}
	default:
		return data, nil
	}
	delete(data, "data_dir")
	seen := map[string]bool{}
	names := []string{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, f := range entries {
			if f.Type().IsRegular() && !seen[f.Name()] && slices.Contains(allowed, strings.ToLower(filepath.Ext(f.Name()))) {
				names = append(names, f.Name())
				seen[f.Name()] = true
			}
		}
	}
	sort.Strings(names)
	data["available"] = names
	data["folders"] = dirs
	if path, ok := data["asset"].(string); ok {
		if hash, err := digestFile(path); err == nil {
			data["sha256"] = hash
		}
	}
	return data, nil
}

// Use the same conversions and private asset paths for saved edits and comparisons.
// A nonempty return path is a new asset that can be discarded if the edit fails.
func (w workspace) prepareModule(p object, e *engine) (string, error) {
	values, _ := p["values"].(object)
	op, _ := p["operation"].(string)
	for key := range values {
		name, _, _ := strings.Cut(key, "[")
		if scale, ok := sliders[op+"."+name]; ok {
			v, err := scale.parse(values[key])
			if err != nil {
				return "", fmt.Errorf("%s: %w", key, err)
			}
			values[key] = v
		}
		if owner := derivedBy(op, name); owner != "" {
			return "", fmt.Errorf("%s is calculated by darktable. Use %s", key, owner)
		}
	}
	var staged string
	switch p["operation"] {
	case "bilat":
		mode := values["mode"]
		for _, key := range []string{"sigma_r", "sigma_s"} {
			v, ok := values[key]
			if !ok {
				continue
			}
			if mode == nil {
				data, err := e.call("module_get", moduleRef(p))
				if err != nil {
					return "", err
				}
				current, _ := moduleControls(op, data)
				mode = current["mode"]
			}
			scale, label, lo, hi := contrastSlider(mode, key)
			value, err := scale.parse(v)
			if err != nil {
				return "", fmt.Errorf("%s (%s): %w", key, label, err)
			}
			x, ok := value.(float64)
			if !ok || x < float64(lo) || x > float64(hi) {
				return "", fmt.Errorf("%s (%s) must be in %d..%d in this mode", key, label, lo, hi)
			}
			values[key] = x
		}
	case "agx":
		if ev, ok := values["curve_pivot_x"].(string); ok {
			data, err := e.call("module_get", moduleRef(p))
			if err != nil {
				return "", err
			}
			current, _ := moduleControls(op, data)
			for _, key := range []string{"range_black_relative_ev", "range_white_relative_ev"} {
				if v, ok := values[key].(float64); ok {
					current[key] = v
				}
			}
			scale := pivotScale(current)
			if !(scale.factor > 0) {
				return "", errors.New("white EV must be above black EV")
			}
			values["curve_pivot_x"], err = scale.parse(ev)
			if err != nil {
				return "", err
			}
		}
	case "negadoctor":
		if ev, ok := values["exposure"].(string); ok {
			if values["print_ev"] != nil {
				return "", errors.New("supply exposure or print_ev once")
			}
			value, err := (slider{"EV", "EV", 1, 0}).parse(ev)
			if err != nil {
				return "", err
			}
			delete(values, "exposure")
			values["print_ev"] = value
		}
		if ev, present := values["print_ev"]; present {
			x, ok := ev.(float64)
			if !ok || x < -1 || x > 1 || values["exposure"] != nil {
				return "", errors.New("choose print_ev in -1..1 or linear exposure")
			}
			values["exposure"] = math.Exp2(x)
			delete(values, "print_ev")
		}
	case "colorout", "colorin":
		dir := "out"
		if p["operation"] == "colorin" {
			dir = "in"
			if err := w.stageProfile(values, "filename_work", "out"); err != nil {
				return "", err
			}
		}
		if err := w.stageProfile(values, "filename", dir); err != nil {
			return "", err
		}
	case "watermark", "lut3d":
		key, dir, exts := "filename", "watermarks", []string{".svg", ".png"}
		if p["operation"] == "lut3d" {
			key, dir, exts = "filepath", "luts", []string{".cube", ".3dl", ".png", ".gmz"}
		}
		if s, ok := values[key].(string); ok && strings.Contains(s, "/") {
			name, file, err := w.stageAsset(s, dir, exts)
			if err != nil {
				return "", err
			}
			values[key], staged = name, file
		}
	case "overlay":
		if name, ok := values["filename"]; ok {
			path, _ := name.(string)
			if path == "" || values["imgid"] != nil {
				return "", errors.New("choose one overlay filename or imgid")
			}
			id, err := e.importOne(path)
			if err != nil {
				return "", err
			}
			values["imgid"] = id
			delete(values, "filename")
		}
	case "borders":
		for _, key := range []string{"aspect", "pos_h", "pos_v"} {
			if s, ok := values[key].(string); ok {
				if key == "aspect" && (s == "constant" || s == "image") {
					values[key] = map[string]int{"constant": -1, "image": 0}[s]
					continue
				}
				a, b, found := strings.Cut(strings.ReplaceAll(s, ":", "/"), "/")
				n, errN := strconv.ParseFloat(a, 64)
				d, errD := strconv.ParseFloat(b, 64)
				if !found || errN != nil || errD != nil || n < 0 || d <= 0 || math.IsNaN(n/d) || math.IsInf(n/d, 0) {
					return "", fmt.Errorf("use a fraction like 3/2 for %s", key)
				}
				values[key] = n / d
			}
		}
	}
	return staged, nil
}

func (w workspace) moduleSet(r request, e *engine) (object, error) {
	p := r.args
	values, _ := p["values"].(object)
	op, _ := p["operation"].(string)
	staged, err := w.prepareModule(p, e)
	if err != nil {
		return nil, err
	}
	res, err := e.call(r.action, p)
	if err != nil {
		if staged != "" {
			os.Remove(staged)
		}
		return nil, err
	}
	// Use the state after native coupled controls have run. A successful
	// write can be stored for another mode without affecting this frame.
	if current, err := e.call("module_get", moduleRef(p)); err == nil {
		_, dormant := moduleControls(op, current)
		hints := object{}
		for key := range values {
			name, _, _ := strings.Cut(key, "[")
			if hint := dormant[name]; hint != nil {
				hints[key] = hint
			}
		}
		if len(hints) > 0 {
			res["active_when"] = hints
		}
		if current["warning"] != nil {
			res["warning"] = current["warning"]
		}
	}
	if path, ok := res["asset"].(string); ok {
		if hash, err := digestFile(path); err == nil {
			res["sha256"] = hash
		}
	}
	return res, nil
}

// Stage an ICC in the same private color/in or color/out tree that
// darktable scans on startup. Matrix compatibility is checked natively.
func (w workspace) stageProfile(p object, key, dir string) error {
	path, ok := p[key].(string)
	if !ok || !strings.Contains(path, "/") {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	var h [128]byte
	_, err = io.ReadFull(f, h[:])
	f.Close()
	if err != nil || string(h[36:40]) != "acsp" {
		return fmt.Errorf("invalid ICC header in %s", path)
	}
	name, _, err := w.stageAsset(path, "color/"+dir, []string{".icc", ".icm"})
	if err == nil {
		p[key] = name
	}
	return err
}
