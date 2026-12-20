package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Keep the existing numeric MCP handle and CLI selection. Video handles are
// local to DT_HOME and must never be sent to the photo worker.
const videoIDBase = 1 << 30
const videoInputs = "rec709 clog3 clog3_cinema clog3_2020 hlg pq"
const videoControls = "exposure warmth tint contrast saturation vibrance shadows highlights fade shadow_hue shadow_chroma highlight_hue highlight_chroma"
const videoPreviewKeys = "time times compare original"
const videoHelp = `Video · use the imgid from open
  preview [time=seconds | times=[...]] [compare=true] [original=true] [history_end=N]
  video_grade input ` + videoControls + ` from clear
  export path   .mov ProRes 422, .mp4 H.264, .cube 65³ LUT including input conversion
  video_status job [cancel=true]   MCP only, for a pending export
  image_info | history_list | undo | redo | history_end end=N
One global grade per clip. Use help video_grade for units and input profiles.`

type videoGrade struct {
	Input  string             `json:"input"`
	Values map[string]float64 `json:"values,omitempty"`
}

type videoClip struct {
	ID       int       `json:"imgid"`
	Path     string    `json:"path"`
	Size     int64     `json:"bytes"`
	Modified int64     `json:"modified_ns"`
	Info     videoInfo `json:"video"`
	// Step zero is the detected camera conversion. Subsequent steps are
	// absolute snapshots so an undo, paste, or preview needs no replay.
	Steps []videoGrade `json:"steps"`
	End   int          `json:"history_end"`
}

func (w workspace) videoPath(id int) string {
	return w.path(fmt.Sprintf("data/video/%d.json", id))
}

func (w workspace) readVideo(id int) (videoClip, error) {
	var c videoClip
	b, err := os.ReadFile(w.videoPath(id))
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(b, &c); err != nil || c.ID != id || c.End < 0 || c.End >= len(c.Steps) {
		return c, fmt.Errorf("invalid video history for imgid %d", id)
	}
	return c, nil
}

func (w workspace) saveVideo(c videoClip) error {
	return writeVideoJSON(w.videoPath(c.ID), c)
}

// Both CLI processes and MCP sessions may read the same history or cache.
func writeVideoJSON(path string, data any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".clip-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(data)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (w workspace) openVideo(ctx context.Context, r request) (result, error) {
	if err := inputPath(r.args, "path"); err != nil {
		return result{}, err
	}
	path, err := filepath.EvalSymlinks(r.args["path"].(string))
	if err != nil {
		return result{}, err
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".braw", ".r3d", ".crm", ".ari":
		return result{}, errors.New("develop proprietary camera RAW to a movie such as ProRes first. dt grades decoded video")
	}
	st, err := os.Stat(path)
	if err != nil {
		return result{}, err
	}
	key := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d:%d", path, st.Size(), st.ModTime().UnixNano())))
	id := videoIDBase + int(binary.BigEndian.Uint32(key[:])%videoIDBase)
	var c videoClip
	for {
		c, err = w.readVideo(id)
		if os.IsNotExist(err) {
			info, err := probeVideo(ctx, path)
			if err != nil {
				return result{}, err
			}
			c = videoClip{ID: id, Path: path, Size: st.Size(), Modified: st.ModTime().UnixNano(), Info: info, Steps: []videoGrade{{Input: info.Profile}}}
			if err = w.saveVideo(c); err != nil {
				return result{}, err
			}
			break
		}
		if err != nil {
			return result{}, err
		}
		if c.Path == path && c.matches(st) {
			break
		}
		id = videoIDBase + (id+1)%videoIDBase
	}
	if !r.mcp {
		if err = os.WriteFile(w.path("current"), []byte(strconv.Itoa(c.ID)+"\n"), 0600); err != nil {
			return result{}, err
		}
	}
	data := c.summary()
	data["actions"] = "Preview frames, adjust with video_grade (see help), export .mov (ProRes), .mp4 or .cube (includes input conversion)."
	return result{data: data}, nil
}

