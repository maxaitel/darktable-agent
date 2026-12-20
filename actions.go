package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type request struct {
	action string
	id     int
	args   object
	mcp    bool
}
type result struct {
	data  object
	image []byte
}

func (w workspace) run(parent context.Context, r request) (result, error) {
	timeout := 4 * time.Minute
	// Even a small high-quality export can convolve the whole sensor frame
	// before resizing. A shorter caller deadline still takes precedence.
	switch r.action {
	case "export", "preview", "render_variants", "mask_render", "pixels", "scope", "sample",
		"models", "mask_ai", "restore":
		timeout = 30 * time.Minute
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	m, ok := methods[r.action]
	admin := r.action == "stop" || r.action == "gui"
	if !ok && (!admin || r.mcp) {
		return result{}, fmt.Errorf("unknown action %q. See help", r.action)
	}
	if r.args == nil {
		r.args = object{}
	}
	if (r.action == "reset" || r.action == "history_compress") && r.id < 1 {
		return result{}, fmt.Errorf("%s discards saved history. Specify the target explicitly with --id or MCP imgid", r.action)
	}
	if !whole(r.id, 0) {
		return result{}, errors.New("invalid image ID")
	}
	if err := checkArgs(r.action, r.args); err != nil {
		return result{}, err
	}
	if err := checkTargets(r); err != nil {
		return result{}, err
	}
	if m.scope == catalog && r.id != 0 {
		return result{}, errors.New("catalog actions take their own arguments, omit --id")
	}
	allowed := strings.Fields(m.keys)
	for k := range r.args {
		if !slices.Contains(allowed, k) {
			return result{}, fmt.Errorf("unknown %s argument %q. Options: %s", r.action, k, m.keys)
		}
	}
	if strings.HasPrefix(r.action, "retouch_") && slices.Contains(allowed, "operation") {
		if _, ok := r.args["operation"]; !ok {
			r.args["operation"] = "retouch"
		}
	}
	if slices.Contains(allowed, "operation") && !(r.action == "asset_list" && len(r.args) == 0) {
		if err := checkReference(r.args); err != nil {
			return result{}, err
		}
	}
	if m.scope != catalog && r.mcp && r.id < 1 {
		return result{}, errors.New("supply imgid from dt_open")
	}
	lock, err := w.lock(ctx)
	if err != nil {
		return result{}, err
	}
	defer func() {
		if lock != nil {
			lock.Close()
		}
	}()
	if m.scope != catalog && r.id == 0 {
		r.id, err = w.selected()
		if err != nil {
			return result{}, err
		}
	}
	if path, _ := r.args["path"].(string); r.action == "open" && videoPath(path) {
		return w.openVideo(ctx, r)
	}
	if r.id >= videoIDBase {
		clip, err := w.readVideo(r.id)
		if err != nil {
			return result{}, fmt.Errorf("open the clip first: %w", err)
		}
		if r.action != "preview" && r.action != "export" {
			return w.editVideo(clip, r)
		}
		// A long encode should not block edits on this or another file.
		lock.Close()
		lock = nil
		if r.action == "preview" {
			return w.videoPreview(ctx, clip, r)
		}
		return w.videoExport(parent, clip, r.args)
	}
	if m.scope == videoOnly {
		return result{}, errors.New("use a video imgid from open")
	}
	if r.action == "preview" || r.action == "export" {
		for _, key := range strings.Fields(videoPreviewKeys + " audio") {
			if _, ok := r.args[key]; ok {
				return result{}, fmt.Errorf("%s only applies to video", key)
			}
		}
	}
	if admin {
		if err := w.stopWorker(ctx); err != nil {
			return result{}, err
		}
		vw := w.lutWorkspace()
		if _, err := os.Stat(vw.dir); err == nil {
			videoLock, err := vw.lock(ctx)
			if err != nil {
				return result{}, err
			}
			err = vw.stopWorker(ctx)
			videoLock.Close()
			if err != nil {
				return result{}, err
			}
		} else if !os.IsNotExist(err) {
			return result{}, err
		}
		if r.action == "gui" {
			bin, err := engineBinary()
			if err != nil {
				return result{}, err
			}
			if err := w.ensureDirs(); err != nil {
				return result{}, err
			}
			gui := exec.Command(filepath.Join(filepath.Dir(bin), "darktable"), append(w.core(), "--conf", "ui/show_welcome_screen=false")...)
			gui.Stderr = os.Stderr
			gui.Env = w.environment()
			if err = gui.Run(); err != nil {
				return result{}, err
			}
		}
		return result{data: object{"stopped": true}}, nil
	}
	e, err := w.connect(ctx, true)
	if err != nil {
		return result{}, err
	}
	defer e.conn.Close()
	stop := context.AfterFunc(ctx, func() { e.conn.Close() })
	defer stop()
	if r.action == "models" {
		for k, v := range r.args {
			if k == "remote" {
				if _, ok := v.(bool); !ok {
					return result{}, errors.New("remote must be boolean")
				}
			} else if name, ok := v.(string); !ok || name == "" {
				return result{}, fmt.Errorf("%s must be a nonempty string", k)
			}
		}
		if _, ok := r.args["path"]; ok {
			if err := inputPath(r.args, "path", ".dtmodel"); err != nil {
				return result{}, err
			}
		}
	}
	if r.action == "style_export" || r.action == "style_import" {
		data, err := e.styleExchange(r)
		return result{data: data}, err
	}
	if r.action == "import" {
		imported, err := e.importFiles(r.args)
		return result{data: imported}, err
	}
	if r.action == "open" {
		path, _ := r.args["path"].(string)
		if path == "" {
			return result{}, errors.New("open needs a photo or video path")
		}
		r.id, err = e.importOne(path)
		if err != nil {
			return result{}, err
		}
	} else if m.scope == catalog {
		if v, ok := r.args["rating"].(float64); ok {
			r.args["rating"] = fmt.Sprint(v)
		}
		data, err := e.call(r.action, r.args)
		if err == nil && r.action == "image_remove" {
			removed, _ := data["removed"].([]any)
			for _, v := range removed {
				if id, ok := v.(float64); ok && id > 0 {
					if x := os.Remove(w.dataPath(int(id))); x != nil && !os.IsNotExist(x) {
						data["warning"] = x.Error()
					}
				}
			}
		}
		return result{data: data}, err
	}
	session, err := e.call("session_open", object{"imgid": r.id})
	if err != nil {
		return result{}, err
	}
	if r.action == "open" {
		if !r.mcp {
			err = os.WriteFile(w.path("current"), []byte(strconv.Itoa(r.id)+"\n"), 0600)
		}
		geo, geoErr := e.call("geometry_get", nil)
		if geoErr != nil {
			return result{}, geoErr
		}
		session["render_width"], session["render_height"] = geo["width"], geo["height"]
		return result{data: session}, err
	}
	if r.action == "restore" {
		return w.restore(r, e)
	}
	if diagnostic, ok := r.args["diagnostic"].(object); ok {
		if err := w.stageProfile(diagnostic, "profile", "out"); err != nil {
			return result{}, err
		}
	}
	if proof, ok := r.args["proof"].(object); ok {
		if err := w.stageProfile(proof, "profile", "out"); err != nil {
			return result{}, err
		}
	}
	if r.action == "export" || r.action == "scope" {
		if err := w.stageProfile(r.args, "profile", "out"); err != nil {
			return result{}, err
		}
	}
	if r.action == "preview" || r.action == "export" {
		return e.render(r)
	}
	var data object
	if r.action == "module_set" {
		data, err = w.moduleSet(r, e)
	} else if r.action == "render_variants" {
		data, err = w.variants(e, r.args)
	} else if r.action == "asset_list" {
		data, err = w.assetList(r, e)
	} else if r.action == "xmp_export" || r.action == "xmp_import" {
		data, err = w.exchange(r, e)
	} else if r.action == "mask_import" || r.action == "mask_trace" || r.action == "raster_list" || r.action == "raster_export" {
		data, err = w.raster(r, e)
	} else {
		data, err = e.apply(r, session)
	}
	if err != nil {
		return result{}, err
	}
	if m.scope == edit {
		saved, err := e.call("save", nil)
		if err != nil {
			return result{}, fmt.Errorf("applied in memory, save failed. Retry save before closing: %w", err)
		}
		data["history_start"], data["history_end"] = session["history_end"], saved["history_end"]
	}
	data["imgid"] = r.id
	if r.action == "xmp_import" {
		data["source_imgid"], data["imgid"] = r.id, data["copy"]
		delete(data, "copy")
	}
	if r.action == "image_duplicate" {
		image, _ := data["image"].(object)
		if image["id"] == nil {
			return result{}, errors.New("engine returned no image ID for duplicate")
		}
		data["source_imgid"], data["imgid"] = r.id, image["id"]
		delete(data, "saved")
	}
	return result{data: data}, nil
}

func (e *engine) apply(r request, session object) (object, error) {
	p := r.args
	switch r.action {
	case "retouch_list", "retouch_add", "retouch_set":
		return e.retouch(r)
	case "module_get":
		return e.moduleGet(p)
	case "module_action":
		return e.operation(p)
	case "liquify_node":
		return e.warpNode(p)
	case "mask_transform":
		return e.transformMask(p)
	case "scope", "pixels":
		if p["path"] != nil {
			return e.writeAction(r, ".pfm")
		}
	case "mask_render":
		if p["path"] != nil {
			return e.writeAction(r, ".png")
		}
	case "mask_ai":
		if err := e.traceOptions(p, true); err != nil {
			return nil, err
		}
	case "mask_add", "mask_set", "mask_node", "mask_list":
		space := "image"
		if v, ok := p["space"]; ok {
			if v != "image" && v != "raw" && v != "pixels" {
				return nil, errors.New("space must be image, pixels or raw")
			}
			space = v.(string)
			delete(p, "space")
		}
		if r.action == "mask_list" {
			res, err := e.call("mask_list", p)
			if err != nil {
				return nil, err
			}
			if space == "image" {
				if err = e.transformShape(object{"members": res["shapes"]}, "raw", "image"); err != nil {
					return nil, err
				}
			}
			if space == "pixels" {
				f, err := e.rawFrame()
				if err != nil {
					return nil, err
				}
				if err = e.pixelShape(object{"members": res["shapes"]}, f, false); err != nil {
					return nil, err
				}
			}
			res["space"] = space
			return res, nil
		}
		if r.action == "mask_node" {
			return e.node(p, space)
		}
		if p["shape"] != nil || r.action == "mask_add" {
			s, ok := p["shape"].(object)
			if !ok {
				return nil, errors.New("shape must be an object")
			}
			if err := e.checkShape(p, s, r.action == "mask_add", space); err != nil {
				return nil, err
			}

		}
	case "undo", "redo":
		end, _ := session["history_end"].(float64)
		count, _ := session["history_items"].(float64)
		if r.action == "undo" {
			end--
		} else {
			end++
		}
		if end < 0 || end > count {
			return nil, fmt.Errorf("nothing to %s", r.action)
		}
		return e.call("history_end", object{"end": end})
	case "image_info", "image_metadata", "image_duplicate", "set_label", "set_rating", "style_create":
		p["imgid"] = r.id
	}
	return e.call(r.action, p)
}

// Render into a private directory on the destination volume. Linking the final
// name publishes a complete image and never replaces an existing file.
func (e *engine) render(r request) (result, error) {
	p := r.args
	export := r.action == "export"
	path, _ := p["path"].(string)
	inline := r.mcp && !export
	if inline && path != "" {
		return result{}, errors.New("MCP previews are returned inline. Omit path")
	}
	parent := os.TempDir()
	ext := "jpg"
	if path != "" {
		var err error
		path, err = filepath.Abs(path)
		if err != nil {
			return result{}, err
		}
		if _, err = os.Lstat(path); err == nil {
			return result{}, fmt.Errorf("output exists: %s. Choose a new name", path)
		} else if !os.IsNotExist(err) {
			return result{}, err
		}
		parent = filepath.Dir(path)
		ext = strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
		if !export && ext != "jpg" && ext != "jpeg" {
			return result{}, errors.New("preview expects .jpg. Use export for other formats")
		}
		if ext == "" {
			return result{}, errors.New("export needs a filename extension")
		}
	} else if !inline {
		return result{}, errors.New("output path required")
	}
	tmp, err := os.MkdirTemp(parent, ".dt-")
	if err != nil {
		return result{}, err
	}
	defer os.RemoveAll(tmp)
	file := filepath.Join(tmp, "photo.jpg")
	name := "render"
	if r.action == "restore" {
		name, p["path"] = "restore", file
	} else if export {
		name = "export"
		p["path"], p["format"], p["on_conflict"] = filepath.Join(tmp, "photo"), ext, "skip"
		if strings.Contains(tmp, "$(") {
			return result{}, errors.New("choose an output directory without darktable variables")
		}
	} else {
		p["path"] = file
		for _, k := range []string{"width", "height"} {
			if p[k] == nil {
				p[k] = 1200
				continue
			}
			n, ok := p[k].(float64)
			if !ok || n < 1 || n > 8192 {
				return result{}, fmt.Errorf("preview %s must be 1..8192", k)
			}
		}
	}
	res, err := e.call(name, p)
	if err != nil {
		return result{}, err
	}
	if export {
		file, _ = res["file"].(string)
		if filepath.Dir(file) != tmp {
			return result{}, fmt.Errorf("unexpected export path %q", file)
		}
	}
	res["imgid"] = r.id
	if inline {
		b, err := os.ReadFile(file)
		return result{data: res, image: b}, err
	}
	if err = os.Link(file, path); err != nil {
		return result{}, err
	}
	// The engine's "saved" describes a history flush, not image output.
	delete(res, "saved")
	delete(res, "skipped")
	res["file"] = path
	res["written"] = true
	return result{data: res}, nil
}

// Publish an engine-generated file with the same no-overwrite guarantee
// as export. Use the destination volume so the final link is atomic.
func (e *engine) writeAction(r request, extensions ...string) (object, error) {
	return writeNew(r.args, extensions, func(file string) (object, error) {
		r.args["path"] = file
		return e.call(r.action, r.args)
	})
}

func writeNew(p object, extensions []string, write func(string) (object, error)) (object, error) {
	path, _ := p["path"].(string)
	if path == "" {
		return nil, errors.New("output path required")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(path))
	if !slices.Contains(extensions, ext) {
		return nil, fmt.Errorf("expected %s", strings.Join(extensions, " or "))
	}
	if _, err := os.Lstat(path); err == nil {
		return nil, fmt.Errorf("output exists: %s", path)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(path), ".dt-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	file := filepath.Join(tmp, "result"+ext)
	data, err := write(file)
	if err != nil {
		return nil, err
	}
	if err = os.Link(file, path); err != nil {
		return nil, err
	}
	data["file"], data["written"] = path, true
	delete(data, "path")
	return data, nil
}
