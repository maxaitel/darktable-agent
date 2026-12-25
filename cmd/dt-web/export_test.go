package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExportOriginal(t *testing.T) {
	f := newFixture(t)
	p, _ := f.s.load(photoID)
	p.Grades = append(p.Grades, grade{ImageID: 9})
	dir := filepath.Join(f.s.work, p.ID, "source")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "photo.cr3"), []byte("untouched source"), 0400); err != nil {
		t.Fatal(err)
	}
	get := func(query string) <-chan *httptest.ResponseRecorder {
		return f.request(httptest.NewRequest("GET", "http://localhost"+route+"/export.zip"+query, nil))
	}
	result(t, get("?grade=2"), 400)
	for _, tc := range []struct {
		query, name, want string
		imageID           int
		data              bool
	}{
		{"?grade=1", "portrait.cr3", "portrait.cr3", 9, true},
		{"?grade=0", "café.cr3", "café.cr3", 8, false},
		{"", `..\bad.cr3`, "photo.cr3", 7, false},
	} {
		p.Name = tc.name
		if err := f.s.save(p); err != nil {
			t.Fatal(err)
		}
		done := get(tc.query)
		call := f.read(t, "mcpServer/tool/call")
		var params struct {
			Tool      string
			Arguments struct {
				ImgID  int
				Action string
				Params struct{ Path, Target string }
			}
		}
		if err := json.Unmarshal(call.Params, &params); err != nil {
			t.Fatal(err)
		}
		a := params.Arguments
		if params.Tool != "dt_call" || a.ImgID != tc.imageID || a.Action != "xmp_export" || a.Params.Target != "native" {
			t.Fatal(string(call.Params))
		}
		tmp := filepath.Dir(a.Params.Path)
		if err := os.WriteFile(a.Params.Path, []byte("history"), 0600); err != nil {
			t.Fatal(err)
		}
		files := map[string]string{tc.want: "untouched source", tc.want + ".xmp": "history"}
		if tc.data {
			if err := os.WriteFile(filepath.Join(tmp, "edit.dtdata"), []byte("pixels"), 0600); err != nil {
				t.Fatal(err)
			}
			files[tc.want+".dtdata"] = "pixels"
		}
		f.reply(t, call, object{})
		b := []byte(result(t, done, 200))
		z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range z.File {
			in, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			content, err := io.ReadAll(in)
			in.Close()
			if expected, ok := files[entry.Name]; err != nil || !ok || string(content) != expected {
				t.Fatalf("unexpected entry %q: %v", entry.Name, err)
			}
			delete(files, entry.Name)
		}
		if len(files) != 0 {
			t.Fatal("missing files", files)
		}
		if _, err := os.Stat(tmp); !os.IsNotExist(err) {
			t.Fatal("temporary export was left behind")
		}
		if saved, _ := f.s.load(p.ID); *saved.CurrentGrade != 0 {
			t.Fatal("export changed the working grade")
		}
	}
	done := get("")
	f.reply(t, f.read(t, "mcpServer/tool/call"), object{})
	result(t, done, 500) // no XMP must never yield a source-only download
}

func (f *fixture) exportCall(t *testing.T, id int) (message, string) {
	t.Helper()
	m := f.read(t, "mcpServer/tool/call")
	var call struct {
		Tool      string
		Arguments struct {
			ImgID  int
			Action string
			Params object
		}
	}
	if err := json.Unmarshal(m.Params, &call); err != nil {
		t.Fatal(err)
	}
	a := call.Arguments
	o := a.Params
	if call.Tool != "dt_call" || a.Action != "export" || a.ImgID != id ||
		o["max_width"] != float64(0) || o["max_height"] != float64(0) ||
		o["upscale"] != false || o["high_quality"] != true || o["quality"] != float64(95) ||
		o["profile"] != "srgb" || o["metadata"] != "none" {
		t.Fatal(string(m.Params))
	}
	return m, o["path"].(string)
}