func (c videoClip) matches(st os.FileInfo) bool {
	return st.Mode().IsRegular() && c.Size == st.Size() && c.Modified == st.ModTime().UnixNano()
}

func (c videoClip) checkSource() error {
	st, err := os.Stat(c.Path)
	if err != nil {
		return err
	}
	if !c.matches(st) {
		return errors.New("source video changed. Open the new file before rendering")
	}
	return nil
}

func (c videoClip) summary() object {
	return object{"imgid": c.ID, "type": "video", "filename": filepath.Base(c.Path), "video": c.Info, "grade": c.Steps[c.End], "history_end": c.End, "history_items": len(c.Steps) - 1}
}

func (w workspace) nextGrade(c videoClip, p object) (videoGrade, error) {
	g := c.Steps[c.End]
	if p["clear"] == true {
		g = c.Steps[0]
	}
	if from, ok := p["from"]; ok {
		num, isNumber := from.(float64)
		if !isNumber || !whole(num, videoIDBase) {
			return g, errors.New("from needs a video imgid")
		}
		src, err := w.readVideo(int(num))
		if err != nil {
			return g, err
		}
		// Copy the creative adjustments without overwriting the destination's
		// camera transform (a shoot may include both log and SDR sources).
		g.Values = src.Steps[src.End].Values
	}
	if input, ok := p["input"]; ok {
		name, _ := input.(string)
		if name == "auto" {
			name = c.Info.Profile
		}
		if !slices.Contains(strings.Fields(videoInputs), name) {
			return g, errors.New("input must be auto or one of " + videoInputs)
		}
		g.Input = name
	}
	values := map[string]float64{}
	maps.Copy(values, g.Values)
	for _, key := range strings.Fields(videoControls) {
		raw, ok := p[key]
		if !ok {
			continue
		}
		lo, hi := -100., 100.
		switch key {
		case "exposure":
			lo, hi = -6, 6
		case "fade", "shadow_chroma", "highlight_chroma":
			lo = 0
		case "shadow_hue", "highlight_hue":
			lo, hi = 0, 360
		}
		v, ok := raw.(float64)
		if !ok || math.IsNaN(v) || v < lo || v > hi {
			return g, fmt.Errorf("%s needs a number from %g to %g", key, lo, hi)
		}
		if v == 0 {
			delete(values, key)
		} else {
			values[key] = v
		}
	}
	g.Values = values
	return g, nil
}

// Called with the workspace lock. Rendering uses an immutable copy of this
// state, and releases the catalog lock before touching either worker.
func (w workspace) editVideo(c videoClip, r request) (result, error) {
	start := c.End
	switch r.action {
	case "image_info":
		data := c.summary()
		data["path"] = c.Path
		return result{data: data}, nil
	case "history_list":
		data := c.summary()
		data["steps"] = c.Steps
		return result{data: data}, nil
	case "video_grade":
		g, err := w.nextGrade(c, r.args)
		if err != nil {
			return result{}, err
		}
		before := c.Steps[c.End]
		if before.Input != g.Input || !maps.Equal(before.Values, g.Values) {
			c.End++
			c.Steps = append(c.Steps[:c.End], g)
		}
	case "undo":
		c.End--
	case "redo":
		c.End++
	case "history_end":
		end, ok := r.args["end"].(float64)
		if !ok || !whole(end, 0) {
			return result{}, errors.New("supply history end")
		}
		c.End = int(end)
	default:
		return result{}, fmt.Errorf("%s is not a clip action. Use video_grade or see help video", r.action)
	}
	if c.End < 0 || c.End >= len(c.Steps) {
		return result{}, fmt.Errorf("history end must be between 0 and %d", len(c.Steps)-1)
	}
	if c.End != start {
		if err := w.saveVideo(c); err != nil {
			return result{}, err
		}
	}
	data := object{"imgid": c.ID, "grade": c.Steps[c.End], "history_start": start, "history_end": c.End}
	return result{data: data}, nil
}
