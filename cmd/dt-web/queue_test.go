package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pausedQueue(t *testing.T, f *fixture) *queue {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if err := f.s.startQueue(ctx); err != nil {
		t.Fatal(err)
	}
	f.s.queue.workers.Wait()
	return f.s.queue
}

func TestImportReplayAndRecovery(t *testing.T) {
	f := newFixture(t)
	q := pausedQueue(t, f)
	var created struct{ ID string }
	result(t, f.request(post("/api/imports", `{"name":"../bad.CR3","size":10}`)), 415)
	result(t, f.request(post("/api/imports", `{"name":"bad.CR3","size":268435457}`)), 413)
	resp := result(t, f.request(post("/api/imports", `{"name":"one.CR3","size":9,"prompt":"warm film"}`)), 201)
	if err := json.Unmarshal([]byte(resp), &created); err != nil {
		t.Fatal(err)
	}
	id := created.ID
	part := func(offset, body string, code int) string {
		return result(t, f.request(post("/api/imports/"+id+"?offset="+offset, body)), code)
	}
	part("0", "abcdef", 200)
	part("0", "abcdef", 200)
	if q.job(id) != nil {
		t.Fatal("queued partial upload")
	}
	q = pausedQueue(t, f)
	part("6", "ghijkl", 400)
	part("6", "ghi", 201)
	first := q.job(id)
	part("6", "ghi", 200)
	if first == nil || first.ID != q.job(id).ID || first.Status != "importing" || first.Prompt != "warm film" {
		t.Fatalf("incorrect queue %+v", first)
	}
	p, ok := f.s.load(id)
	if !ok || p.ImageID != 0 {
		t.Fatal(p)
	}
	b, err := os.ReadFile(filepath.Join(f.s.work, id, "source", "photo.CR3"))
	if err != nil || string(b) != "abcdefghi" {
		t.Fatalf("source %s %v", b, err)
	}
	q = pausedQueue(t, f)
	done := make(chan error, 1)
	go func() { done <- q.process(context.Background(), *first) }()
	m := f.read(t, "mcpServer/tool/call")
	if !strings.Contains(string(m.Params), "dt_open") {
		t.Fatal("missing import")
	}
	f.reply(t, m, object{"structuredContent": object{"imgid": 10, "width": 800, "height": 600}})
	f.copyGrade(t, 10, 11, false)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	queued := q.job(id)
	if queued.Status != "queued" || queued.Grade == nil || *queued.Grade != 0 {
		t.Fatal(queued)
	}
	p, _ = f.s.load(id)
	if p.ImageID != 10 || len(p.Grades) != 1 {
		t.Fatal(p)
	}
	queued.Status = "running"
	queued.Attempts = 1
	if err := q.save(*queued); err != nil {
		t.Fatal(err)
	}
	q = pausedQueue(t, f)
	if q.job(id).Status != "queued" {
		t.Fatal("unfinished job not resumed")
	}
	p.Grades = append(p.Grades, grade{ImageID: 12})
	one := 1
	p.CurrentGrade = &one
	if err = f.s.save(p); err != nil {
		t.Fatal(err)
	}
	if err = q.save(*queued); err != nil {
		t.Fatal(err)
	}
	q = pausedQueue(t, f)
	if j := q.job(id); j.Status != "completed" || !j.Unseen || *j.Result != 1 {
		t.Fatalf("duplicate after restart: %+v", j)
	}
	if !q.rendering(p) {
		t.Fatal("missed cache fill after recovering a committed grade")
	}
}

