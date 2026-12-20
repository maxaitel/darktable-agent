package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVideoProfiles(t *testing.T) {
	for _, tt := range []struct {
		input      string
		code, want float64
	}{
		{"clog3", .12512219, 0}, {"clog3", .343, .18}, {"clog3", .58, 1},
		{"clog3_2020", .0974655, -.0126}, {"clog3_cinema", .152779, .0126},
		{"rec709", .5, math.Pow(.5, 2.4)}, {"hlg", .75, 1}, {"pq", .58069, 1},
	} {
		if got := linearVideo(tt.code, tt.input); math.Abs(got-tt.want) > .003 {
			t.Errorf("%s %f: got %f want %f", tt.input, tt.code, got, tt.want)
		}
	}
	for _, input := range strings.Fields(videoInputs) {
		prev := -1.
		for i := 0; i <= 1023; i++ {
			v := linearVideo(float64(i)/1023, input)
			if !(v >= prev) {
				t.Fatalf("non-monotone %s at code %d", input, i)
			}
			prev = v
		}
		for _, v := range videoRGB(1, 1, 1, input) {
			if math.Abs(v-1) > 1e-6 {
				t.Errorf("%s changed D65 white", input)
			}
		}
	}
	parts := bytes.SplitN(videoGrid("rec709"), []byte("\n"), 4)
	data := parts[3]
	if len(data) != cubeSize*cubeSize*cubeSize*12 {
		t.Fatal("incorrect lattice dimensions")
	}
	for channel, stride := range []int{1, cubeSize, cubeSize * cubeSize} {
		for i := range 3 {
			x := math.Float32frombits(binary.LittleEndian.Uint32(data[12*(cubeSize-1)*stride+4*i:]))
			if (i == channel && x != 1) || (i != channel && x != 0) {
				t.Fatal("incorrect LUT axis order", channel, i, x)
			}
		}
	}
}

func TestVideoCanonMetadata(t *testing.T) {
	// Minimal, synthetic little-endian EXIF with Canon LogInfo. Do not
	// depend on the user's footage or a particular file offset.
	tiff := make([]byte, 128)
	copy(tiff, "II*\x00")
	put16, put32 := binary.LittleEndian.PutUint16, binary.LittleEndian.PutUint32
	put32(tiff[4:], 8)
	for i, tag := range []uint16{0x8769, 0x927c, 0x4026} {
		off := 8 + 24*i
		put16(tiff[off:], 1)
		put16(tiff[off+2:], tag)
		put16(tiff[off+4:], 4)
		put32(tiff[off+6:], 12)
		put32(tiff[off+10:], uint32(off+24))
	}
	if canonLogInfo(tiff) != "" {
		t.Fatal("disabled log misidentified")
	}
	put32(tiff[124:], 3)
	for gamut, want := range []string{"clog3", "clog3_2020", "clog3_cinema", ""} {
		put32(tiff[116:], uint32(gamut))
		if got := canonLogInfo(tiff); got != want {
			t.Fatalf("gamut %d: %q", gamut, got)
		}
	}
	put32(tiff[116:], 0)
	for i := range len(tiff) {
		if canonLogInfo(tiff[:i]) != "" {
			t.Fatal("accepted truncated TIFF")
		}
	}
	buf := append([]byte("\x00\x00\x00\x00uuid\x85\xc0\xb6\x87\x82\x0f\x11\xe0\x81\x11\xf4\xce\x46\x2b\x6a\x48CNDA\xff\xd8\xff\xe1\x00\x88Exif\x00\x00"), tiff...)
	binary.BigEndian.PutUint32(buf, uint32(len(buf)))
	path := filepath.Join(t.TempDir(), "clip.MP4")
	for _, test := range []struct {
		b    []byte
		want string
	}{{buf, "clog3"}, {buf[:len(buf)-1], ""}, {buf[24:], ""}} {
		if err := os.WriteFile(path, test.b, 0600); err != nil {
			t.Fatal(err)
		}
		if got := canonVideoProfile(path); got != test.want {
			t.Fatalf("metadata: %q want %q", got, test.want)
		}
	}
	put32(tiff[4:], 0xffffffff)
	if canonLogInfo(tiff) != "" {
		t.Fatal("unbounded IFD")
	}
}

