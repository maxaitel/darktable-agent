package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortfolioLifecycle(t *testing.T) {
	f := newFixture(t)
	get := func(path string, code int) string {
		t.Helper()
		return result(t, f.request(httptest.NewRequest("GET", "http://localhost"+path, nil)), code)
	}
	change := func(data object, code int) collection {
		t.Helper()
		b, _ := json.Marshal(data)
		s := result(t, f.request(post("/api/portfolios", string(b))), code)
		var c collection
		if err := json.Unmarshal([]byte(s), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	p, _ := f.s.load(photoID)
	p.Grades = append(p.Grades, grade{ImageID: 9, Prompt: "private notes"})
	p.Thread = "private thread"
	if err := f.s.save(p); err != nil {
		t.Fatal(err)
	}
	path := f.s.jpegPath(photoID, 9)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 5280, 320)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(get("/api/portfolios", 200)) != "[]" {
		t.Fatal("expected empty library")
	}
	data := object{"action": "save", "slug": "air", "title": "Air <script>alert(1)</script>", "published": false}
	change(data, 200)
	draft, _ := f.s.collection("air")
	get("/air", 404)
	data["items"] = []selection{{photoID, 1}}
	change(data, 409)
	data["revision"] = draft.Revision
	saved := change(data, 200)
	if saved.Published || saved.Items[0].File != "" {
		t.Fatal("draft published an image")
	}
	get("/air", 404)
	preview := get("/api/portfolios/air/preview", 200)
	if !strings.Contains(preview, route+"/preview?grade=1") {
		t.Fatal("wrong owner preview")
	}
	data["published"] = true
	data["revision"] = saved.Revision
	live := change(data, 200)
	page := get("/air", 200)
	if !strings.Contains(page, "&lt;script&gt;") || !strings.Contains(page, `width="5280"`) || !strings.Contains(page, "Slideshow") {
		t.Fatal("missing escaped title, dimensions or viewer")
	}
	for _, private := range []string{"<script>alert", photoID, p.Name, "private notes", "private thread", "/api/", live.Revision, "size=640"} {
		if strings.Contains(page, private) {
			t.Fatalf("leaked %q", private)
		}
	}
	link := "/air/images/" + live.Items[0].File
	if !strings.Contains(page, link) || get(link, 200) != buf.String() || get(link+"?size=640", 200) != buf.String() {
		t.Fatal("published file was resized or changed")
	}
	get("/air/", 200)
	get("/ground/images/"+live.Items[0].File, 404)
	if !strings.Contains(get("/api/portfolios", 200), live.Revision) {
		t.Fatal("owner lost the saved revision")
	}
	data["revision"] = live.Revision
	data["title"] = "New Air"
	live = change(data, 200)
	if !strings.Contains(get("/air", 200), "New Air") || get(link, 200) != buf.String() {
		t.Fatal("title update broke unchanged links")
	}
	data["revision"] = live.Revision
	data["items"] = []selection{{photoID, 1}, {photoID, 0}}
	change(data, 400)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if get(link, 200) != buf.String() {
		t.Fatal("cache eviction broke the portfolio")
	}
	saved = change(object{"action": "unpublish", "slug": "air", "revision": live.Revision}, 200)
	get("/air", 404)
	get(link, 404)
	if saved.Published || len(saved.Items) != 1 || saved.Items[0].File != "" {
		t.Fatal("unpublish lost the draft or kept the link")
	}
	if _, err := os.Stat(filepath.Join(f.s.portfolioDir(), live.Items[0].File)); !os.IsNotExist(err) {
		t.Fatal("JPEG link left behind")
	}
	change(object{"action": "delete", "slug": "air", "revision": live.Revision}, 409)
	change(object{"action": "delete", "slug": "air", "revision": saved.Revision}, 200)
	get("/api/portfolios/air/preview", 404)
	if after, ok := f.s.load(photoID); !ok || *after.CurrentGrade != 0 || len(after.Grades) != 2 {
		t.Fatal("portfolio changed the photo or its history")
	}
}

func TestPortfolioValidation(t *testing.T) {
	f := newFixture(t)
	reject := func(d object) {
		t.Helper()
		b, _ := json.Marshal(d)
		result(t, f.request(post("/api/portfolios", string(b))), 400)
	}
	for _, slug := range []string{"app", "api", "assets", "healthz", "cdn-cgi", "../air", "new/air", "Air", "a--b", "a%20b", "-air", strings.Repeat("a", 65)} {
		reject(object{"action": "save", "slug": slug, "title": "invalid"})
	}
	for _, item := range []object{{"photoId": photoID}, {"photoId": photoID, "grade": nil}, {"photoId": photoID, "grade": 7}, {"photoId": "../private", "grade": 0}} {
		reject(object{"action": "save", "slug": "air", "title": "Air", "published": true, "items": []object{item}})
	}
	reject(object{"action": "save", "slug": "air", "title": "Air", "published": true})
	reject(object{"action": "save", "slug": "air", "title": " "})
	reject(object{"action": "delete", "slug": "air"})
}