func TestFullSizeJPEG(t *testing.T) {
	f := newFixture(t)
	p, _ := f.s.load(photoID)
	p.Grades = append(p.Grades, grade{ImageID: 9})
	if err := f.s.save(p); err != nil {
		t.Fatal(err)
	}
	get := func(path string) <-chan *httptest.ResponseRecorder {
		return f.request(httptest.NewRequest("GET", "http://localhost"+route+path, nil))
	}
	render := func(id int, data string) {
		m, path := f.exportCall(t, id)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		f.reply(t, m, object{})
	}

	thumb := get("/preview?size=640&grade=1")
	f.preview(t, 9, "small")
	if result(t, thumb, 200) != "small" {
		t.Fatal("missing small preview")
	}
	view := get("/preview?grade=1")
	download := get("/export.jpg?grade=1")
	render(9, "full grade")
	for _, pair := range []struct {
		resp <-chan *httptest.ResponseRecorder
		mode string
	}{{view, "inline"}, {download, "attachment"}} {
		select {
		case w := <-pair.resp:
			if w.Code != 200 || w.Body.String() != "full grade" || w.Header().Get("Content-Type") != "image/jpeg" ||
				w.Header().Get("Content-Disposition") != pair.mode+`; filename="edit.jpg"` {
				t.Fatal(w.Code, w.Header(), w.Body.String())
			}
		case <-time.After(3 * time.Second):
			t.Fatal("simultaneous view and download did not share the render")
		}
	}
	base := get("/preview?grade=0")
	render(8, "base")
	if result(t, base, 200) != "base" || result(t, get("/preview?grade=1"), 200) != "full grade" {
		t.Fatal("wrong cached version")
	}
	for _, data := range []string{"first", "second"} {
		current := get("/preview")
		render(7, data)
		if result(t, current, 200) != data {
			t.Fatal("working image is stale")
		}
	}
}

// Hold the export open after the grade commits. The thumbnail must already
// be available, and neither the browser nor the worker owns the other's run.
func TestWarmGrade(t *testing.T) {
	f := newFixture(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	if err := f.s.startQueue(ctx); err != nil {
		t.Fatal(err)
	}
	q := f.s.queue
	t.Cleanup(func() { stop(); q.workers.Wait() })
	p, _ := f.s.load(photoID)
	done := make(chan error, 1)
	go func() { done <- f.s.finishGrade(ctx, &p, []byte("before"), p.CurrentGrade, "cooler") }()
	f.preview(t, 7, "finished")
	f.copyGrade(t, 7, 9, false)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("grade completion waited for a render")
	}
	if !f.s.entry(p).Rendering || q.active(p.ID) {
		t.Fatal("cache fill must be visible without occupying a grade slot")
	}
	f.preview(t, 9, "thumbnail")
	call, path := f.exportCall(t, 9)
	q.enqueueJPEG(p)
	q.mu.Lock()
	pending := len(q.pendingJPEGs)
	q.mu.Unlock()
	if pending != 0 {
		t.Fatal("duplicate background render")
	}
	get := func(path string) <-chan *httptest.ResponseRecorder {
		return f.request(httptest.NewRequest("GET", "http://localhost"+route+path, nil))
	}
	if result(t, get("/preview?grade=1&size=640"), 200) != "thumbnail" {
		t.Fatal("grid waited for the full-size JPEG")
	}
	before := f.s.revision.Load()
	view := get("/preview?grade=1")
	if err := os.WriteFile(path, []byte("full"), 0600); err != nil {
		t.Fatal(err)
	}
	f.reply(t, call, object{})
	if result(t, view, 200) != "full" || result(t, get("/export.jpg?grade=1"), 200) != "full" {
		t.Fatal("preview and download did not use the warmed image")
	}
	waitReady := func() {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for q.rendering(p) {
			if time.Now().After(deadline) {
				t.Fatal("grade stuck rendering")
			}
			time.Sleep(time.Millisecond)
		}
	}
	waitReady()
	if f.s.revision.Load() == before {
		t.Fatal("the library did not notify clients when rendering finished")
	}

	// Manual edits use a fresh key. A failed export preserves the edit
	// and the first full-size request can retry without regrading.
	edit := f.request(post(route+"/edits", `{"action":"exposure","ev":0.75}`))
	f.reply(t, f.read(t, "mcpServer/tool/call"), object{"structuredContent": object{}})
	f.copyGrade(t, 7, 10, false)
	result(t, edit, 200)
	p, _ = f.s.load(photoID)
	f.preview(t, 10, "second thumb")
	call, path = f.exportCall(t, 10)
	f.reply(t, call, object{"isError": true})
	waitReady()
	if *p.CurrentGrade != 2 || result(t, get("/preview?grade=1"), 200) != "full" {
		t.Fatal("cache failure damaged a grade")
	}
	retry := get("/preview?grade=2")
	call, retryPath := f.exportCall(t, 10)
	if retryPath != path {
		t.Fatal("retry changed the cache key")
	}
	if err := os.WriteFile(path, []byte("retry"), 0600); err != nil {
		t.Fatal(err)
	}
	f.reply(t, call, object{})
	if result(t, retry, 200) != "retry" {
		t.Fatal("on-demand retry did not serve the image")
	}
}
