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
	"strconv"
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

// Before includes Base. Refining an existing edit is interactive work,
// even when starting over from Base. The count survives queue recovery.
func (j job) followUp() bool { return j.Before > 1 }

type libraryPhoto struct {
	photo
	Job       *job `json:"job,omitempty"`
	Rendering bool `json:"rendering,omitempty"`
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
	return libraryPhoto{photo: p, Job: j, Rendering: s.queue.rendering(p)}
}

type queue struct {
	s              *server
	dir            string
	mu, uploadMu   sync.Mutex
	jobs           map[string]job
	imports, ready chan struct{}
	workers        sync.WaitGroup
	batchLimit     int
	running        map[string]activeGrade // keyed by job ID
	warm           chan struct{}
	pendingJPEGs   []gradeImage
	warming        map[gradeImage]bool
}

type activeGrade struct {
	cancel context.CancelFunc
	live   *feed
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
	limit := 3
	if value := os.Getenv("DT_GRADE_CONCURRENCY"); value != "" {
		var err error
		if limit, err = strconv.Atoi(value); err != nil || limit < 1 {
			return errors.New("DT_GRADE_CONCURRENCY must be a positive integer")
		}
	}
	q := &queue{
		s: s, dir: filepath.Join(s.state, "jobs"), jobs: make(map[string]job),
		imports: make(chan struct{}, 1), ready: make(chan struct{}, 1),
		batchLimit: limit, running: make(map[string]activeGrade),
		warm: make(chan struct{}, 1), warming: make(map[gradeImage]bool),
	}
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
		// Recover a cache fill interrupted after the grade was committed.
		if j.Status == "completed" {
			q.enqueueJPEG(p)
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
	q.workers.Go(func() { q.warmJPEGs(ctx) })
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
	prev := q.jobs[j.PhotoID]
	q.jobs[j.PhotoID] = j
	q.s.revision.Add(1)
	var wake chan struct{}
	switch {
	case j.Status == "importing":
		wake = q.imports
	case j.Status == "queued" || prev.Status == "running":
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
	if run, ok := q.running[j.ID]; ok {
		run.cancel()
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

// One dispatcher claims each job before launching its turn. Full batch
// slots never prevent a follow-up from starting, or delay imports.
func (q *queue) next(status string) job {
	q.mu.Lock()
	defer q.mu.Unlock()
	var batch, follow job
	busy := 0
	for _, j := range q.jobs {
		if j.Status == "running" && !j.followUp() {
			busy++
		}
		if j.Status != status {
			continue
		}
		next := &batch
		if j.followUp() {
			next = &follow
		}
		if next.ID == "" || j.CreatedAt < next.CreatedAt || j.CreatedAt == next.CreatedAt && j.ID < next.ID {
			*next = j
		}
	}
	if follow.ID != "" {
		return follow
	}
	if status == "queued" && busy >= q.batchLimit {
		return job{}
	}
	return batch
}

func (q *queue) loop(ctx context.Context, status string, wake chan struct{}) {
	for ctx.Err() == nil {
		next := q.next(status)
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
	q.mu.Lock()
	defer q.mu.Unlock()
	if cur := q.jobs[p.ID]; cur.ID != j.ID || cur.Status != "queued" || parent.Err() != nil {
		return nil
	}
	j.Status = "running"
	j.StartedAt = time.Now().UnixMilli()
	j.Attempts++
	if err := q.save(j); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Minute)
	live := newFeed(j, q.dir)
	live.run.Model = q.s.c.model
	q.running[j.ID] = activeGrade{cancel: cancel, live: live}
	q.workers.Go(func() {
		defer cancel()
		q.runGrade(parent, ctx, p, j, live)
	})
	return nil
}

func (q *queue) runGrade(parent, ctx context.Context, p photo, j job, live *feed) {
	count := len(p.Grades)
	err := q.s.gradeJob(ctx, &p, j, live)
	q.mu.Lock()
	defer q.mu.Unlock()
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
	// Retry the durable update, never the entire edit, after a storage error.
	for q.save(j) != nil {
		log.Print("Could not persist grade completion")
		q.mu.Unlock()
		select {
		case <-parent.Done():
		case <-time.After(5 * time.Second):
		}
		q.mu.Lock()
		if parent.Err() != nil {
			break
		}
	}
	delete(q.running, j.ID)
	live.finish(j)
}
