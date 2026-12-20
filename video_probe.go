package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func videoPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mov", ".mp4", ".m4v", ".mkv", ".webm", ".avi", ".mxf", ".mts", ".m2ts", ".ts", ".mpg", ".mpeg", ".3gp",
		".braw", ".r3d", ".crm", ".ari":
		return true
	}
	return false
}

// Desktop MCP clients can start with a minimal PATH.
func videoTool(name string) (string, error) {
	for _, dir := range []string{"", "/opt/homebrew/bin", "/usr/local/bin"} {
		if bin, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return bin, nil
		}
	}
	return "", fmt.Errorf("%s not found. Install FFmpeg with ffprobe (brew install ffmpeg on macOS)", name)
}

// Keep ffmpeg away from playlists and network protocols. All input paths
// are absolute, regular local files. Filter expressions never contain them.
var localVideoInput = []string{"-protocol_whitelist", "file", "-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,avi,mxf,mpegts,mpeg"}

func (c videoClip) ffmpegInput(args ...string) []string {
	if runtime.GOOS == "darwin" && (c.Info.Codec == "hevc" || c.Info.Codec == "h264") {
		args = append(args, "-hwaccel", "auto")
	}
	args = append(args, localVideoInput...)
	return append(args, "-i", c.Path, "-map", fmt.Sprintf("0:%d", c.Info.Stream))
}

func runVideoTool(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	bin, err := videoTool(name)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		msg := strings.TrimSpace(string(failed.Stderr))
		if len(msg) > 1400 {
			msg = msg[:1400] + "…"
		}
		if msg != "" {
			return nil, fmt.Errorf("%s: %s", name, msg)
		}
	}
	return out, err
}

type videoInfo struct {
	Stream      int      `json:"stream"`
	Width       int      `json:"width"`
	Height      int      `json:"height"`
	PixelAspect string   `json:"sample_aspect_ratio,omitempty"`
	Duration    float64  `json:"duration_seconds"`
	FPS         string   `json:"frame_rate"`
	Frames      int      `json:"frames,omitempty"`
	Codec       string   `json:"codec"`
	PixelFormat string   `json:"pixel_format"`
	Audio       []string `json:"audio"`
	Timecode    string   `json:"timecode,omitempty"`
	Range       string   `json:"color_range,omitempty"`
	Matrix      string   `json:"color_matrix,omitempty"`
	Primaries   string   `json:"color_primaries,omitempty"`
	Transfer    string   `json:"color_transfer,omitempty"`
	Profile     string   `json:"input"`
	Detection   string   `json:"input_source"`
}

func (v videoInfo) frameDuration() float64 {
	n, d, _ := strings.Cut(v.FPS, "/")
	num, _ := strconv.ParseFloat(n, 64)
	den, _ := strconv.ParseFloat(d, 64)
	if num > 0 && den > 0 {
		return den / num
	}
	return 0
}

