package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// One durable entry per photo. The latest job is replaced only on an
// explicit retry or new grade. Catalog versions themselves remain immutable.
type job struct {
	ID         string `json:"id"`
	PhotoID    string `json:"photoId"`
	Prompt     string `json:"prompt"`
	Grade      *int   `json:"grade"`
	Status     string `json:"status"`
	CreatedAt  int64  `json:"createdAt"`
	StartedAt  int64  `json:"startedAt,omitempty"`
	FinishedAt int64  `json:"finishedAt,omitempty"`
	Error      string `json:"error,omitempty"`
	Unseen     bool   `json:"unseen"`
	Result     *int   `json:"result,omitempty"`
	Before     int    `json:"before"`
	Attempts   int    `json:"attempts"`
}

func (j job) active() bool {
	return j.Status == "queued" || j.Status == "importing" || j.Status == "running"
}

type libraryPhoto struct {
	photo
	Job *job `json:"job,omitempty"`
}

// A cancelled or failed job can predate the first model call. Its state
// still supersedes a prior turn unless the local streaming API explicitly
// replaced this particular job.
func (s *server) libraryJob(p photo) *job {
	j := s.queue.job(p.ID)
	if j != nil && p.LastRun != nil && p.LastRun.ReplacedJob == j.ID {
		return nil
	}
	return j
}

func (s *server) entry(p photo) libraryPhoto {
	j := s.libraryJob(p)
	if s.headless {
		p.Thread = ""
		p.LastRun = nil
	}
	return libraryPhoto{p, j}
}

type queue struct {
	s              *server
	dir            string
	mu, uploadMu   sync.Mutex
	jobs           map[string]job
	imports, ready chan struct{}
	workers        sync.WaitGroup
	cancel         context.CancelFunc
	current        string
	live           *feed
}

func (q *queue) job(pid string) *job {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	j, ok := q.jobs[pid]
	if !ok {
		return nil
	}
	return &j
}

func (q *queue) active(pid string) bool { j := q.job(pid); return j != nil && j.active() }

func (s *server) startQueue(ctx context.Context) error {
	q := &queue{s: s, dir: filepath.Join(s.state, "jobs"), jobs: make(map[string]job), imports: make(chan struct{}, 1), ready: make(chan struct{}, 1)}
	s.queue = q
	incoming := filepath.Join(s.work, ".incoming")
	for _, dir := range []string{incoming, q.dir} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	// Never remove committed sources. Only unfinished staging directories
	// belonging to this uploader are eligible for expiry.
	prune := func() {
		entries, _ := os.ReadDir(incoming)
		for _, f := range entries {
			if !f.IsDir() || !handle.MatchString(f.Name()) {
				continue
			}
			if st, err := f.Info(); err == nil && time.Since(st.ModTime()) > 24*time.Hour {
				os.RemoveAll(filepath.Join(incoming, f.Name()))
			}
		}
	}
	prune()
	entries, err := os.ReadDir(q.dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		pid, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !handle.MatchString(pid) {
			continue
		}
		var j job
		b, err := os.ReadFile(filepath.Join(q.dir, e.Name()))
		if err != nil || json.Unmarshal(b, &j) != nil || j.PhotoID != pid || !handle.MatchString(j.ID) {
			return fmt.Errorf("invalid saved job for %s", pid)
		}
		p, ok := s.load(pid)
		if !ok {
			return fmt.Errorf("missing photo for job %s", pid)
		}
		originalStatus := j.Status
		if j.Status == "running" {
			// A crash between saving a snapshot and closing the job must never
			// duplicate a completed grade. Otherwise restart from its chosen source.
			switch {
			case len(p.Grades) > j.Before && p.CurrentGrade != nil:
				j.Status = "completed"
				j.Unseen = true
				j.Result = p.CurrentGrade
				j.FinishedAt = time.Now().UnixMilli()
			case j.Attempts >= 3:
				j.Status = "failed"
				j.Error = "Interrupted repeatedly. Retry when the server is stable."
			default:
				j.Status = "queued"
			}
		}
		if j.Status == "importing" && p.ImageID != 0 {
			j.Status = "queued"
			j.Before = len(p.Grades)
			j.Grade = p.CurrentGrade
		}
		if originalStatus != j.Status {
			if err := q.save(j); err != nil {
				return err
			}
		} else {
			q.jobs[pid] = j
		}
	}
	q.workers.Go(func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				q.uploadMu.Lock()
				prune()
				q.uploadMu.Unlock()
			}
		}
	})
	q.workers.Go(func() { q.loop(ctx, "importing", q.imports) })
	q.workers.Go(func() { q.loop(ctx, "queued", q.ready) })
	return nil
}

// Call with q.mu held once the workers start.
func (q *queue) save(j job) error {
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	if err = replaceFile(filepath.Join(q.dir, j.PhotoID+".json"), b); err != nil {
		return err
	}
	q.jobs[j.PhotoID] = j
	q.s.revision.Add(1)
	var wake chan struct{}
	switch j.Status {
	case "importing":
		wake = q.imports
	case "queued":
		wake = q.ready
	}
	select {
	case wake <- struct{}{}:
	default:
	}
	return nil
}