func TestDetachedGrade(t *testing.T) {
	f := newFixture(t)
	q := pausedQueue(t, f)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(f.s.work, photoID), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(`#!/bin/sh
read -r brief
test "$brief" = "Color grade this photo." || exit 9
echo '{"type":"thread.started","thread_id":"fresh"}'
echo '{"type":"item.completed","item":{"type":"agent_message","id":"note","text":"Finished."}}'
echo '{"type":"turn.completed"}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	reply := result(t, f.request(post(route+"/jobs", "{}")), 202)
	j := q.job(photoID)
	if j == nil || !strings.Contains(reply, j.ID) {
		t.Fatal(reply)
	}
	result(t, f.request(post(route+"/jobs", "{}")), 409)
	done := make(chan error, 1)
	go func() { done <- q.process(context.Background(), *j) }()
	f.preview(t, 7, "base")
	f.preview(t, 7, "finished")
	f.copyGrade(t, 7, 9, false)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	q.workers.Wait()
	p, _ := f.s.load(photoID)
	if p.Thread != "fresh" || len(p.Grades) != 2 || !q.job(photoID).Unseen || !q.rendering(p) {
		t.Fatal(p, q.job(photoID))
	}
	run := result(t, f.request(httptest.NewRequest("GET", "http://localhost"+route+"/run", nil)), 200)
	if !strings.Contains(run, "Finished.") || !strings.Contains(run, "completed") {
		t.Fatal(run)
	}
	result(t, f.request(post(route+"/seen?jobId=stale", "{}")), 409)
	if !q.job(photoID).Unseen {
		t.Fatal("marked wrong grade")
	}
	result(t, f.request(post(route+"/seen?jobId="+j.ID, "{}")), 200)
	q = pausedQueue(t, f)
	if q.job(photoID).Unseen {
		t.Fatal("lost read state on restart")
	}
	result(t, f.request(post(route+"/jobs", `{"grade":0,"prompt":"vintage"}`)), 202)
	j = q.job(photoID)
	result(t, f.request(post(route+"/cancel?jobId="+j.ID, "{}")), 202)
	if q.job(photoID).Status != "cancelled" {
		t.Fatal("cancel did not stick")
	}
	// A cancellation before the worker starts must never fall through to
	// the previous CLI thread, which may have a completely different run.
	latest := result(t, f.request(httptest.NewRequest("GET", "http://localhost"+route+"/run", nil)), 200)
	if strings.TrimSpace(latest) != "null" {
		t.Fatal("showed previous activity after cancellation")
	}
	p.LastRun = &runSettings{Turn: "local", ReplacedJob: j.ID}
	if f.s.entry(p).Job != nil {
		t.Fatal("a superseded job obscured the local turn")
	}
}

func TestExecFeedIsolation(t *testing.T) {
	j := job{ID: "one", PhotoID: photoID, Status: "running"}
	f := newFeed(j, t.TempDir())
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 128, 90)), nil); err != nil {
		t.Fatal(err)
	}
	image64 := base64.StdEncoding.EncodeToString(b.Bytes())
	raw := `{"type":"thread.started","thread_id":"thread"}
{"type":"item.completed","item":{"id":"1","type":"command_execution","command":"secret","aggregated_output":"secret","status":"completed"}}
{"type":"item.completed","item":{"id":"2","type":"mcp_tool_call","server":"playwright","tool":"dt_preview","arguments":{"imgid":7},"result":{"content":[{"type":"image","mimeType":"image/jpeg","data":"` + image64 + `"}],"structured_content":{"imgid":7}},"status":"completed"}}
{"type":"item.completed","item":{"id":"3","type":"mcp_tool_call","server":"dt","tool":"dt_preview","arguments":{"imgid":7,"zoom":2},"result":{"content":[{"type":"image","mimeType":"image/jpeg","data":"` + image64 + `"}],"structured_content":{"imgid":7}},"status":"completed"}}
{"type":"turn.completed"}`
	_, disconnect := f.subscribe()
	disconnect()
	thread, err := consumeExec(strings.NewReader(raw), 7, f)
	if err != nil || thread != "thread" {
		t.Fatal(thread, err)
	}
	ch, stop := f.subscribe()
	defer stop()
	run := string(<-ch)
	if strings.Contains(run, "secret") || strings.Contains(run, image64) || !strings.Contains(run, "Ran a command") {
		t.Fatal("unsafe run")
	}
	if f.count != 1 {
		t.Fatal(f.count)
	}
	frame := string(<-ch)
	if !strings.Contains(frame, `"view":"zoom"`) || !strings.Contains(frame, image64) {
		t.Fatal("lost reconnect preview")
	}
	j.Status = "completed"
	f.finish(j)
	if !strings.Contains(string(<-ch), `"type":"done"`) {
		t.Fatal("missing completion")
	}
	if _, ok := <-ch; ok {
		t.Fatal("stream did not close")
	}
	if len(f.last) != 0 {
		t.Fatal("retained preview")
	}
}

func TestLibraryRevisionAndHeadlessBoundary(t *testing.T) {
	f := newFixture(t)
	q := pausedQueue(t, f)
	f.s.headless = true
	f.h = f.s.handler("")
	p, _ := f.s.load(photoID)
	p.Thread = "private-thread"
	p.LastRun = &runSettings{Turn: "private-turn"}
	if err := f.s.save(p); err != nil {
		t.Fatal(err)
	}
	read := func(tag string, want int) string {
		t.Helper()
		req := httptest.NewRequest("GET", "http://localhost/api/photos", nil)
		req.Header.Set("If-None-Match", tag)
		res := <-f.request(req)
		body := res.Body.String()
		if res.Code != want || strings.Contains(body, "private-") || (want == 304 && body != "") {
			t.Fatalf("unexpected library response %d %s", res.Code, body)
		}
		newTag := res.Header().Get("ETag")
		if newTag == "" || (want == 200 && tag == newTag) || (want == 304 && tag != newTag) {
			t.Fatalf("invalid library revision %q => %q", tag, newTag)
		}
		return newTag
	}
	tag := read("", 200)
	read(tag, 304)
	j, err := q.add(p, "single", nil)
	if err != nil {
		t.Fatal(err)
	}
	tag = read(tag, 200)
	read(tag, 304)
	result(t, f.request(post(route+"/cancel?jobId="+j.ID, "{}")), 202)
	tag = read(tag, 200)
	if err := f.s.save(p); err != nil {
		t.Fatal(err)
	}
	read(tag, 200)
	for _, path := range []string{"/api/session", "/api/account"} {
		result(t, f.request(httptest.NewRequest("GET", "http://localhost"+path, nil)), 404)
	}
	for _, path := range []string{"/api/login", "/api/logout", route + "/turns", route + "/interrupt"} {
		result(t, f.request(post(path, "{}")), 405)
	}
}

func TestWorkerIssuesAreSafe(t *testing.T) {
	for _, tc := range []struct{ message, contains string }{
		{"could not refresh login token", "sign-in"},
		{"usage limit reached", "usage limit"},
		{"private stuff", "could not finish"},
	} {
		raw := `{"type":"turn.failed","error":{"message":"` + tc.message + ` secret"}}`
		_, err := consumeExec(strings.NewReader(raw), 1, nil)
		if err == nil || !strings.Contains(gradeError(err), tc.contains) || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unexpected worker error %v", err)
		}
	}
}

// Hold each turn at its initial preview. No external model, timing sleeps or
// assumed ordering of the worker goroutines are needed.
func TestParallelGrades(t *testing.T) {
	t.Setenv("DT_GRADE_CONCURRENCY", "2")
	f := newFixture(t)
	ctx, stop := context.WithCancel(context.Background())
	if err := f.s.startQueue(ctx); err != nil {
		stop()
		t.Fatal(err)
	}
	q := f.s.queue
	t.Cleanup(func() { stop(); q.workers.Wait() })
	add := func(id int, follow bool) job {
		t.Helper()
		p := photo{ID: strings.Repeat(string(rune('a'+id)), 26), ImageID: id, Grades: []grade{{ImageID: 10 + id}}}
		base := 0
		p.CurrentGrade = &base
		if follow {
			p.Grades = append(p.Grades, grade{ImageID: 20 + id})
		}
		if err := f.s.save(p); err != nil {
			t.Fatal(err)
		}
		resp := result(t, f.request(post("/api/photos/"+p.ID+"/jobs", `{"grade":0}`)), 202)
		var j job
		if err := json.Unmarshal([]byte(resp), &j); err != nil {
			t.Fatal(err)
		}
		return j
	}
	started := func(ids ...int) {
		t.Helper()
		waiting := map[int]bool{}
		for _, id := range ids {
			waiting[id] = true
		}
		for range ids {
			call := f.read(t, "mcpServer/tool/call")
			var request struct {
				Tool      string
				Arguments struct{ ImgID int }
			}
			if json.Unmarshal(call.Params, &request) != nil || request.Tool != "dt_preview" || !waiting[request.Arguments.ImgID] {
				t.Fatalf("unexpected grade: %s", call.Params)
			}
			delete(waiting, request.Arguments.ImgID)
		}
	}
	cancel := func(j job, status int) {
		t.Helper()
		result(t, f.request(post("/api/photos/"+j.PhotoID+"/cancel?jobId="+j.ID, "{}")), status)
	}
	a := add(1, false)
	started(1)
	b := add(2, false)
	started(2)
	c := add(3, false)
	d := add(4, true)
	e := add(5, true)
	started(4, 5)
	if q.job(c.PhotoID).Status != "queued" || q.next("queued").ID != "" {
		t.Fatal("exceeded the batch limit")
	}
	// A job ID belonging to a different photo cannot observe or cancel it.
	wrong := job{ID: a.ID, PhotoID: b.PhotoID}
	cancel(wrong, 409)
	watch := func(j job) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", "http://localhost/api/photos/"+j.PhotoID+"/events?jobId="+j.ID, nil)
		ctx, cancel := context.WithCancel(req.Context())
		defer cancel()
		w := &cancelAfterFlush{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
		f.h.ServeHTTP(w, req.WithContext(ctx))
		return w.ResponseRecorder
	}
	if got := watch(wrong); got.Code != 204 || got.Body.Len() != 0 {
		t.Fatal("observed another job")
	}
	for _, j := range []job{a, b, d, e} {
		if got := watch(j); got.Code != 200 || !strings.Contains(got.Body.String(), j.ID) {
			t.Fatal("missing job-specific activity", got.Body.String())
		}
	}
	cancel(a, 202)
	started(3)
	if q.job(a.PhotoID).Status != "cancelled" {
		t.Fatal("cancel failed to release the batch slot")
	}
	for _, j := range []job{b, c, d, e} {
		if got := q.job(j.PhotoID); got.Status != "running" || got.Attempts != 1 {
			t.Fatalf("sibling interrupted or restarted: %+v", got)
		}
	}
	stop()
	q.workers.Wait()
	q = pausedQueue(t, f)
	for _, j := range []job{b, c, d, e} {
		if got := q.job(j.PhotoID); got.Status != "queued" || got.followUp() != j.followUp() {
			t.Fatalf("lost grade or priority during recovery: %+v", got)
		}
	}
	if !q.next("queued").followUp() {
		t.Fatal("follow-up stuck behind the batch after restart")
	}
}

type cancelAfterFlush struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
}

func (w *cancelAfterFlush) Flush() {
	w.ResponseRecorder.Flush()
	w.cancel()
}
