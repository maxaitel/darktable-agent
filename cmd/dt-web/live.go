package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Persist the public activity, never the model's internal reasoning, raw
// tool output, or live image data. A returning viewer gets the latest frame.
type runRecord struct {
	ID       string  `json:"turnId"`
	Status   string  `json:"status"`
	Model    string  `json:"model,omitempty"`
	Effort   string  `json:"reasoningEffort"`
	Started  int64   `json:"startedAt"`
	Duration int64   `json:"durationMs,omitempty"`
	Items    []event `json:"items"`
}

type feed struct {
	mu        sync.Mutex
	path      string
	run       runRecord
	count     int
	last      []byte
	listeners map[chan []byte]bool
}

func newFeed(j job, dir string) *feed {
	f := &feed{path: filepath.Join(dir, j.PhotoID+".run.json"), listeners: make(map[chan []byte]bool)}
	f.run = runRecord{ID: j.ID, Status: "inProgress", Started: j.StartedAt / 1000, Effort: "max", Items: []event{}}
	f.persist()
	return f
}

func (f *feed) persist() {
	b, _ := json.Marshal(f.run)
	_ = replaceFile(f.path, b)
}

func (f *feed) publish(b []byte) {
	for ch := range f.listeners {
		select {
		case ch <- b:
		default:
			close(ch)
			delete(f.listeners, ch)
		}
	}
}

func (f *feed) record(ev event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	// Replace a running call with its result, keeping one row per call.
	items := f.run.Items
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Item == ev.Item && items[i].Type == ev.Type {
			items[i] = ev
			f.persist()
			f.publish(encodeEvent(ev))
			return
		}
	}
	f.run.Items = append(items, ev)
	f.persist()
	f.publish(encodeEvent(ev))
}

func (f *feed) frame(frame object) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count++
	frame["number"] = f.count
	f.last = encodeEvent(frame)
	f.publish(f.last)
}

func (f *feed) finish(j job) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.run.Status = j.Status
	if j.Status == "cancelled" || j.Status == "queued" {
		f.run.Status = "interrupted"
	}
	f.run.Duration = j.FinishedAt - j.StartedAt
	f.persist()
	f.publish(encodeEvent(event{Type: "done", Status: f.run.Status, Turn: j.ID, Grade: j.Result, Duration: &f.run.Duration}))
	for ch := range f.listeners {
		close(ch)
		delete(f.listeners, ch)
	}
	f.last = nil
}

func (f *feed) subscribe() (chan []byte, func()) {
	ch := make(chan []byte, 12)
	f.mu.Lock()
	ch <- encodeEvent(object{"type": "run", "run": f.run})
	if len(f.last) > 0 {
		ch <- f.last
	}
	if f.run.Status == "inProgress" {
		f.listeners[ch] = true
	} else {
		close(ch)
	}
	f.mu.Unlock()
	return ch, func() { f.mu.Lock(); delete(f.listeners, ch); f.mu.Unlock() }
}

func encodeEvent(value any) []byte {
	b, _ := json.Marshal(value)
	return b
}

func (q *queue) savedRun(j *job) any {
	if j == nil || j.Status == "queued" || j.Status == "importing" {
		return nil
	}
	var rec runRecord
	b, err := os.ReadFile(filepath.Join(q.dir, j.PhotoID+".run.json"))
	if err != nil || json.Unmarshal(b, &rec) != nil || rec.ID != j.ID {
		return nil
	}
	if j.Status == "completed" || j.Status == "failed" {
		rec.Status = j.Status
	}
	if j.Status == "cancelled" {
		rec.Status = "interrupted"
	}
	return rec
}

func (s *server) watchJob(w http.ResponseWriter, r *http.Request, p photo) {
	q := s.queue
	q.mu.Lock()
	f := q.live
	j := q.jobs[p.ID]
	if j.ID != q.current || j.ID != r.URL.Query().Get("jobId") {
		f = nil
	}
	q.mu.Unlock()
	if f == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ch, leave := f.subscribe()
	defer leave()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	ctrl := http.NewResponseController(w)
	tick := time.NewTicker(12 * time.Second)
	defer tick.Stop()
	for {
		var b []byte
		select {
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b = ev
		case <-tick.C:
			b = []byte(`{"type":"ping"}`)
		case <-r.Context().Done():
			return
		}
		_ = ctrl.SetWriteDeadline(time.Now().Add(25 * time.Second))
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil || ctrl.Flush() != nil {
			return
		}
	}
}
