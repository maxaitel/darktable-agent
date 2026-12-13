package main

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// Restore writes a derivative. It never changes the active source or
// imports the new image over it.
func (w workspace) restore(r request, e *engine) (result, error) {
	p := r.args
	raw, up := p["task"] == "rawdenoise", p["task"] == "upscale"
	if !raw && !up && p["task"] != "denoise" {
		return result{}, errors.New("choose rawdenoise, denoise or upscale")
	}
	preview := p["preview"] != nil
	if preview && p["preview"] != "before" && p["preview"] != "after" && p["preview"] != "both" {
		return result{}, errors.New("preview must be before, after or both")
	}
	keys := "task path"
	if up {
		keys += " scale"
	} else {
		keys += " strength"
	}
	if preview {
		keys += " x y width height preview"
		if !raw {
			keys += " input_size"
		}
	} else if raw {
		keys += " mark"
	} else {
		keys += " profile bpp compression"
	}
	if !raw {
		keys += " preserve_gamut"
	}
	if err := checkKeys(p, keys); err != nil {
		return result{}, err
	}
	for _, k := range []string{"preserve_gamut", "mark"} {
		if v, ok := p[k]; ok {
			if _, ok := v.(bool); !ok {
				return result{}, fmt.Errorf("%s must be boolean", k)
			}
		}
	}
	for _, s := range []struct {
		k      string
		lo, hi float64
		whole  bool
	}{
		{"strength", 0, 100, false}, {"x", 0, 1, false}, {"y", 0, 1, false},
		{"input_size", 0, 32768, true}, {"width", 16, 2048, true}, {"height", 16, 2048, true},
	} {
		if v, ok := p[s.k]; ok {
			n, ok := v.(float64)
			if !ok || n < s.lo || n > s.hi || s.whole && n != math.Round(n) {
				return result{}, fmt.Errorf("%s must be in %g..%g", s.k, s.lo, s.hi)
			}
		}
	}
	if v, ok := p["scale"]; ok && v != float64(2) && v != float64(4) {
		return result{}, errors.New("upscale scale must be 2 or 4")
	}
	if v, ok := p["bpp"]; ok && v != float64(8) && v != float64(16) && v != float64(32) {
		return result{}, errors.New("bpp must be 8, 16 or 32")
	}
	if v, ok := p["compression"]; ok {
		choice, _ := v.(string)
		if !slices.Contains([]string{"off", "deflate", "predictor"}, choice) {
			return result{}, errors.New("choose off, deflate or predictor")
		}
	}
	if preview {
		return e.render(r)
	}
	exts := []string{".tiff", ".tif"}
	if raw {
		exts = []string{".dng"}
	} else if err := w.stageProfile(p, "profile", "out"); err != nil {
		return result{}, err
	}
	data, err := e.writeAction(r, exts...)
	if err != nil {
		return result{}, err
	}
	data["imgid"] = r.id
	return result{data: data}, nil
}
