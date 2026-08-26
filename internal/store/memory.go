package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"

	"radio-transient-dedispersion-review/internal/domain"
	"radio-transient-dedispersion-review/internal/review"
	"radio-transient-dedispersion-review/internal/search"
)

type MemoryStore struct {
	mu                     sync.Mutex
	versions               map[string]domain.ObservationVersion
	observationIdempotency map[string]string
	tasks                  map[string]SearchTask
	idempotency            map[string]string
	artifacts              map[string]search.Artifact
	reviews                map[string][]review.ReviewEvent
	revisions              map[string][]review.HandoffRevision
	events                 []OperationEvent
	nextSeq                int64
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		versions:               map[string]domain.ObservationVersion{},
		observationIdempotency: map[string]string{},
		tasks:                  map[string]SearchTask{},
		idempotency:            map[string]string{},
		artifacts:              map[string]search.Artifact{},
		reviews:                map[string][]review.ReviewEvent{},
		revisions:              map[string][]review.HandoffRevision{},
	}
}

func NewMemoryStoreFromSnapshot(snapshot Snapshot) *MemoryStore {
	st := NewMemoryStore()
	st.versions = cloneMap(snapshot.Versions)
	st.observationIdempotency = cloneMap(snapshot.ObservationIdempotency)
	st.tasks = cloneMap(snapshot.Tasks)
	st.artifacts = cloneMap(snapshot.Artifacts)
	st.reviews = cloneSliceMap(snapshot.Reviews)
	st.revisions = cloneSliceMap(snapshot.Revisions)
	st.events = append([]OperationEvent(nil), snapshot.Events...)
	for _, task := range st.tasks {
		if task.IdempotencyKey != "" {
			st.idempotency[task.IdempotencyKey] = task.TaskID
		}
	}
	for _, event := range st.events {
		if event.Sequence > st.nextSeq {
			st.nextSeq = event.Sequence
		}
	}
	return st
}

func (s *MemoryStore) PutObservation(version domain.ObservationVersion) (domain.ObservationVersion, bool, error) {
	return s.PutObservationWithIdempotency(version, "")
}

func (s *MemoryStore) PutObservationWithIdempotency(version domain.ObservationVersion, idempotencyKey string) (domain.ObservationVersion, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if idempotencyKey != "" {
		if existingID, ok := s.observationIdempotency[idempotencyKey]; ok {
			existing, found := s.versions[existingID]
			if found && existing.ContentHash == version.ContentHash {
				return existing, true, nil
			}
			return domain.ObservationVersion{}, false, ConflictError{Code: "observation_idempotency_payload_conflict"}
		}
	}
	if existing, ok := s.versions[version.VersionID]; ok {
		if idempotencyKey != "" {
			s.observationIdempotency[idempotencyKey] = existing.VersionID
		}
		return existing, true, nil
	}
	s.versions[version.VersionID] = version
	if idempotencyKey != "" {
		s.observationIdempotency[idempotencyKey] = version.VersionID
	}
	return version, false, nil
}

func (s *MemoryStore) Observation(versionID string) (domain.ObservationVersion, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.versions[versionID]
	return v, ok
}

func (s *MemoryStore) TaskByIdempotency(idempotencyKey string) (SearchTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	taskID, ok := s.idempotency[idempotencyKey]
	if !ok {
		return SearchTask{}, false
	}
	task, ok := s.tasks[taskID]
	return task, ok
}

func (s *MemoryStore) CreateTask(task SearchTask) (SearchTask, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existingID, ok := s.idempotency[task.IdempotencyKey]; ok {
		existing := s.tasks[existingID]
		if existing.RequestHash != task.RequestHash {
			return SearchTask{}, false, ConflictError{Code: "idempotency_payload_conflict"}
		}
		return existing, true, nil
	}
	s.tasks[task.TaskID] = task
	s.idempotency[task.IdempotencyKey] = task.TaskID
	s.appendLocked(OperationEvent{
		TaskID:        task.TaskID,
		EventType:     "task_created",
		ToState:       task.State,
		RunGeneration: task.RunGeneration,
		PayloadDigest: digestJSON(task),
		OccurredAt:    task.CreatedAt,
	})
	return task, false, nil
}

