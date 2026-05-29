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
	ID        string    `json:"id"`
	Type      string    `json:"type"`        // e.g. "change_master", "create_user"
	Cluster   string    `json:"cluster"`
	Status    Status    `json:"status"`
	StartedAt time.Time `json:"started_at"`
	UpdatedAt time.Time `json:"updated_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Steps     []Step    `json:"steps"`
	Error     string    `json:"error,omitempty"`
	Result    any       `json:"result,omitempty"`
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

// Manager stores and manages in-memory jobs.
// In future phases this can be backed by a database for persistence across restarts.
type Manager struct {
	mu   sync.RWMutex
	jobs map[string]*Job
	seq  int
}

// NewManager creates an in-memory job manager.
func NewManager() *Manager {
	return &Manager{jobs: make(map[string]*Job)}
}

// Create registers a new job and returns it.
func (m *Manager) Create(jobType, cluster string) *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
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
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		j.Status = StatusRunning
		j.UpdatedAt = time.Now()
	}
}

// AddStep appends a step result to the job.
func (m *Manager) AddStep(id string, step Step) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		step.Timestamp = time.Now()
		j.Steps = append(j.Steps, step)
		j.UpdatedAt = time.Now()
	}
}

// Complete marks the job as done with an optional result payload.
func (m *Manager) Complete(id string, result any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		j.Status = StatusDone
		now := time.Now()
		j.FinishedAt = &now
		j.UpdatedAt = now
		j.Result = result
	}
}

// Fail marks the job as failed with an error message.
func (m *Manager) Fail(id string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		j.Status = StatusFailed
		now := time.Now()
		j.FinishedAt = &now
		j.UpdatedAt = now
		if err != nil {
			j.Error = err.Error()
		}
	}
}
