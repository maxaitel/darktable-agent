package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the actual bidirectional JSON stream without a subscription or
// network access. Only the messages normally produced by Codex are scripted.
type fixture struct {
	s   *server
	h   http.Handler
	in  *json.Decoder
	out *json.Encoder
}

const photoID = "abcdefghijklmnopqrstuvwxyz"
const route = "/api/photos/" + photoID

func newFixture(t *testing.T) *fixture {
	t.Helper()
	reads, send := io.Pipe()
	receives, write := io.Pipe()
	s := &server{work: t.TempDir(), state: t.TempDir()}
	s.c = &codex{input: json.NewEncoder(write), notify: s.notify, pending: make(map[string]chan message), done: make(chan struct{}), control: "private"}
	go func() { s.c.read(reads); close(s.c.done) }()
	t.Cleanup(func() { send.Close(); receives.Close(); <-s.c.done })
	zero := 0
	if err := s.save(photo{ID: photoID, ImageID: 7, Name: "portrait.cr3", Grades: []grade{{ImageID: 8}}, CurrentGrade: &zero}); err != nil {
		t.Fatal(err)
	}
	return &fixture{s: s, h: s.handler("http://localhost:5173"), in: json.NewDecoder(receives), out: json.NewEncoder(send)}
}

func (f *fixture) request(r *http.Request) <-chan *httptest.ResponseRecorder {
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		done <- w
	}()
	return done
}

func post(path, body string) *http.Request {
	return httptest.NewRequest("POST", "http://localhost"+path, strings.NewReader(body))
}

func result(t *testing.T, done <-chan *httptest.ResponseRecorder, code int) string {
	t.Helper()
	select {
	case w := <-done:
		if w.Code != code {
			t.Fatalf("expected %d, got %d: %.300s", code, w.Code, w.Body.String())
		}
		return w.Body.String()
	case <-time.After(3 * time.Second):
		t.Fatal("HTTP handler stalled")
		return ""
	}
}

func (f *fixture) read(t *testing.T, method string) message {
	t.Helper()
	ch := make(chan message, 1)
	go func() { var m message; f.in.Decode(&m); ch <- m }()
	select {
	case m := <-ch:
		if m.Method != method {
			t.Fatalf("expected %s, received %q", method, m.Method)
		}
		return m
	case <-time.After(3 * time.Second):
		t.Fatal("missing " + method)
		return message{}
	}
}

func (f *fixture) reply(t *testing.T, m message, v object) {
	t.Helper()
	if err := f.out.Encode(object{"id": m.ID, "result": v}); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) notify(t *testing.T, method string, p object) {
	t.Helper()
	if err := f.out.Encode(object{"method": method, "params": p}); err != nil {
		t.Fatal(err)
	}
}

func TestAccountAndOrigins(t *testing.T) {
	f := newFixture(t)
	for _, bad := range []string{"https://untrusted.example", "null", "http://localhost:5174"} {
		r := post("/api/login", "")
		r.Header.Set("Origin", bad)
		result(t, f.request(r), 403)
	}
	r := post("/api/login", "")
	r.Host = "untrusted.example"
	result(t, f.request(r), 403)
	r = post("/api/login", "")
	r.Header.Set("Origin", "http://localhost:5173")
	done := f.request(r)
	m := f.read(t, "account/login/start")
	if string(m.Params) != `{"type":"chatgptDeviceCode"}` {
		t.Fatal(string(m.Params))
	}
	f.reply(t, m, object{"loginId": "abc", "verificationUrl": "https://auth.openai.com/codex/device", "userCode": "EXAMPLE", "token": "private"})
	if got := result(t, done, 200); strings.Contains(got, "private") || !strings.Contains(got, "EXAMPLE") {
		t.Fatal(got)
	}
	f.notify(t, "account/login/completed", object{"loginId": "abc", "success": true})
	done = f.request(httptest.NewRequest("GET", "http://localhost/api/account", nil))
	f.reply(t, f.read(t, "account/read"), object{"account": object{"type": "chatgpt", "planType": "plus", "email": "private"}})
	if got := result(t, done, 200); strings.Contains(got, "private") || !strings.Contains(got, `"pending":false`) {
		t.Fatal(got)
	}
}

