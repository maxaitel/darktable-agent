package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// Use exactly the same input conversion and LUT interpolation for a contact
// sheet, a single frame and the final render. Filenames in the filter graph
// are constant and relative to a private per-render working directory.
func (c videoClip) colorFilter(original bool) string {
	matrix := "bt709"
	switch c.Info.Matrix {
	case "bt2020nc", "bt2020c":
		matrix = "bt2020"
	case "smpte170m", "bt470bg", "fcc", "smpte240m":
		matrix = c.Info.Matrix
	case "gbr":
		matrix = "auto"
	}
	level := "auto"
	if c.Info.Range == "pc" || c.Info.Range == "tv" {
		level = c.Info.Range
	}
	filter := "scale=in_color_matrix=" + matrix + ":in_range=" + level + ":out_range=full,format=gbrp16le"
	if !original {
		filter += ",lut3d=file=grade.cube:interp=tetrahedral,setparams=range=full:colorspace=gbr:color_primaries=bt709:color_trc=bt709"
	}
	return filter
}

func (w workspace) videoExport(ctx context.Context, c videoClip, p object) (result, error) {
	if err := checkKeys(p, "path max_width max_height quality audio"); err != nil {
		return result{}, err
	}
	data, err := writeNew(p, []string{".mp4", ".mov", ".cube"}, func(file string) (object, error) {
		ext := filepath.Ext(file)
		grade := c.Steps[c.End]
		result := object{"imgid": c.ID, "grade": grade, "history_end": c.End, "output": "Rec.709 Gamma 2.4"}
		if ext == ".cube" {
			if err := checkKeys(p, "path"); err != nil {
				return nil, err
			}
			result["size"] = cubeSize
			result["apply"] = "Apply once to the original decoded RGB, before any input transform. Includes input conversion and creative grade."
			return result, w.writeCube(ctx, grade, file)
		}
		if err := c.checkSource(); err != nil {
			return nil, err
		}
		mw, _ := p["max_width"].(float64)
		mh, _ := p["max_height"].(float64)
		width, height := videoBounds(c.Info.Width, c.Info.Height, int(mw), int(mh))
		if mw != 0 || mh != 0 {
			width -= width % 2
			height -= height % 2
		}
		if width < 2 || height < 2 || width%2 != 0 || height%2 != 0 {
			return nil, errors.New("video output needs even dimensions. Set max_width or max_height")
		}
		audio := []string{"-c:a", "copy"}
		if mode, ok := p["audio"]; ok && mode != "copy" {
			if mode != "aac" {
				return nil, errors.New("use audio=copy (default) or aac")
			}
			audio = []string{"-c:a", "aac", "-b:a", "256k"}
		}
		if quality, ok := p["quality"].(float64); ok && (ext != ".mp4" || quality < 1 || quality > 100) {
			return nil, errors.New("quality 1..100 applies to MP4 only")
		}
		dir := filepath.Dir(file)
		if err := w.writeCube(ctx, grade, filepath.Join(dir, "grade.cube")); err != nil {
			return nil, err
		}
		render := func(hardware bool) error {
			format := "yuv422p10le"
			encoder := []string{"-c:v", "prores_ks", "-profile:v", "2", "-vendor", "apl0"}
			if ext == ".mp4" {
				format = "yuv420p"
				crf := 17
				if q, ok := p["quality"].(float64); ok {
					crf = int(math.Round(40 - q*.25))
				}
				encoder = []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", strconv.Itoa(crf)}
			} else if hardware {
				format = "p210le"
				encoder = []string{"-c:v", "prores_videotoolbox", "-profile:v", "2"}
			}
			filter := c.colorFilter(false) + fmt.Sprintf(",sidedata=mode=delete,scale=%d:%d:in_range=full:out_range=tv:out_color_matrix=bt709,format=%s", width, height, format)
			args := c.ffmpegInput("-nostdin", "-v", "error", "-xerror", "-y")
			args = append(args, "-map", "0:a?", "-map_metadata", "-1", "-map_chapters", "-1", "-vf", filter, "-fps_mode", "passthrough", "-enc_time_base:v", "demux")
			args = append(args, encoder...)
			args = append(args, audio...)
			args = append(args, "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-movflags", "+faststart+write_colr")
			if c.Info.Timecode != "" {
				args = append(args, "-timecode", c.Info.Timecode)
			}
			_, err := runVideoTool(ctx, dir, "ffmpeg", append(args, file)...)
			return err
		}
		hw := runtime.GOOS == "darwin" && ext == ".mov"
		err := render(hw)
		if hw && err != nil && ctx.Err() == nil && strings.Contains(err.Error(), "prores_videotoolbox") {
			err = render(false)
		}
		if err != nil {
			return nil, err
		}
		if err = c.checkSource(); err != nil {
			return nil, err
		}
		out, err := probeVideo(ctx, file)
		if err != nil {
			return nil, err
		}
		if out.Width != width || out.Height != height || len(out.Audio) != len(c.Info.Audio) ||
			(audio[1] == "copy" && !slices.Equal(out.Audio, c.Info.Audio)) ||
			(c.Info.Frames > 0 && out.Frames > 0 && out.Frames != c.Info.Frames) ||
			(c.Info.Timecode != "" && out.Timecode != c.Info.Timecode) {
			return nil, fmt.Errorf("render verification failed: got %+v", out)
		}
		result["video"] = out
		result["audio_mode"] = audio[1]
		return result, nil
	})
	return result{data: data}, err
}
