package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sync/errgroup"
)

func (v videoInfo) samples(p object) ([]float64, error) {
	var times []float64
	if t, ok := p["time"]; ok {
		x, ok := t.(float64)
		if !ok || p["times"] != nil {
			return nil, errors.New("use time in seconds or times as an array")
		}
		times = []float64{x}
	} else if raw, ok := p["times"]; ok {
		items, ok := raw.([]any)
		if !ok || len(items) < 1 || len(items) > 9 {
			return nil, errors.New("times needs 1 to 9 timestamps in seconds")
		}
		for _, t := range items {
			x, ok := t.(float64)
			if !ok {
				return nil, errors.New("times must be numbers in seconds")
			}
			times = append(times, x)
		}
	} else {
		n := 9
		if v.Duration < 6 {
			n = 6
		}
		if p["compare"] == true {
			n = 3
		}
		if v.Frames > 0 {
			n = min(v.Frames, n)
		}
		for i := range n {
			times = append(times, v.Duration*(float64(i)+.5)/float64(n))
		}
	}
	for i, x := range times {
		if !(x >= 0 && x < v.Duration) {
			return nil, fmt.Errorf("time must be >= 0 and < %g seconds", v.Duration)
		}
		// A seek between the last PTS and EOF would return no frame.
		times[i] = min(x, max(0, v.Duration-v.frameDuration()))
	}
	return times, nil
}

// For short camera takes, avoid picking the middle of a whip pan or a
// focus pull. Measure detail on small ungraded frames so a change of look
// never changes the selection. Keep just the timestamps in the cache.
func (w workspace) representativeTimes(ctx context.Context, c videoClip, times []float64) []float64 {
	if len(times) < 6 || c.Info.Duration < 3 || c.Info.Duration > 30 || c.Info.Frames > 1200 {
		return times
	}
	cache := w.path(fmt.Sprintf("cache/video-%d.json", c.ID))
	var saved []float64
	if b, err := os.ReadFile(cache); err == nil && json.Unmarshal(b, &saved) == nil && len(saved) == len(times) {
		valid := true
		for _, sec := range saved {
			valid = valid && sec >= 0 && sec < c.Info.Duration
		}
		if valid {
			return saved
		}
	}
	const width, height, fps = 192, 108, 5
	args := c.ffmpegInput("-v", "error", "-nostdin", "-threads", "4", "-filter_threads", "3")
	args = append(args, "-vf", fmt.Sprintf("fps=%d,scale=%d:%d:flags=area,format=gray", fps, width, height),
		"-frames:v", "150", "-threads", "1", "-f", "rawvideo", "pipe:1")
	buf, err := runVideoTool(ctx, "", "ffmpeg", args...)
	if err != nil {
		return times
	}
	best := make([]float64, len(times))
	span := c.Info.Duration / float64(len(times))
	for i := 0; len(buf) >= width*height; i++ {
		frame := buf[:width*height]
		buf = buf[width*height:]
		sec := (float64(i) + .5) / fps
		bin := int(sec / span)
		if bin >= len(times) {
			break
		}
		// Mean absolute Laplacian, weighted toward the middle of the bin.
		detail := 0
		for y := 1; y < height-1; y++ {
			for j := y*width + 1; j < (y+1)*width-1; j++ {
				d := 4*int(frame[j]) - int(frame[j-1]) - int(frame[j+1]) - int(frame[j-width]) - int(frame[j+width])
				detail += max(d, -d)
			}
		}
		off := 2*(sec/span-float64(bin)) - 1
		if score := float64(detail) * (1 - off*off); score > best[bin] {
			best[bin], times[bin] = score, sec
		}
	}
	_ = writeVideoJSON(cache, times)
	return times
}

func videoBounds(width, height, maxW, maxH int) (int, int) {
	scale := 1.
	if maxW > 0 {
		scale = min(scale, float64(maxW)/float64(width))
	}
	if maxH > 0 {
		scale = min(scale, float64(maxH)/float64(height))
	}
	return max(1, int(math.Round(float64(width)*scale))), max(1, int(math.Round(float64(height)*scale)))
}

// A movie player honors non-square pixels. A JPEG viewer only sees the
// raster, so display the correct aspect ratio in the preview itself.
func (v videoInfo) displaySize() (int, int) {
	x, y, _ := strings.Cut(v.PixelAspect, ":")
	n, _ := strconv.ParseUint(x, 10, 32)
	d, _ := strconv.ParseUint(y, 10, 32)
	if n == 0 || d == 0 {
		return v.Width, v.Height
	}
	return max(1, int(math.Round(float64(v.Width)*float64(n)/float64(d)))), v.Height
}