func TestPhotoControls(t *testing.T) {
	f := newFixture(t)
	result(t, f.request(post(route+"/edits", `{"action":"image_remove"}`)), 400)
	result(t, f.request(post(route+"/edits", `{"action":"exposure","ev":7}`)), 400)
	result(t, f.request(post("/api/photos/not-an-id/edits", "")), 404)

	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	part, _ := mw.CreateFormFile("file", "../../portrait.cr3")
	part.Write([]byte("photo"))
	mw.Close()
	r := httptest.NewRequest("POST", "http://localhost/api/photos", &b)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	done := f.request(r)
	m := f.read(t, "mcpServer/tool/call")
	var params struct {
		ThreadID, Tool string
		Arguments      struct {
			Path  string
			ImgID int
		}
	}
	json.Unmarshal(m.Params, &params)
	if params.ThreadID != "private" || params.Tool != "dt_open" {
		t.Fatal(string(m.Params))
	}
	f.reply(t, m, object{"structuredContent": object{"imgid": 42, "width": 800, "height": 600}})
	f.copyGrade(t, 42, 43, false)
	var p photo
	if err := json.Unmarshal([]byte(result(t, done, 201)), &p); err != nil {
		t.Fatal(err)
	}
	if !handle.MatchString(p.ID) || p.ImageID != 42 || len(p.Grades) != 1 || p.Grades[0].ImageID != 43 || *p.CurrentGrade != 0 || params.Arguments.Path != filepath.Join(f.s.work, p.ID, "source", "photo.cr3") {
		t.Fatalf("%+v %+v", p, params)
	}
	if b, err := os.ReadFile(params.Arguments.Path); err != nil || string(b) != "photo" {
		t.Fatal(err)
	}
	done = f.request(httptest.NewRequest("GET", "http://localhost/api/photos/"+p.ID+"/preview?size=1600", nil))
	m = f.read(t, "mcpServer/tool/call")
	json.Unmarshal(m.Params, &params)
	if params.Tool != "dt_preview" || params.Arguments.ImgID != 42 {
		t.Fatal(string(m.Params))
	}
	jpeg := bytes.Repeat([]byte{1, 2, 3, 4}, 30000)
	f.reply(t, m, object{"content": []object{{"type": "image", "mimeType": "image/jpeg", "data": jpeg}}})
	if got := result(t, done, 200); got != string(jpeg) {
		t.Fatal("inline image truncated")
	}
}

func (f *fixture) copyGrade(t *testing.T, src, dst int, virgin bool) {
	t.Helper()
	m := f.read(t, "mcpServer/tool/call")
	var params struct {
		Tool      string
		Arguments struct {
			Action string
			ImgID  int
			Params struct{ Virgin bool }
		}
	}
	if json.Unmarshal(m.Params, &params) != nil || params.Tool != "dt_call" || params.Arguments.Action != "image_duplicate" || params.Arguments.ImgID != src || params.Arguments.Params.Virgin != virgin {
		t.Fatal(string(m.Params))
	}
	f.reply(t, m, object{"structuredContent": object{"imgid": dst}})
}

func (f *fixture) preview(t *testing.T, id int, pixels string) {
	t.Helper()
	m := f.read(t, "mcpServer/tool/call")
	var params struct {
		Tool      string
		Arguments struct{ ImgID int }
	}
	if json.Unmarshal(m.Params, &params) != nil || params.Tool != "dt_preview" || params.Arguments.ImgID != id {
		t.Fatal(string(m.Params))
	}
	f.reply(t, m, object{"content": []object{{"type": "image", "mimeType": "image/jpeg", "data": []byte(pixels)}}})
}

func TestBrief(t *testing.T) {
	for _, text := range []string{"", "  ", "\n"} {
		if brief(text, true) != "Color grade this photo." {
			t.Fatal("missing automatic grade")
		}
	}
	for _, text := range []string{"warm film", "vintage", "slightly cooler\nkeep the shadows open"} {
		if !strings.HasSuffix(brief(text, true), "\n\n"+text) || brief(text, false) != text {
			t.Fatal("lost creative direction")
		}
	}
}