func (s *MemoryStore) Task(taskID string) (SearchTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[taskID]
	return task, ok
}

func (s *MemoryStore) UpdateTask(task SearchTask, eventType string, from TaskState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[task.TaskID] = task
	s.appendLocked(OperationEvent{
		TaskID:        task.TaskID,
		EventType:     eventType,
		FromState:     from,
		ToState:       task.State,
		FailureCode:   task.FailureCode,
		RunGeneration: task.RunGeneration,
		RevisionNo:    task.CurrentRevision,
		PayloadDigest: digestJSON(task),
		OccurredAt:    task.UpdatedAt,
	})
	return nil
}

func (s *MemoryStore) PutArtifact(task SearchTask, artifact search.Artifact, revision review.HandoffRevision) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.tasks[task.TaskID]
	if !ok || current.State != StateRunning || current.RunGeneration != artifact.RunGeneration {
		return ConflictError{Code: "stale_generation"}
	}
	task.State = StateCompleted
	task.CompletedUnits = task.TotalUnits
	task.CurrentRevision = revision.RevisionNo
	s.tasks[task.TaskID] = task
	s.artifacts[task.TaskID] = artifact
	s.revisions[task.TaskID] = []review.HandoffRevision{revision}
	s.appendLocked(OperationEvent{
		TaskID:        task.TaskID,
		EventType:     "search_completed",
		FromState:     StateRunning,
		ToState:       StateCompleted,
		RunGeneration: task.RunGeneration,
		RevisionNo:    revision.RevisionNo,
		PayloadDigest: artifact.ScientificDigest,
		OccurredAt:    task.UpdatedAt,
	})
	return nil
}

func (s *MemoryStore) Artifact(taskID string) (search.Artifact, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	artifact, ok := s.artifacts[taskID]
	return artifact, ok
}

func (s *MemoryStore) PutReview(taskID string, event review.ReviewEvent, revision review.HandoffRevision) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reviews[taskID] = append(s.reviews[taskID], event)
	s.revisions[taskID] = append(s.revisions[taskID], revision)
	task := s.tasks[taskID]
	task.CurrentRevision = revision.RevisionNo
	s.tasks[taskID] = task
	s.appendLocked(OperationEvent{
		TaskID:        taskID,
		EventType:     "review_submitted",
		RunGeneration: task.RunGeneration,
		RevisionNo:    revision.RevisionNo,
		PayloadDigest: event.PayloadHash,
		OccurredAt:    event.OccurredAt,
	})
	return nil
}

func (s *MemoryStore) Reviews(taskID string) []review.ReviewEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]review.ReviewEvent(nil), s.reviews[taskID]...)
}

func (s *MemoryStore) Revision(taskID string, no int) (review.HandoffRevision, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	revisions := s.revisions[taskID]
	if no < 0 || no >= len(revisions) {
		return review.HandoffRevision{}, false
	}
	return revisions[no], true
}

func (s *MemoryStore) Events(taskID string) []OperationEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []OperationEvent
	for _, event := range s.events {
		if event.TaskID == taskID {
			out = append(out, event)
		}
	}
	return out
}

func (s *MemoryStore) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Snapshot{
		Versions:               cloneMap(s.versions),
		ObservationIdempotency: cloneMap(s.observationIdempotency),
		Tasks:                  cloneMap(s.tasks),
		Artifacts:              cloneMap(s.artifacts),
		Reviews:                cloneSliceMap(s.reviews),
		Revisions:              cloneSliceMap(s.revisions),
		Events:                 append([]OperationEvent(nil), s.events...),
	}
}

func (s *MemoryStore) appendLocked(event OperationEvent) {
	s.nextSeq++
	event.Sequence = s.nextSeq
	s.events = append(s.events, event)
}

func digestJSON(v any) string {
	payload, _ := json.Marshal(v)
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func cloneMap[T any](in map[string]T) map[string]T {
	out := make(map[string]T, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneSliceMap[T any](in map[string][]T) map[string][]T {
	out := make(map[string][]T, len(in))
	for k, v := range in {
		out[k] = append([]T(nil), v...)
	}
	return out
}
