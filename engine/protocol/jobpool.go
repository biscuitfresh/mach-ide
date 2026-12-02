package protocol

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// JobStatus represents the lifecycle state of a background Engine job.
type JobStatus string

const (
	JobQueued    JobStatus = "queued"
	JobRunning   JobStatus = "running"
	JobCompleted JobStatus = "completed"
	JobCancelled JobStatus = "cancelled"
	JobFailed    JobStatus = "failed"
)

// JobInfo is a JSON-serializable snapshot of a background Engine job.
type JobInfo struct {
	ID              string    `json:"id"`
	Kind            string    `json:"kind"`
	Label           string    `json:"label"`
	Status          JobStatus `json:"status"`
	Progress        float64   `json:"progress"`
	Error           string    `json:"error,omitempty"`
	StartedAt       time.Time `json:"startedAt"`
	FinishedAt      time.Time `json:"finishedAt,omitempty"`
	CancelLatencyMs float64   `json:"cancelLatencyMs,omitempty"`
}

// JobFunc is executed inside a JobPool worker. Implementations should check
// tok.IsCancelled() periodically and exit promptly when cancelled.
type JobFunc func(tok *CancelToken, report func(progress float64)) error

type jobRecord struct {
	info        JobInfo
	tok         *CancelToken
	done        chan struct{}
	cancelReqAt time.Time
}

// JobPool runs bounded background Engine work (indexing, scanning, diagnostics)
// with cooperative CancelToken cancellation and exact cancellation telemetry.
type JobPool struct {
	mu      sync.RWMutex
	sem     chan struct{}
	jobs    map[string]*jobRecord
	order   []string
	nextSeq atomic.Uint64
	closed  atomic.Bool
	wg      sync.WaitGroup
}

const maxRetainedJobs = 100

// NewJobPool creates a JobPool allowing up to maxWorkers concurrent jobs.
func NewJobPool(maxWorkers int) *JobPool {
	if maxWorkers < 1 {
		maxWorkers = 1
	}
	if maxWorkers > 32 {
		maxWorkers = 32
	}
	return &JobPool{
		sem:  make(chan struct{}, maxWorkers),
		jobs: make(map[string]*jobRecord),
	}
}

// Submit schedules fn on the pool and returns its initial JobInfo snapshot.
func (p *JobPool) Submit(kind, label string, fn JobFunc) JobInfo {
	seq := p.nextSeq.Add(1)
	id := fmt.Sprintf("job-%d", seq)
	now := time.Now().UTC()
	rec := &jobRecord{
		info: JobInfo{
			ID:        id,
			Kind:      kind,
			Label:     label,
			Status:    JobQueued,
			StartedAt: now,
		},
		tok:  NewCancelToken(),
		done: make(chan struct{}),
	}

	if p.closed.Load() {
		rec.info.Status = JobCancelled
		rec.info.FinishedAt = now
		close(rec.done)
		return rec.info
	}

	p.mu.Lock()
	p.jobs[id] = rec
	p.order = append(p.order, id)
	p.pruneLocked()
	p.mu.Unlock()

	initialInfo := rec.info
	p.wg.Add(1)
	go p.runJob(rec, fn)
	return initialInfo
}

func (p *JobPool) runJob(rec *jobRecord, fn JobFunc) {
	defer p.wg.Done()
	defer close(rec.done)

	// Acquire worker slot while remaining responsive to cancellation.
	acquired := false
	for !acquired {
		if rec.tok.IsCancelled() || p.closed.Load() {
			p.finishJob(rec, JobCancelled, nil)
			return
		}
		select {
		case p.sem <- struct{}{}:
			acquired = true
		default:
			time.Sleep(500 * time.Microsecond)
		}
	}
	defer func() { <-p.sem }()

	if rec.tok.IsCancelled() || p.closed.Load() {
		p.finishJob(rec, JobCancelled, nil)
		return
	}

	p.mu.Lock()
	rec.info.Status = JobRunning
	p.mu.Unlock()

	report := func(progress float64) {
		if progress < 0 {
			progress = 0
		}
		if progress > 1 {
			progress = 1
		}
		p.mu.Lock()
		rec.info.Progress = progress
		p.mu.Unlock()
	}

	var runErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				runErr = fmt.Errorf("job panic: %v", r)
			}
		}()
		runErr = fn(rec.tok, report)
	}()

	switch {
	case rec.tok.IsCancelled():
		p.finishJob(rec, JobCancelled, nil)
	case runErr != nil:
		p.finishJob(rec, JobFailed, runErr)
	default:
		p.mu.Lock()
		rec.info.Progress = 1.0
		p.mu.Unlock()
		p.finishJob(rec, JobCompleted, nil)
	}
}

func (p *JobPool) finishJob(rec *jobRecord, status JobStatus, err error) {
	finished := time.Now().UTC()
	p.mu.Lock()
	rec.info.Status = status
	rec.info.FinishedAt = finished
	if err != nil {
		rec.info.Error = err.Error()
	}
	if !rec.cancelReqAt.IsZero() {
		rec.info.CancelLatencyMs = float64(time.Since(rec.cancelReqAt).Microseconds()) / 1000.0
	}
	p.mu.Unlock()
}

// Cancel triggers cooperative cancellation on job id.
func (p *JobPool) Cancel(id string) (JobInfo, bool) {
	p.mu.Lock()
	rec, ok := p.jobs[id]
	if !ok {
		p.mu.Unlock()
		return JobInfo{}, false
	}
	if rec.cancelReqAt.IsZero() {
		rec.cancelReqAt = time.Now()
	}
	rec.tok.Cancel()
	info := rec.info
	p.mu.Unlock()
	return info, true
}

// Wait blocks until job id finishes or timeout elapses.
func (p *JobPool) Wait(id string, timeout time.Duration) (JobInfo, bool) {
	p.mu.RLock()
	rec, ok := p.jobs[id]
	p.mu.RUnlock()
	if !ok {
		return JobInfo{}, false
	}
	if timeout <= 0 {
		<-rec.done
	} else {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-rec.done:
		case <-timer.C:
		}
	}
	p.mu.RLock()
	info := rec.info
	p.mu.RUnlock()
	return info, true
}

// Get returns the latest JobInfo snapshot for id.
func (p *JobPool) Get(id string) (JobInfo, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	rec, ok := p.jobs[id]
	if !ok {
		return JobInfo{}, false
	}
	return rec.info, true
}

// List returns all tracked jobs in reverse submission order (newest first).
func (p *JobPool) List() []JobInfo {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]JobInfo, 0, len(p.order))
	for i := len(p.order) - 1; i >= 0; i-- {
		if rec, ok := p.jobs[p.order[i]]; ok {
			out = append(out, rec.info)
		}
	}
	return out
}

// Close cancels all active jobs and waits for every worker goroutine to exit.
func (p *JobPool) Close() {
	p.closed.Store(true)
	p.mu.Lock()
	for _, rec := range p.jobs {
		rec.tok.Cancel()
	}
	p.mu.Unlock()
	p.wg.Wait()
}

func (p *JobPool) pruneLocked() {
	if len(p.order) <= maxRetainedJobs {
		return
	}
	kept := make([]string, 0, len(p.order))
	excess := len(p.order) - maxRetainedJobs
	for _, id := range p.order {
		rec := p.jobs[id]
		if excess > 0 && rec != nil && rec.info.Status != JobQueued && rec.info.Status != JobRunning {
			delete(p.jobs, id)
			excess--
			continue
		}
		kept = append(kept, id)
	}
	p.order = kept
}