func TestVideoHistory(t *testing.T) {
	w := workspace{t.TempDir()}
	ctx := t.Context()
	makeClip := func(id int, profile string) videoClip {
		c := videoClip{ID: id, Path: "source", Info: videoInfo{Profile: profile}, Steps: []videoGrade{{Input: profile}}}
		if err := w.saveVideo(c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	a, b := makeClip(videoIDBase+1, "clog3"), makeClip(videoIDBase+2, "rec709")
	edit := func(clip videoClip, action string, p object, want int) videoGrade {
		t.Helper()
		_, err := w.run(ctx, request{action: action, id: clip.ID, args: p, mcp: true})
		if err != nil {
			t.Fatal(action, err)
		}
		loaded, err := w.readVideo(clip.ID)
		if err != nil || loaded.End != want {
			t.Fatalf("after %s: %+v %v", action, loaded, err)
		}
		return loaded.Steps[want]
	}
	grade := object{"warmth": 8., "contrast": -3.}
	edit(a, "video_grade", grade, 1)
	edit(a, "video_grade", grade, 1)
	edit(a, "video_grade", object{"exposure": .4}, 2)
	if g := edit(a, "undo", nil, 1); g.Values["exposure"] != 0 || g.Values["warmth"] != 8 {
		t.Fatal(g)
	}
	edit(a, "redo", nil, 2)
	g := edit(b, "video_grade", object{"from": float64(a.ID), "contrast": 0.}, 1)
	if g.Input != "rec709" || g.Values["exposure"] != .4 || g.Values["contrast"] != 0 {
		t.Fatal(g)
	}
	edit(a, "history_end", object{"end": 0.}, 0)
	edit(a, "video_grade", object{"input": "hlg"}, 1)
	for _, r := range []request{
		{action: "redo"}, {action: "history_end", args: object{"end": 8.}}, {action: "video_grade", args: object{"wrong": 1.}},
		{action: "video_grade", args: object{"exposure": "2"}}, {action: "video_grade", args: object{"from": 2.}},
		{action: "video_grade", args: object{"input": "???", "warmth": 3.}}, {action: "video_grade", args: object{"saturation": -101.}},
		{action: "video_grade", args: object{"clear": "yes"}}, {action: "video_grade", args: object{"fade": -1.}},
		{action: "video_grade", args: object{"shadow_hue": 361.}}, {action: "module_set", args: object{"operation": "sharpen"}},
		{action: "preview", args: object{"zoom": 1.}}, {action: "preview", args: object{"compare": "no"}},
		{action: "export", args: object{"path": w.path("image.jpg")}},
	} {
		r.mcp, r.id = true, a.ID
		if _, err := w.run(ctx, r); err == nil {
			t.Errorf("accepted %+v", r)
		}
	}
	if g := edit(a, "image_info", nil, 1); g.Input != "hlg" || len(g.Values) != 0 {
		t.Fatal("failed edit mutated grade", g)
	}
	if g := edit(a, "video_grade", object{"clear": true}, 2); g.Input != "clog3" {
		t.Fatal(g)
	}
	if _, err := w.selected(); err == nil {
		t.Fatal("MCP changed CLI selection")
	}
	if err := checkTargets(request{action: "image_remove", args: object{"imgids": []any{float64(a.ID)}}}); err == nil {
		t.Fatal("video handle passed to photo catalog")
	}
}

func TestVideoTimes(t *testing.T) {
	v := videoInfo{Duration: 2, Frames: 50, FPS: "25/1"}
	if times, err := v.samples(object{"time": 1.99}); err != nil || times[0] != 1.96 {
		t.Fatal(times, err)
	}
	for _, p := range []object{{"times": []any{}}, {"times": []any{"0"}}, {"time": 2.}, {"time": -.01}, {"times": []any{.1}, "time": 1.}} {
		if _, err := v.samples(p); err == nil {
			t.Fatalf("accepted %+v", p)
		}
	}
	if w, h := videoBounds(1080, 1920, 540, 1200); w != 540 || h != 960 {
		t.Fatal("portrait fit", w, h)
	}
}

func TestVideoJobs(t *testing.T) {
	ctx := t.Context()
	jobs := videoJobs{wait: time.Millisecond}
	defer jobs.close()
	release := make(chan struct{})
	run := func(ctx context.Context) (result, error) {
		select {
		case <-ctx.Done():
			return result{}, ctx.Err()
		case <-release:
			return result{data: object{"written": true}}, nil
		}
	}
	first, err := jobs.start(ctx, videoIDBase, run)
	if err != nil || first.data["state"] != "rendering" {
		t.Fatal(first, err)
	}
	p := object{"job": float64(first.data["job"].(int))}
	if _, err = jobs.status(ctx, videoIDBase+1, p); err == nil {
		t.Fatal("cross-clip poll")
	}
	second, err := jobs.start(ctx, videoIDBase, run)
	if err != nil {
		t.Fatal(err)
	}
	jobs.wait = 5 * time.Second
	if _, err = jobs.status(ctx, videoIDBase, object{"job": float64(second.data["job"].(int)), "cancel": true}); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel", err)
	}
	close(release)
	finished, err := jobs.status(ctx, videoIDBase, p)
	if err != nil || finished.data["written"] != true || len(jobs.active) != 0 {
		t.Fatal(finished, err)
	}
}
