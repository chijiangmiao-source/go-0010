package app

import (
	"errors"
	"time"

	"radio-transient-dedispersion-review/internal/domain"
	"radio-transient-dedispersion-review/internal/review"
	"radio-transient-dedispersion-review/internal/search"
	"radio-transient-dedispersion-review/internal/store"
)

var (
	ErrQueueFull    = errors.New("queue_full")
	ErrNotFound     = errors.New("not_found")
	ErrTerminalTask = errors.New("terminal_task")
	ErrTimedOut     = errors.New("timed_out")
)

type Service struct {
	store       store.Repository
	searcher    search.Searcher
	clock       Clock
	coordinator *Coordinator
	workers     int
}

func NewService(st store.Repository, searcher search.Searcher, clock Clock, queueCapacity, workers int) *Service {
	if clock == nil {
		clock = SystemClock{}
	}
	if workers < 1 {
		workers = 1
	}
	return &Service{store: st, searcher: searcher, clock: clock, coordinator: NewCoordinator(queueCapacity), workers: workers}
}

func (s *Service) ImportObservation(in domain.ObservationInput) (domain.ObservationVersion, domain.SearchScale, bool, error) {
	return s.ImportObservationWithKey(in, "")
}

func (s *Service) ImportObservationWithKey(in domain.ObservationInput, idempotencyKey string) (domain.ObservationVersion, domain.SearchScale, bool, error) {
	version, scale, err := domain.NormalizeObservation(in, s.clock.Now())
	if err != nil {
		return domain.ObservationVersion{}, domain.SearchScale{}, false, err
	}
	if keyed, ok := s.store.(interface {
		PutObservationWithIdempotency(domain.ObservationVersion, string) (domain.ObservationVersion, bool, error)
	}); ok {
		stored, existed, err := keyed.PutObservationWithIdempotency(version, idempotencyKey)
		return stored, scale, existed, err
	}
	stored, existed, err := s.store.PutObservation(version)
	return stored, scale, existed, err
}

