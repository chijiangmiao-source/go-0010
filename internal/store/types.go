package store

import (
	"time"

	"radio-transient-dedispersion-review/internal/domain"
	"radio-transient-dedispersion-review/internal/review"
	"radio-transient-dedispersion-review/internal/search"
)

type TaskState string

const (
	StateQueued      TaskState = "queued"
	StateRunning     TaskState = "running"
	StateCompleted   TaskState = "completed"
	StateCancelled   TaskState = "cancelled"
	StateTimedOut    TaskState = "timed_out"
	StateFailed      TaskState = "failed"
	StateInterrupted TaskState = "interrupted"
)

type SearchTask struct {
	TaskID          string    `json:"task_id"`
	VersionID       string    `json:"version_id"`
	IdempotencyKey  string    `json:"idempotency_key"`
	RequestHash     string    `json:"request_hash"`
	State           TaskState `json:"state"`
	CompletedUnits  int       `json:"completed_units"`
	TotalUnits      int       `json:"total_units"`
	RunGeneration   int       `json:"run_generation"`
	DeadlineAt      time.Time `json:"deadline_at"`
	CurrentRevision int       `json:"current_revision"`
	FailureCode     string    `json:"failure_code,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type OperationEvent struct {
	Sequence        int64     `json:"sequence"`
	TaskID          string    `json:"task_id"`
	EventType       string    `json:"event_type"`
	FromState       TaskState `json:"from_state,omitempty"`
	ToState         TaskState `json:"to_state,omitempty"`
	FailureCode     string    `json:"failure_code,omitempty"`
	RunGeneration   int       `json:"run_generation"`
	RevisionNo      int       `json:"revision_no"`
	PayloadDigest   string    `json:"payload_digest"`
	BusinessPayload []byte    `json:"business_payload,omitempty"`
	OccurredAt      time.Time `json:"occurred_at"`
}

type Snapshot struct {
	Versions               map[string]domain.ObservationVersion `json:"versions"`
	ObservationIdempotency map[string]string                    `json:"observation_idempotency,omitempty"`
	Tasks                  map[string]SearchTask                `json:"tasks"`
	Artifacts              map[string]search.Artifact           `json:"artifacts"`
	Reviews                map[string][]review.ReviewEvent      `json:"reviews"`
	Revisions              map[string][]review.HandoffRevision  `json:"revisions"`
	Events                 []OperationEvent                     `json:"events"`
}

type Repository interface {
	PutObservation(version domain.ObservationVersion) (domain.ObservationVersion, bool, error)
	Observation(versionID string) (domain.ObservationVersion, bool)
	TaskByIdempotency(idempotencyKey string) (SearchTask, bool)
	CreateTask(task SearchTask) (SearchTask, bool, error)
	Task(taskID string) (SearchTask, bool)
	UpdateTask(task SearchTask, eventType string, from TaskState) error
	PutArtifact(task SearchTask, artifact search.Artifact, revision review.HandoffRevision) error
	Artifact(taskID string) (search.Artifact, bool)
	PutReview(taskID string, event review.ReviewEvent, revision review.HandoffRevision) error
	Reviews(taskID string) []review.ReviewEvent
	Revision(taskID string, no int) (review.HandoffRevision, bool)
	Events(taskID string) []OperationEvent
	Snapshot() Snapshot
	Replay(taskID string, throughSequence int64) Snapshot
	Recover(now time.Time) []SearchTask
}

type ConflictError struct {
	Code string
}

func (e ConflictError) Error() string { return e.Code }
