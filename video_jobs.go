package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// A feature-length encode can exceed an MCP client's per-call deadline.
// Short exports return normally. Longer ones stay owned by this stdio
// server, and a follow-up dt_call waits without re-encoding the clip.
type videoJobs struct {
	mu     sync.Mutex
	next   int
	active map[int]*videoJob
	wait   time.Duration
}

type videoJob struct {
	id, clip int
	cancel   context.CancelFunc
	done     chan struct{}
	res      result
	err      error
}

func (q *videoJobs) start(ctx context.Context, clip int, run func(context.Context) (result, error)) (result, error) {
	jobCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	q.mu.Lock()
	if q.active == nil {
		q.active = make(map[int]*videoJob)
	}
	q.next++
	j := &videoJob{id: q.next, clip: clip, cancel: cancel, done: make(chan struct{})}
	q.active[j.id] = j
	q.mu.Unlock()
	go func() {
		defer close(j.done)
		defer cancel()
		j.res, j.err = run(jobCtx)
	}()
	return q.waitFor(ctx, j)
}

func (q *videoJobs) status(ctx context.Context, clip int, p object) (result, error) {
	if err := checkKeys(p, "job cancel"); err != nil {
		return result{}, err
	}
	id, ok := p["job"].(float64)
	if !ok || !whole(id, 1) {
		return result{}, errors.New("use the job number returned by export")
	}
	q.mu.Lock()
	j := q.active[int(id)]
	q.mu.Unlock()
	if j == nil || j.clip != clip {
		return result{}, errors.New("no such pending export for this video in this MCP session")
	}
	if v, ok := p["cancel"]; ok {
		cancel, ok := v.(bool)
		if !ok {
			return result{}, errors.New("cancel must be boolean")
		}
		if cancel {
			j.cancel()
		}
	}
	return q.waitFor(ctx, j)
}

func (q *videoJobs) waitFor(ctx context.Context, j *videoJob) (result, error) {
	select {
	case <-j.done:
	case <-ctx.Done():
		j.cancel()
		<-j.done
	case <-time.After(q.wait):
		return result{data: object{"state": "rendering", "imgid": j.clip, "job": j.id, "next": fmt.Sprintf("Wait for completion with dt_call action=video_status, imgid=%d, params={\"job\":%d}.", j.clip, j.id)}}, nil
	}
	q.mu.Lock()
	delete(q.active, j.id)
	q.mu.Unlock()
	return j.res, j.err
}

func (q *videoJobs) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.active {
		j.cancel()
	}
	for _, j := range q.active {
		<-j.done
	}
}