func (q *queue) add(p photo, prompt string, grade *int) (job, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.jobs[p.ID].active() {
		return job{}, errors.New("an edit is already in progress")
	}
	if grade == nil {
		grade = p.CurrentGrade
	}
	j := job{ID: strings.ToLower(rand.Text()), PhotoID: p.ID, Prompt: prompt, Grade: grade, Before: len(p.Grades), CreatedAt: time.Now().UnixMilli(), Status: "queued"}
	if p.ImageID == 0 {
		j.Status = "importing"
	}
	return j, q.save(j)
}

func (s *server) enqueue(w http.ResponseWriter, r *http.Request, p photo) {
	var input struct {
		Grade  *int
		Prompt string
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Grade != nil {
		if _, err := p.image(input.Grade); err != nil {
			fail(w, 400, err)
			return
		}
	}
	j, err := s.queue.add(p, input.Prompt, input.Grade)
	if err != nil {
		fail(w, 500, "Could not queue this photo.")
		return
	}
	respond(w, 202, j)
}

func (s *server) markSeen(w http.ResponseWriter, r *http.Request, p photo) {
	q := s.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	j, ok := q.jobs[p.ID]
	if !ok || j.ID != r.URL.Query().Get("jobId") || j.Status != "completed" {
		fail(w, 409, "The grade changed.")
		return
	}
	if j.Unseen {
		j.Unseen = false
		if err := q.save(j); err != nil {
			fail(w, 500, "Could not update the library.")
			return
		}
	}
	respond(w, 200, object{})
}

func (s *server) cancelJob(w http.ResponseWriter, r *http.Request, p photo) {
	q := s.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	j, ok := q.jobs[p.ID]
	if !ok || j.ID != r.URL.Query().Get("jobId") || !j.active() {
		fail(w, 409, "The grade already ended.")
		return
	}
	if q.current == j.ID && q.cancel != nil {
		q.cancel()
	} else {
		j.Status = "cancelled"
		j.FinishedAt = time.Now().UnixMilli()
		if err := q.save(j); err != nil {
			fail(w, 500, "Could not stop this grade.")
			return
		}
	}
	respond(w, 202, object{})
}

// Imports run independently of model turns. All calls use explicit image IDs.
// A slow model must not hold the upload open or delay importing the next shot.
func (q *queue) loop(ctx context.Context, status string, wake chan struct{}) {
	for ctx.Err() == nil {
		q.mu.Lock()
		var next job
		for _, j := range q.jobs {
			if j.Status == status && (next.ID == "" || next.CreatedAt > j.CreatedAt || next.CreatedAt == j.CreatedAt && next.ID > j.ID) {
				next = j
			}
		}
		q.mu.Unlock()
		if next.ID == "" {
			select {
			case <-ctx.Done():
				return
			case <-wake:
			}
			continue
		}
		if err := q.process(ctx, next); err != nil {
			log.Print("Could not persist a queue update")
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second * 5):
			}
		}
	}
}

func (q *queue) process(parent context.Context, j job) error {
	p, ok := q.s.load(j.PhotoID)
	if !ok {
		return errors.New("missing photo")
	}
	if j.Status == "importing" {
		ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
		defer cancel()
		var err error
		if p.ImageID == 0 {
			err = q.s.openUpload(ctx, &p)
		}
		if parent.Err() != nil {
			return nil
		}
		q.mu.Lock()
		defer q.mu.Unlock()
		if cur := q.jobs[p.ID]; cur.ID != j.ID || cur.Status != j.Status {
			return nil
		}
		if err != nil {
			j.Status = "failed"
			j.Error = "Darktable could not open this photo. Check the file and retry."
			j.FinishedAt = time.Now().UnixMilli()
			log.Print("Photo import failed")
		} else {
			j.Status = "queued"
			j.Before = len(p.Grades)
			j.Grade = p.CurrentGrade
		}
		return q.save(j)
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Minute)
	defer cancel()
	q.mu.Lock()
	if cur := q.jobs[p.ID]; cur.ID != j.ID || cur.Status != j.Status {
		q.mu.Unlock()
		return nil
	}
	j.Status = "running"
	j.StartedAt = time.Now().UnixMilli()
	j.Attempts++
	if err := q.save(j); err != nil {
		q.mu.Unlock()
		return err
	}
	live := newFeed(j, q.dir)
	live.run.Model = q.s.c.model
	q.live, q.current, q.cancel = live, j.ID, cancel
	q.mu.Unlock()

	count := len(p.Grades)
	err := q.s.gradeJob(ctx, &p, j, live)
	q.mu.Lock()
	defer q.mu.Unlock()
	q.current, q.live, q.cancel = "", nil, nil
	j.FinishedAt = time.Now().UnixMilli()
	switch {
	case err == nil:
		j.Status = "completed"
		j.Result = p.CurrentGrade
		j.Unseen = len(p.Grades) > count
		if !j.Unseen && len(p.Grades) == 1 {
			j.Status = "failed"
			j.Error = "The run finished without a visible grade. Try again or add a style."
		}
	case parent.Err() != nil:
		j.Status = "queued"
	case errors.Is(ctx.Err(), context.Canceled):
		j.Status = "cancelled"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		j.Status = "failed"
		j.Error = "The grade timed out. Retry to continue."
	default:
		log.Print(gradeError(err))
		j.Status = "failed"
		j.Error = gradeError(err)
	}
	live.finish(j)
	return q.save(j)
}
