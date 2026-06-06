package domain

import "time"

// JobStatus represents the lifecycle state of an async job.
type JobStatus string

const (
	JobStatusPending  JobStatus = "pending"
	JobStatusRunning  JobStatus = "running"
	JobStatusDone     JobStatus = "done"
	JobStatusFailed   JobStatus = "failed"
	JobStatusCanceled JobStatus = "canceled"
)

// Job tracks a single long-running database operation.
type Job struct {
	ID         string
	Type       string // e.g. "change_master", "create_user"
	Cluster    string
	Status     JobStatus
	StartedAt  time.Time
	UpdatedAt  time.Time
	FinishedAt *time.Time
	Steps      []JobStep
	Error      string
	Result     any
}

// JobStep is one logged step within a job.
type JobStep struct {
	Number    int
	Name      string
	Target    string
	Status    string // "ok", "failed", "running"
	Detail    string
	Timestamp time.Time
}