func TestTurnEventsAndResume(t *testing.T) {
	f := newFixture(t)
	f.s.c.effort = "max"
	for index, method := range []string{"thread/start", "thread/resume"} {
		bodyIn := ""
		expected := "Color grade this photo."
		if method == "thread/resume" {
			bodyIn = `{"prompt":"warm film"}`
			expected = "warm film"
		}
		done := f.request(post(route+"/turns", bodyIn))
		f.reply(t, f.read(t, "account/read"), object{"account": object{"type": "chatgpt"}})
		f.preview(t, 7, "abc")
		m := f.read(t, method)
		if !strings.Contains(string(m.Params), `"mcp_servers.dt.args":["mcp","--grade","7"]`) || !strings.Contains(string(m.Params), "imgid 7") || (method == "thread/resume" &&
			(!strings.Contains(string(m.Params), `"threadId":"t"`) || !strings.Contains(string(m.Params), `"model_reasoning_effort":"max"`))) {
			t.Fatal(string(m.Params))
		}
		f.reply(t, m, object{"thread": object{"id": "t"}, "model": "test-model", "reasoningEffort": "max"})
		m = f.read(t, "turn/start")
		var params struct {
			Input []struct{ Type, Text, URL string }
		}
		if json.Unmarshal(m.Params, &params) != nil || len(params.Input) != 2 || params.Input[0].Text != expected || params.Input[1].URL != "data:image/jpeg;base64,YWJj" {
			t.Fatal(string(m.Params))
		}
		result(t, f.request(post(route+"/edits", `{"action":"undo"}`)), 409)
		f.notify(t, "item/agentMessage/delta", object{"threadId": "other", "turnId": "a", "delta": "private"})
		f.notify(t, "item/started", object{"threadId": "t", "turnId": "a", "item": object{"type": "mcpToolCall", "tool": "dt_call", "arguments": "private"}})
		f.reply(t, m, object{"turn": object{"id": "a", "startedAt": 100}})
		f.notify(t, "item/agentMessage/delta", object{"threadId": "t", "turnId": "a", "delta": "Warmer."})
		f.notify(t, "turn/completed", object{"threadId": "t", "turn": object{"id": "a", "status": "completed", "durationMs": 12345}})
		f.preview(t, 7, "changed")
		f.copyGrade(t, 7, 9+index, false)
		body := result(t, done, 200)
		for _, want := range []string{`"model":"test-model"`, `"reasoningEffort":"max"`, `"startedAt":100`, `"durationMs":12345`} {
			if !strings.Contains(body, want) {
				t.Fatalf("missing %s from %s", want, body)
			}
		}
		if strings.Contains(body, "private") || strings.Count(body, "data: ") != 4 || !strings.Contains(body, "Warmer.") || !strings.Contains(body, "dt_call") || !strings.Contains(body, `"status":"completed"`) {
			t.Fatal(body)
		}
	}
	p, ok := f.s.load(photoID)
	if p.LastRun == nil || *p.LastRun != (runSettings{Turn: "a", Model: "test-model", Effort: "max"}) {
		t.Fatal("missing run settings")
	}
	if !ok || len(p.Grades) != 3 || *p.CurrentGrade != 2 || p.Grades[1].ImageID != 9 || p.Grades[2].Prompt != "warm film" {
		t.Fatal(p)
	}
}

func TestDisconnectInterruptsTurn(t *testing.T) {
	f := newFixture(t)
	r := post(route+"/turns", `{"prompt":"Grade this"}`)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	done := f.request(r.WithContext(ctx))
	f.reply(t, f.read(t, "account/read"), object{"account": object{"type": "chatgpt"}})
	f.preview(t, 7, "abc")
	f.reply(t, f.read(t, "thread/start"), object{"thread": object{"id": "t"}})
	f.reply(t, f.read(t, "turn/start"), object{"turn": object{"id": "a"}})
	cancel()
	m := f.read(t, "turn/interrupt")
	if !strings.Contains(string(m.Params), `"turnId":"a"`) {
		t.Fatal(string(m.Params))
	}
	f.reply(t, m, object{})
	result(t, done, 200)
}
