package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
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
