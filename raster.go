package main

import (
	"archive/zip"
	"crypto/sha1" // darktable's .dtdata entry names use SHA-1
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func inputPath(p object, key string, extensions ...string) error {
	name, _ := p[key].(string)
	if name == "" {
		return fmt.Errorf("supply %s", key)
	}
	path, err := filepath.Abs(name)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file", key)
	}
	if len(extensions) > 0 {
		valid := false
		for _, s := range extensions {
			if strings.EqualFold(filepath.Ext(path), s) {
				valid = true
			}
		}
		if !valid {
			return fmt.Errorf("expected %s", strings.Join(extensions, " or "))
		}
	}
	p[key] = path
	return nil
}

func (w workspace) raster(r request, e *engine) (object, error) {
	p := r.args
	trace := r.action == "mask_trace"
	if trace {
		if err := e.traceOptions(p, false); err != nil {
			return nil, err
		}
	}
	if trace || r.action == "mask_import" {
		if s, ok := p["space"]; ok && s != "image" && s != "raw" && s != "preview" {
			return nil, errors.New("space must be image, preview or raw")
		}
		if p["entry"] != nil && ((p["space"] != nil && p["space"] != "raw") || p["mode"] != nil || p["alpha"] != nil) {
			return nil, errors.New("a stored mask is already grayscale in raw space")
		}
		if p["space"] != "preview" && (p["zoom"] != nil || p["center_x"] != nil || p["center_y"] != nil || p["uncropped"] == true) {
			return nil, errors.New("zoom, center_x/y and uncropped require space=preview")
		}
		if v, ok := p["mode"]; ok && (!whole(v, 1) || whole(v, 8) || p["alpha"] == "only") {
			return nil, errors.New("mode selects RGB channels 1..7 and cannot be combined with alpha=only")
		}
	}
	if (trace || r.action == "mask_import") && p["path"] != nil {
		if p["entry"] != nil {
			return nil, errors.New("use path or entry")
		}
		if err := inputPath(p, "path", ".png", ".pfm"); err != nil {
			return nil, err
		}
		path := p["path"].(string)
		if a, ok := p["alpha"]; ok && (!strings.EqualFold(filepath.Ext(path), ".png") ||
			(a != "multiply" && a != "ignore" && a != "only")) {
			return nil, errors.New("alpha must be multiply, ignore or only on a PNG")
		}
		if strings.EqualFold(filepath.Ext(path), ".png") {
			f, err := os.Open(path)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			config, err := png.DecodeConfig(f)
			if err != nil {
				return nil, err
			}
			if trace && (config.Width > 16384 || config.Height > 16384 || int64(config.Width)*int64(config.Height) > 64000000) {
				return nil, errors.New("trace a PNG up to 64 MP and 16384 per side")
			}
			if config.Width > 32768 || config.Height > 32768 || int64(config.Width)*int64(config.Height) > 256<<20 {
				return nil, errors.New("mask too large for darktable")
			}
		}
		return e.call(r.action, p)
	}
	name, _ := p["entry"].(string)
	list := r.action == "raster_list"
	if name == "" && !list {
		return nil, errors.New("supply a mask path or choose an entry from raster_list")
	}
	entries := []object{}
	z, err := zip.OpenReader(w.dataPath(r.id))
	if list && os.IsNotExist(err) {
		return object{"entries": entries}, nil
	}
	if err != nil {
		return nil, err
	}
	defer z.Close()
	for _, item := range z.File {
		if !strings.HasPrefix(item.Name, "mask-") || !strings.HasSuffix(item.Name, ".png") || (!list && item.Name != name) {
			continue
		}
		in, err := item.Open()
		if err != nil {
			return nil, err
		}
		var header [25]byte
		_, err = io.ReadFull(in, header[:])
		in.Close()
		if err != nil {
			return nil, err
		}
		info := object{"entry": item.Name, "bpp": int(header[24]), "bytes": item.UncompressedSize64}
		if list {
			in, err := item.Open()
			if err != nil {
				return nil, err
			}
			cfg, err := png.DecodeConfig(in)
			in.Close()
			if err != nil {
				return nil, err
			}
			info["width"], info["height"] = cfg.Width, cfg.Height
			entries = append(entries, info)
			continue
		}
		if trace || r.action == "mask_import" {
			p["entry_bpc"] = info["bpp"]
			return e.call(r.action, p)
		}
		// Preserve the exact original PNG payload, including bit depth.
		return writeNew(p, []string{".png"}, func(file string) (object, error) {
			src, err := item.Open()
			if err != nil {
				return nil, err
			}
			defer src.Close()
			out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return nil, err
			}
			hash := sha1.New()
			_, err = io.Copy(io.MultiWriter(out, hash), src)
			if closeErr := out.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				return nil, err
			}
			if name != fmt.Sprintf("mask-%x.png", hash.Sum(nil)) {
				return nil, errors.New("stored mask failed checksum")
			}
			return info, nil
		})
	}
	if !list {
		return nil, errors.New("entry not found on this image")
	}
	return object{"entries": entries}, nil
}