func probeVideo(ctx context.Context, path string) (videoInfo, error) {
	type tags struct{ Timecode, Duration string }
	type stream struct {
		Index, Width, Height int
		PixelAspect          string `json:"sample_aspect_ratio"`
		Kind                 string `json:"codec_type"`
		Codec                string `json:"codec_name"`
		PixelFormat          string `json:"pix_fmt"`
		Matrix               string `json:"color_space"`
		Range                string `json:"color_range"`
		Primaries            string `json:"color_primaries"`
		Transfer             string `json:"color_transfer"`
		FPS                  string `json:"avg_frame_rate"`
		Rate                 string `json:"r_frame_rate"`
		Frames               string `json:"nb_frames"`
		Duration             string
		Tags                 tags
		Disposition          struct {
			Cover int `json:"attached_pic"`
		}
		SideData []struct{ Rotation int } `json:"side_data_list"`
	}
	var probe struct {
		Streams []stream
		Format  struct {
			Duration string
			Tags     tags
		}
	}
	v := videoInfo{Audio: []string{}}
	const fields = "stream=index,codec_type,codec_name,width,height,sample_aspect_ratio,pix_fmt,color_range,color_space,color_transfer,color_primaries,avg_frame_rate,r_frame_rate,nb_frames,duration:stream_disposition=attached_pic:stream_tags=timecode,duration:stream_side_data=rotation:format=duration:format_tags=timecode"
	args := append([]string{"-v", "error", "-show_entries", fields, "-of", "json"}, localVideoInput...)
	out, err := runVideoTool(ctx, "", "ffprobe", append(args, "-i", path)...)
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(out, &probe); err != nil {
		return v, fmt.Errorf("bad ffprobe reply: %w", err)
	}
	v.Timecode = probe.Format.Tags.Timecode
	for _, s := range probe.Streams {
		if s.Kind == "audio" {
			v.Audio = append(v.Audio, s.Codec)
		}
		if v.Timecode == "" {
			v.Timecode = s.Tags.Timecode
		}
		if s.Kind != "video" || s.Disposition.Cover != 0 || v.Width != 0 {
			continue
		}
		v.Stream, v.Width, v.Height = s.Index, s.Width, s.Height
		x, y, _ := strings.Cut(s.PixelAspect, ":")
		for _, side := range s.SideData {
			if side.Rotation%180 != 0 {
				v.Width, v.Height = v.Height, v.Width
				x, y = y, x
			}
		}
		if x != y && x != "0" && y != "0" && y != "" {
			v.PixelAspect = x + ":" + y
		}
		v.Codec, v.PixelFormat = s.Codec, s.PixelFormat
		v.Range, v.Matrix, v.Primaries, v.Transfer = s.Range, s.Matrix, s.Primaries, s.Transfer
		v.FPS = s.FPS
		if v.frameDuration() == 0 {
			v.FPS = s.Rate
		}
		v.Frames, _ = strconv.Atoi(s.Frames)
		v.Duration, _ = strconv.ParseFloat(s.Duration, 64)
		// Matroska often stores duration only in stream tags. The total
		// container duration can extend past the picture when audio runs on.
		if v.Duration <= 0 {
			if d, err := time.Parse("15:04:05", s.Tags.Duration); err == nil {
				v.Duration = d.Sub(time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)).Seconds()
			}
		}
		if s.Tags.Timecode != "" {
			v.Timecode = s.Tags.Timecode
		}
	}
	if v.Width <= 0 || v.Height <= 0 || v.PixelFormat == "" {
		return v, errors.New("no decodable video stream. Develop camera RAW to a supported movie such as ProRes first")
	}
	if v.Duration <= 0 {
		v.Duration, _ = strconv.ParseFloat(probe.Format.Duration, 64)
	}
	if !(v.Duration > 0) || math.IsInf(v.Duration, 0) {
		return v, errors.New("cannot determine video duration")
	}
	v.Profile, v.Detection = "rec709", "assumed SDR"
	switch v.Transfer {
	case "smpte2084":
		v.Profile, v.Detection = "pq", "stream"
	case "arib-std-b67":
		v.Profile, v.Detection = "hlg", "stream"
	case "bt709", "smpte170m":
		v.Detection = "stream"
	default:
		if profile := canonVideoProfile(path); profile != "" {
			v.Profile, v.Detection = profile, "Canon LogInfo"
		}
	}
	return v, nil
}

// EOS MP4 camera originals carry an EXIF thumbnail in the Canon UUID box.
// Inspect only that bounded header, without scanning the video bitstream or
// assuming every 10-bit Canon file is log. Tag definitions:
// https://exiftool.org/TagNames/Canon.html#LogInfo
func canonVideoProfile(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	header, _ := io.ReadAll(io.LimitReader(f, 1<<20))
	uuid := []byte("uuid\x85\xc0\xb6\x87\x82\x0f\x11\xe0\x81\x11\xf4\xce\x46\x2b\x6a\x48")
	pos := bytes.Index(header, uuid)
	if pos < 4 {
		return ""
	}
	size := int(binary.BigEndian.Uint32(header[pos-4:]))
	if size < 24 || size > len(header)-(pos-4) {
		return ""
	}
	box := header[pos+len(uuid) : pos-4+size]
	const signature = "CNDA\xff\xd8\xff\xe1"
	at := bytes.Index(box, []byte(signature))
	if at < 0 || at+10 > len(box) {
		return ""
	}
	end := at + 8 + int(binary.BigEndian.Uint16(box[at+8:]))
	if end < at+24 || end > len(box) || string(box[at+10:at+16]) != "Exif\x00\x00" {
		return ""
	}
	return canonLogInfo(box[at+16 : end])
}

func canonLogInfo(tiff []byte) string {
	if len(tiff) < 8 || string(tiff[:4]) != "II*\x00" {
		return ""
	}
	u16, u32 := binary.LittleEndian.Uint16, binary.LittleEndian.Uint32
	// IFD0 -> ExifIFD -> Canon MakerNote -> LogInfo. Each offset
	// is relative to the TIFF header, including those in the MakerNote.
	offset := int(u32(tiff[4:]))
	for _, tag := range []uint16{0x8769, 0x927c, 0x4026} {
		if offset < 8 || offset > len(tiff)-2 {
			return ""
		}
		n := int(u16(tiff[offset:]))
		entries := tiff[offset+2:]
		if n > len(entries)/12 {
			return ""
		}
		offset = 0
		for i := 0; i < n; i++ {
			entry := entries[i*12:]
			if u16(entry) == tag {
				if tag == 0x4026 && (u16(entry[2:]) != 4 || u32(entry[4:]) < 12) {
					return ""
				}
				offset = int(u32(entry[8:]))
				break
			}
		}
	}
	if offset < 8 || offset > len(tiff)-48 || u32(tiff[offset+44:]) != 3 {
		return ""
	}
	switch u32(tiff[offset+36:]) {
	case 0:
		return "clog3"
	case 1:
		return "clog3_2020"
	case 2:
		return "clog3_cinema"
	}
	return ""
}