func (s *Service) CreateTask(versionID, idempotencyKey string, deadline time.Time) (store.SearchTask, bool, error) {
	version, ok := s.store.Observation(versionID)
	if !ok {
		return store.SearchTask{}, false, ErrNotFound
	}
	if idempotencyKey == "" {
		idempotencyKey = versionID
	}
	reqHash := requestHash(versionID)
	if existing, ok := s.store.TaskByIdempotency(idempotencyKey); ok {
		if existing.RequestHash != reqHash {
			return store.SearchTask{}, false, store.ConflictError{Code: "idempotency_payload_conflict"}
		}
		return existing, true, nil
	}
	if !s.coordinator.Reserve() {
		return store.SearchTask{}, false, ErrQueueFull
	}
	now := s.clock.Now()
	task := store.SearchTask{
		TaskID:         newTaskID(versionID, idempotencyKey, now),
		VersionID:      versionID,
		IdempotencyKey: idempotencyKey,
		RequestHash:    reqHash,
		State:          store.StateQueued,
		TotalUnits:     domain.SearchScale{DMTrials: len(search.DMTrials(version.Search.DMMin, version.Search.DMMax, version.Search.DMStep)), Widths: len(version.Search.Widths), Beams: len(version.BeamIDs)}.DMTrials * len(version.Search.Widths) * len(version.BeamIDs),
		RunGeneration:  1,
		DeadlineAt:     deadline.UTC(),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	created, existed, err := s.store.CreateTask(task)
	if err != nil || existed {
		s.coordinator.Release()
	}
	return created, existed, err
}

func (s *Service) RunTask(taskID string) (search.Artifact, error) {
	task, ok := s.store.Task(taskID)
	if !ok {
		return search.Artifact{}, ErrNotFound
	}
	if terminal(task.State) {
		return search.Artifact{}, ErrTerminalTask
	}
	if deadlineExpired(task, s.clock.Now()) {
		return search.Artifact{}, s.timeoutTask(task, task.State)
	}
	version, ok := s.store.Observation(task.VersionID)
	if !ok {
		return search.Artifact{}, ErrNotFound
	}
	from := task.State
	task.State = store.StateRunning
	task.UpdatedAt = s.clock.Now()
	if err := s.store.UpdateTask(task, "task_started", from); err != nil {
		return search.Artifact{}, err
	}
	artifact, err := s.searcher.Search(version, task.TaskID, task.RunGeneration, s.workers)
	if err != nil {
		task.State = store.StateFailed
		task.FailureCode = err.Error()
		task.UpdatedAt = s.clock.Now()
		_ = s.store.UpdateTask(task, "task_failed", store.StateRunning)
		s.coordinator.Release()
		return search.Artifact{}, err
	}
	if deadlineExpired(task, s.clock.Now()) {
		return search.Artifact{}, s.timeoutTask(task, store.StateRunning)
	}
	revision := review.BuildRevision(0, artifact, map[string]review.ReviewEvent{}, s.clock.Now())
	task.UpdatedAt = s.clock.Now()
	err = s.store.PutArtifact(task, artifact, revision)
	s.coordinator.Release()
	return artifact, err
}

func (s *Service) CancelTask(taskID string) (store.SearchTask, error) {
	task, ok := s.store.Task(taskID)
	if !ok {
		return store.SearchTask{}, ErrNotFound
	}
	if terminal(task.State) {
		return task, nil
	}
	from := task.State
	task.State = store.StateCancelled
	task.RunGeneration++
	task.UpdatedAt = s.clock.Now()
	err := s.store.UpdateTask(task, "task_cancelled", from)
	s.coordinator.Release()
	return task, err
}

func (s *Service) Task(taskID string) (store.SearchTask, bool) {
	return s.store.Task(taskID)
}

func (s *Service) ClockNow() time.Time {
	return s.clock.Now()
}

func (s *Service) Candidates(taskID string, revisionNo int) (review.HandoffRevision, bool) {
	if revisionNo < 0 {
		if task, ok := s.store.Task(taskID); ok {
			revisionNo = task.CurrentRevision
		}
	}
	return s.store.Revision(taskID, revisionNo)
}

func (s *Service) SubmitReview(taskID string, event review.ReviewEvent) (review.HandoffRevision, error) {
	artifact, ok := s.store.Artifact(taskID)
	if !ok {
		return review.HandoffRevision{}, ErrNotFound
	}
	svc := review.NewService(artifact, s.clock.Now())
	existingEvents := s.store.Reviews(taskID)
	for _, existing := range existingEvents {
		if _, _, err := svc.Submit(existing, existing.OccurredAt); err != nil {
			return review.HandoffRevision{}, err
		}
	}
	revision, stored, err := svc.Submit(event, s.clock.Now())
	if err != nil {
		return review.HandoffRevision{}, err
	}
	for _, existing := range existingEvents {
		if existing.EventID == stored.EventID && existing.PayloadHash == stored.PayloadHash {
			return revision, nil
		}
	}
	if err := s.store.PutReview(taskID, stored, revision); err != nil {
		return review.HandoffRevision{}, err
	}
	return revision, nil
}

func (s *Service) Events(taskID string) []store.OperationEvent {
	return s.store.Events(taskID)
}

func (s *Service) Replay(taskID string, through int64) store.Snapshot {
	return s.store.Replay(taskID, through)
}

func (s *Service) Store() store.Repository {
	return s.store
}

func deadlineExpired(task store.SearchTask, now time.Time) bool {
	return !task.DeadlineAt.IsZero() && !task.DeadlineAt.After(now.UTC())
}

func (s *Service) timeoutTask(task store.SearchTask, from store.TaskState) error {
	task.State = store.StateTimedOut
	task.RunGeneration++
	task.UpdatedAt = s.clock.Now()
	if err := s.store.UpdateTask(task, "task_timed_out", from); err != nil {
		return err
	}
	s.coordinator.Release()
	return ErrTimedOut
}
