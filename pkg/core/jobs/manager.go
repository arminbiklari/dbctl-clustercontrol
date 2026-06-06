package jobs

import (
	"fmt"
	"sync"
	"time"
)

// Status represents the lifecycle state of an async job.
type Status string

const (
	StatusPending  Status = "pending"
	StatusRunning  Status = "running"
	StatusDone     Status = "done"
	StatusFailed   Status = "failed"
	StatusCanceled Status = "canceled"
)

// Job tracks a single long-running database operation.
type Job struct {
	ID         string     `json:"id"`
	Type       string     `json:"type"` // e.g. "change_master", "create_user"
	Cluster    string     `json:"cluster"`
	Status     Status     `json:"status"`
	StartedAt  time.Time  `json:"started_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Steps      []Step     `json:"steps"`
	Error      string     `json:"error,omitempty"`
	Result     any        `json:"result,omitempty"`
}

// Step is one logged step within a job.
type Step struct {
	Number    int       `json:"number"`
	Name      string    `json:"name"`
	Target    string    `json:"target,omitempty"`
	Status    string    `json:"status"` // "ok", "failed", "running"
	Detail    string    `json:"detail,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// Persister writes job state through to durable storage so history survives
// daemon restarts. Save/Update/SaveStep are best-effort (implementations log
// their own errors); LoadJobs is used once at startup to hydrate the cache.
type Persister interface {
	SaveJob(job *Job)
	UpdateJob(job *Job)
	SaveStep(jobID string, step Step)
	LoadJobs(limit int) ([]*Job, error)
	DeleteJob(id string)
}

// Manager stores and manages jobs. When constructed with a Persister it writes
// every mutation through to durable storage and hydrates from it on startup,
// so job history is retained across restarts. Without one it is purely in-memory.
type Manager struct {
	mu        sync.RWMutex
	jobs      map[string]*Job
	seq       int
	persister Persister
}

// NewManager creates an in-memory job manager (no persistence).
func NewManager() *Manager {
	return &Manager{jobs: make(map[string]*Job)}
}

// NewManagerWithStore creates a job manager that persists through to p and
// hydrates its cache from the most recent persisted jobs.
func NewManagerWithStore(p Persister) *Manager {
	m := &Manager{jobs: make(map[string]*Job), persister: p}
	if p != nil {
		if loaded, err := p.LoadJobs(200); err == nil {
			for _, j := range loaded {
				m.jobs[j.ID] = j
				if n := seqFromID(j.ID); n > m.seq {
					m.seq = n
				}
			}
		}
	}
	return m
}

// Create registers a new job and returns it.
func (m *Manager) Create(jobType, cluster string) *Job {
	m.mu.Lock()
	m.seq++
	job := &Job{
		ID:        fmt.Sprintf("job-%06d", m.seq),
		Type:      jobType,
		Cluster:   cluster,
		Status:    StatusPending,
		StartedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	m.jobs[job.ID] = job
	m.mu.Unlock()

	if m.persister != nil {
		m.persister.SaveJob(job)
	}
	return job
}

// Get retrieves a job by ID (nil if not found).
func (m *Manager) Get(id string) *Job {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.jobs[id]
}

// List returns all jobs, newest first.
func (m *Manager) List() []*Job {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := make([]*Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		list = append(list, j)
	}
	// Sort newest first by ID (which is monotonically increasing)
	for i := 0; i < len(list)-1; i++ {
		for j := i + 1; j < len(list); j++ {
			if list[i].ID < list[j].ID {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	return list
}

// Start marks a job as running.
func (m *Manager) Start(id string) {
	m.mu.Lock()
	j := m.jobs[id]
	if j != nil {
		j.Status = StatusRunning
		j.UpdatedAt = time.Now()
	}
	m.mu.Unlock()

	if j != nil && m.persister != nil {
		m.persister.UpdateJob(j)
	}
}

// AddStep appends a step result to the job.
func (m *Manager) AddStep(id string, step Step) {
	m.mu.Lock()
	j := m.jobs[id]
	if j != nil {
		step.Timestamp = time.Now()
		j.Steps = append(j.Steps, step)
		j.UpdatedAt = time.Now()
	}
	m.mu.Unlock()

	if j != nil && m.persister != nil {
		m.persister.SaveStep(id, step)
	}
}

// Complete marks the job as done with an optional result payload.
func (m *Manager) Complete(id string, result any) {
	m.mu.Lock()
	j := m.jobs[id]
	if j != nil {
		j.Status = StatusDone
		now := time.Now()
		j.FinishedAt = &now
		j.UpdatedAt = now
		j.Result = result
	}
	m.mu.Unlock()

	if j != nil && m.persister != nil {
		m.persister.UpdateJob(j)
	}
}

// Fail marks the job as failed with an error message.
func (m *Manager) Fail(id string, err error) {
	m.mu.Lock()
	j := m.jobs[id]
	if j != nil {
		j.Status = StatusFailed
		now := time.Now()
		j.FinishedAt = &now
		j.UpdatedAt = now
		if err != nil {
			j.Error = err.Error()
		}
	}
	m.mu.Unlock()

	if j != nil && m.persister != nil {
		m.persister.UpdateJob(j)
	}
}

// Delete removes a job from the in-memory cache and persisted storage.
// Returns false if the job does not exist or is actively running.
// Pending (never-started) and all finished jobs can be deleted.
func (m *Manager) Delete(id string) bool {
	m.mu.Lock()
	j := m.jobs[id]
	if j == nil || j.Status == StatusRunning {
		m.mu.Unlock()
		return false
	}
	delete(m.jobs, id)
	m.mu.Unlock()

	if m.persister != nil {
		m.persister.DeleteJob(id)
	}
	return true
}

// SweepStaleJobs marks orphaned jobs as failed. Jobs still in pending state
// after maxPending, or still running after maxRunning, are considered stale
// (e.g., left over from a server restart). Returns the number of jobs swept.
func (m *Manager) SweepStaleJobs(maxPending, maxRunning time.Duration) int {
	now := time.Now()
	m.mu.Lock()
	var stale []*Job
	for _, j := range m.jobs {
		switch j.Status {
		case StatusPending:
			if now.Sub(j.StartedAt) > maxPending {
				stale = append(stale, j)
			}
		case StatusRunning:
			if now.Sub(j.StartedAt) > maxRunning {
				stale = append(stale, j)
			}
		}
	}
	for _, j := range stale {
		j.Status = StatusFailed
		fin := now
		j.FinishedAt = &fin
		j.UpdatedAt = now
		j.Error = "job timed out (server restart or context lost)"
	}
	m.mu.Unlock()

	for _, j := range stale {
		if m.persister != nil {
			m.persister.UpdateJob(j)
		}
	}
	return len(stale)
}

// DeleteAll removes every non-running job whose status is in the provided set.
// Omit the set to delete all non-running jobs (pending, done, failed, canceled).
// Returns the count of removed jobs.
func (m *Manager) DeleteAll(statuses ...Status) int {
	allowed := map[Status]bool{
		StatusPending:  true,
		StatusDone:     true,
		StatusFailed:   true,
		StatusCanceled: true,
	}
	if len(statuses) > 0 {
		allowed = make(map[Status]bool, len(statuses))
		for _, s := range statuses {
			allowed[s] = true
		}
	}

	m.mu.Lock()
	var toDelete []string
	for id, j := range m.jobs {
		if allowed[j.Status] {
			toDelete = append(toDelete, id)
		}
	}
	for _, id := range toDelete {
		delete(m.jobs, id)
	}
	m.mu.Unlock()

	for _, id := range toDelete {
		if m.persister != nil {
			m.persister.DeleteJob(id)
		}
	}
	return len(toDelete)
}

// seqFromID extracts the numeric suffix from a "job-000123" ID (0 if unparsable).
func seqFromID(id string) int {
	var n int
	if _, err := fmt.Sscanf(id, "job-%06d", &n); err != nil {
		return 0
	}
	return n
}