func (w workspace) videoPreview(ctx context.Context, c videoClip, r request) (result, error) {
	p := r.args
	if err := checkKeys(p, "path width height quality history_end "+videoPreviewKeys); err != nil {
		return result{}, err
	}
	times, err := c.Info.samples(p)
	if err != nil {
		return result{}, err
	}
	compare := p["compare"] == true
	original := p["original"] == true
	if compare && original {
		return result{}, errors.New("choose compare or original")
	}
	if v, ok := p["history_end"].(float64); ok {
		if int(v) >= len(c.Steps) || original {
			return result{}, errors.New("choose a valid history_end or original")
		}
		c.End = int(v)
	}
	displayW, displayH := c.Info.displaySize()
	cols := min(2, len(times))
	if len(times) > 6 || displayH > displayW {
		cols = min(3, len(times))
	}
	rows := (len(times) + cols - 1) / cols
	if compare {
		cols, rows = 2, len(times)
	}
	mw, mh, quality := 1400, 1200, 92
	if v, ok := p["width"].(float64); ok {
		mw = int(v)
	}
	if v, ok := p["height"].(float64); ok {
		mh = int(v)
	}
	if v, ok := p["quality"].(float64); ok {
		quality = int(v)
	}
	if mw < cols || mh < rows || mw > 4096 || mh > 4096 || quality < 1 || quality > 100 {
		return result{}, errors.New("fit the frame grid within 4096x4096 and use quality 1..100")
	}
	if err := c.checkSource(); err != nil {
		return result{}, err
	}
	dir, err := os.MkdirTemp("", "dt-video-")
	if err != nil {
		return result{}, err
	}
	defer os.RemoveAll(dir)
	if !original {
		if err = w.writeCube(ctx, c.Steps[c.End], filepath.Join(dir, "grade.cube")); err != nil {
			return result{}, err
		}
	}
	if p["time"] == nil && p["times"] == nil {
		times = w.representativeTimes(ctx, c, times)
	}
	width, height := videoBounds(displayW, displayH, mw/cols, mh/rows)
	sheet := image.NewRGBA(image.Rect(0, 0, width*cols, height*rows))
	info := make([]object, len(times))
	jobs, groupCtx := errgroup.WithContext(ctx)
	jobs.SetLimit(2)
	for i, t := range times {
		jobs.Go(func() error {
			index := i
			if compare {
				index = 2 * i
				if _, err := c.frame(groupCtx, dir, sheet, index, cols, width, height, t, true); err != nil {
					return err
				}
				index++
			}
			stats, err := c.frame(groupCtx, dir, sheet, index, cols, width, height, t, original)
			if err != nil {
				return err
			}
			stats["seconds"] = math.Round(t*1000) / 1000
			info[i] = stats
			return nil
		})
	}
	if err = jobs.Wait(); err != nil {
		return result{}, err
	}
	var jpegData bytes.Buffer
	if err = jpeg.Encode(&jpegData, sheet, &jpeg.Options{Quality: quality}); err != nil {
		return result{}, err
	}
	data := object{"imgid": c.ID, "width": sheet.Rect.Dx(), "height": sheet.Rect.Dy(), "columns": cols, "frames": info, "history_end": c.End}
	if compare {
		data["layout"] = "source left, grade right. Statistics for grade."
	}
	if original {
		data["original"] = true
	} else {
		data["grade"] = c.Steps[c.End]
	}
	if r.mcp {
		return result{data: data, image: jpegData.Bytes()}, nil
	}
	data, err = writeNew(p, []string{".jpg", ".jpeg"}, func(path string) (object, error) {
		return data, os.WriteFile(path, jpegData.Bytes(), 0600)
	})
	return result{data: data}, err
}

func (c videoClip) frame(ctx context.Context, dir string, sheet *image.RGBA, index, cols, width, height int, t float64, original bool) (object, error) {
	filter := c.colorFilter(original) + fmt.Sprintf(",scale=%d:%d:flags=area,format=rgb24", width, height)
	args := c.ffmpegInput("-v", "error", "-nostdin", "-threads", "3", "-filter_threads", "3", "-ss", strconv.FormatFloat(t, 'f', 6, 64))
	args = append(args, "-frames:v", "1", "-vf", filter, "-f", "rawvideo", "-threads", "1", "pipe:1")
	pix, err := runVideoTool(ctx, dir, "ffmpeg", args...)
	if err != nil {
		return nil, err
	}
	if len(pix) != width*height*3 {
		return nil, fmt.Errorf("no frame at %.3f s, try an earlier time", t)
	}
	var hist [256]int
	var low, high int
	// Measure the actual thumbnail before JPEG compression. Each goroutine
	// owns a disjoint rectangle, including in side-by-side comparisons.
	for y := range height {
		offset := sheet.PixOffset(index%cols*width, index/cols*height+y)
		for range width {
			r, g, b := pix[0], pix[1], pix[2]
			hist[(54*int(r)+183*int(g)+19*int(b)+128)>>8]++
			if max(r, g, b) <= 1 {
				low++
			}
			if min(r, g, b) >= 254 {
				high++
			}
			d := sheet.Pix[offset : offset+4]
			d[0], d[1], d[2], d[3] = r, g, b, 255
			offset += 4
			pix = pix[3:]
		}
	}
	total := width * height
	quantile := func(percent int) int {
		n := 0
		for i, count := range hist {
			n += count
			if n*100 >= total*percent {
				return i
			}
		}
		return 255
	}
	pct := func(n int) float64 { return math.Round(float64(n)*10000/float64(total)) / 100 }
	return object{"luma_8bit_p01_p50_p99": []int{quantile(1), quantile(50), quantile(99)}, "black_pct": pct(low), "white_pct": pct(high)}, nil
}
