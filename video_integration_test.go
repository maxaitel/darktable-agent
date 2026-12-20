package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Use the actual installed codecs, native darktable and stdio transport.
// The test creates its own footage. No camera files or network are needed.
func TestVideoMCP(t *testing.T) {
	bin := os.Getenv("DT_TEST_BIN")
	if bin == "" {
		t.Skip("set DT_TEST_BIN to test movie rendering")
	}
	dir, err := os.MkdirTemp("/tmp", "dt-video-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	w := workspace{filepath.Join(dir, "catalog")}
	t.Setenv("DT_HOME", w.dir)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	defer func() {
		if err := exec.Command(bin, "stop").Run(); err != nil {
			t.Error(err)
		}
	}()
	media := filepath.Join(dir, "someone's [edits], v1")
	if err = os.Mkdir(media, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(media, "clip [1].MP4")
	ff := func(args ...string) []byte {
		t.Helper()
		out, err := runVideoTool(ctx, media, "ffmpeg", append([]string{"-nostdin", "-v", "error"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	ff("-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24000/1001:duration=1",
		"-f", "lavfi", "-i", "sine=frequency=330:sample_rate=48000:duration=1",
		"-map", "0:v", "-map", "1:a", "-map", "1:a", "-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-color_primaries", "bt709", "-colorspace", "bt709", "-color_trc", "bt709",
		"-c:a", "aac", "-timecode", "01:02:03:04", source)
	sourceDigest, err := digestFile(source)
	if err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "dt-video-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.CommandContext(ctx, bin, "mcp")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if init := session.InitializeResult(); !strings.Contains(init.Instructions, "video_grade") || len(init.Instructions) > 350 {
		t.Fatal("missing or excessive MCP guidance", init.Instructions)
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 4 {
		t.Fatal(tools, err)
	}
	tool := func(name string, p object) *mcp.CallToolResult {
		t.Helper()
		out, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: p})
		if err != nil {
			t.Fatal(name, err)
		}
		if out.IsError {
			t.Fatal(name, p, out.Content[0])
		}
		return out
	}
	read := func(r *mcp.CallToolResult) object {
		t.Helper()
		var obj object
		if err := json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &obj); err != nil {
			t.Fatal(err)
		}
		return obj
	}
	help := tool("dt_help", object{"scope": "video"}).Content[0].(*mcp.TextContent).Text
	if !strings.Contains(help, "video_grade") || strings.Contains(help, "mask_node") {
		t.Fatal(help)
	}
	opened := read(tool("dt_open", object{"path": source}))
	id := opened["imgid"]
	if !whole(id, videoIDBase) || opened["type"] != "video" || opened["video"].(object)["input"] != "rec709" {
		t.Fatal(opened)
	}
	if _, err := w.selected(); err == nil {
		t.Fatal("MCP changed the selection")
	}
	call := func(action string, p object) object {
		t.Helper()
		r := read(tool("dt_call", object{"action": action, "imgid": id, "params": p}))
		for r["state"] == "rendering" {
			r = read(tool("dt_call", object{"action": "video_status", "imgid": id, "params": object{"job": r["job"]}}))
		}
		return r
	}
	preview := func(p object) []byte {
		t.Helper()
		p["imgid"] = id
		r := tool("dt_preview", p)
		v := read(r)
		data := r.Content[1].(*mcp.ImageContent).Data
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || float64(cfg.Width) != v["width"] || float64(cfg.Height) != v["height"] || v["file"] != nil {
			t.Fatalf("invalid inline preview: %v %v", err, v)
		}
		return data
	}
	preview(object{})
	base := preview(object{"time": 0})
	grade := call("video_grade", object{"exposure": -.65, "warmth": 20, "saturation": -15, "contrast": 5, "shadows": 7, "highlights": -14, "fade": 4})
	if grade["history_end"] != 1. {
		t.Fatal(grade)
	}
	current := preview(object{"time": 0})
	if bytes.Equal(base, current) {
		t.Fatal("grade had no effect")
	}
	if previous := preview(object{"time": 0, "history_end": 0}); !bytes.Equal(previous, base) {
		t.Fatal("history preview changed")
	}
	preview(object{"times": []float64{0, .5}, "compare": true})
	if got := call("image_info", object{}); got["history_end"] != 1. {
		t.Fatal("preview changed history", got)
	}
	if out, err := exec.CommandContext(ctx, bin, "open", source).Output(); err != nil || !bytes.Contains(out, []byte(fmt.Sprintf("%.0f", id))) {
		t.Fatal(string(out), err)
	}
	if selected, err := w.selected(); err != nil || selected != int(id.(float64)) {
		t.Fatal(selected, err)
	}
	if out, err := exec.CommandContext(ctx, bin, "stop").CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	if busy, err := w.lutWorkspace().workerBusy(); err != nil || busy {
		t.Fatal("video worker still running", busy, err)
	}
	call("undo", object{})
	if !bytes.Equal(base, preview(object{"time": 0})) {
		t.Fatal("undo did not persist")
	}
	call("redo", object{})
	if !bytes.Equal(current, preview(object{"time": 0})) {
		t.Fatal("redo did not persist")
	}
	for _, ext := range []string{".cube", ".mov", ".mp4"} {
		path := filepath.Join(media, "look"+ext)
		ret := call("export", object{"path": path})
		if ret["written"] != true || ret["file"] != path {
			t.Fatal(ret)
		}
		if _, err := exec.CommandContext(ctx, bin, "export", path).CombinedOutput(); err == nil {
			t.Fatal("allowed overwrite", path)
		}
		if ext == ".cube" {
			checkVideoCube(t, path)
			continue
		}
		meta, err := probeVideo(ctx, path)
		if err != nil || meta.Width != 320 || meta.Height != 180 || meta.FPS != "24000/1001" || meta.Frames != 24 ||
			!slices.Equal(meta.Audio, []string{"aac", "aac"}) || meta.Timecode != "01:02:03:04" || meta.Range != "tv" || meta.Matrix != "bt709" || meta.Transfer != "bt709" {
			t.Fatalf("%s metadata: %+v %v", ext, meta, err)
		}
		if ext == ".mov" && (meta.Codec != "prores" || meta.PixelFormat != "yuv422p10le") || ext == ".mp4" && (meta.Codec != "h264" || meta.PixelFormat != "yuv420p") {
			t.Fatal(meta)
		}
		audio := func(name string) []byte { return ff("-i", name, "-map", "0:a", "-c", "copy", "-f", "streamhash", "-") }
		if !bytes.Equal(audio(source), audio(path)) {
			t.Fatal("changed audio", path)
		}
		frame := func(name, extra string) []byte {
			return ff("-i", name, "-map", "0:v:0", "-vf", "scale=in_color_matrix=bt709:in_range=tv:out_range=full,format=gbrp16le"+extra+",scale=80:46:flags=area,format=rgb24", "-frames:v", "1", "-f", "rawvideo", "pipe:1")
		}
		ref := frame(source, ",lut3d=file=look.cube:interp=tetrahedral")
		got := frame(path, "")
		if len(ref) != 80*46*3 || len(ref) != len(got) {
			t.Fatal("missing frames")
		}
		var diff float64
		for i, c := range ref {
			diff += math.Abs(float64(c) - float64(got[i]))
		}
		if mae := diff / float64(len(ref)); mae > 3 {
			t.Fatalf("%s failed LUT comparison: mean absolute error %.3f", ext, mae)
		}
	}
	if hash, err := digestFile(source); err != nil || hash != sourceDigest {
		t.Fatal("source changed", err)
	}
	if _, err := os.Stat(w.path("config/library.db")); !os.IsNotExist(err) {
		t.Fatal("video touched the photo catalog", err)
	}
	// A replaced source must not silently inherit an earlier grade.
	if err := os.WriteFile(source, []byte("new media"), 0600); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.CommandContext(ctx, bin, "export", filepath.Join(media, "wrong.mp4")).CombinedOutput(); err == nil || !bytes.Contains(b, []byte("source video changed")) {
		t.Fatal(string(b), err)
	}

	// An anamorphic recording with an audio tail. A sheet sampled from
	// container duration would seek into silence past the last picture.
	mixed := filepath.Join(media, "longer audio.mkv")
	ff("-f", "lavfi", "-i", "testsrc2=size=240x180:rate=24:duration=3",
		"-f", "lavfi", "-i", "sine=duration=6", "-vf", "setsar=4/3",
		"-c:v", "libx264", "-c:a", "pcm_s16le", mixed)
	opened = read(tool("dt_open", object{"path": mixed}))
	id = opened["imgid"]
	info := opened["video"].(object)
	if info["duration_seconds"] != 3. || info["sample_aspect_ratio"] != "4:3" {
		t.Fatal(info)
	}
	sheet := preview(object{"width": 640})
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(sheet))
	if err != nil || cfg.Width != 640 || cfg.Height != 540 {
		t.Fatal("wrong display aspect in six-frame sheet", cfg, err)
	}
	if again := preview(object{"width": 640}); !bytes.Equal(again, sheet) {
		t.Fatal("cached sample points changed")
	}
	aac := call("export", object{"path": filepath.Join(media, "small.mp4"), "max_width": 120, "audio": "aac"})
	info = aac["video"].(object)
	if info["width"] != 120. || info["height"] != 90. || info["sample_aspect_ratio"] != "4:3" ||
		info["frames"] != 72. || info["audio"].([]any)[0] != "aac" {
		t.Fatal(info)
	}

	// A VFR source has no fixed frame interval. Compare decoded timestamps,
	// since different encoders can report different average rates.
	variable := filepath.Join(media, "variable.mp4")
	ff("-f", "lavfi", "-i", "testsrc2=size=160x90:rate=24:duration=2",
		"-vf", "select='not(mod(n,3))+not(mod(n,5))'", "-fps_mode", "vfr", "-c:v", "libx264", variable)
	id = read(tool("dt_open", object{"path": variable}))["imgid"]
	stamps := func(path string) []byte {
		b, err := runVideoTool(ctx, media, "ffprobe", "-v", "error", "-select_streams", "V:0", "-show_entries",
			"frame=pts_time", "-of", "default=nw=1:nk=1", path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := stamps(variable)
	for _, ext := range []string{".mov", ".mp4"} {
		out := filepath.Join(media, "variable-graded"+ext)
		call("export", object{"path": out})
		if len(before) == 0 || !bytes.Equal(before, stamps(out)) {
			t.Fatalf("%s changed VFR timestamps", ext)
		}
	}
}

func checkVideoCube(t *testing.T, path string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 65*65*65+2 || lines[1] != "LUT_3D_SIZE 65" {
		t.Fatal("incorrect LUT dimensions")
	}
	for i, row := range lines[2:] {
		fields := strings.Fields(row)
		if len(fields) != 3 {
			t.Fatalf("bad row %d: %s", i, row)
		}
		for _, s := range fields {
			if v, err := strconv.ParseFloat(s, 64); err != nil || !(v >= 0 && v <= 1) {
				t.Fatalf("bad value at %d: %s", i, row)
			}
		}
	}
}
