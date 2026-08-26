package store

import (
	"sort"

	"radio-transient-dedispersion-review/internal/domain"
	"radio-transient-dedispersion-review/internal/review"
	"radio-transient-dedispersion-review/internal/search"
)

func (s *MemoryStore) Replay(taskID string, throughSequence int64) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Snapshot{
		Versions:               map[string]domain.ObservationVersion{},
		ObservationIdempotency: map[string]string{},
		Tasks:                  map[string]SearchTask{},
		Artifacts:              map[string]search.Artifact{},
		Reviews:                map[string][]review.ReviewEvent{},
		Revisions:              map[string][]review.HandoffRevision{},
	}
	events := s.replayEventsLocked(taskID, throughSequence)
	out.Events = events
	current, known := s.tasks[taskID]
	if !known || len(events) == 0 {
		return out
	}
	if version, ok := s.versions[current.VersionID]; ok {
		out.Versions[version.VersionID] = version
		for key, versionID := range s.observationIdempotency {
			if versionID == version.VersionID {
				out.ObservationIdempotency[key] = versionID
			}
		}
	}
	task, includeTask := replayTaskState(current, events)
	if !includeTask {
		return out
	}
	out.Tasks[taskID] = task
	if !hasEvent(events, "search_completed") {
		return out
	}
	if artifact, ok := s.artifacts[taskID]; ok {
		out.Artifacts[taskID] = artifact
	}
	maxRevision := maxReplayRevision(events)
	if maxRevision >= 0 {
		revisions := s.revisions[taskID]
		if maxRevision >= len(revisions) {
			maxRevision = len(revisions) - 1
		}
		if maxRevision >= 0 {
			out.Revisions[taskID] = append([]review.HandoffRevision(nil), revisions[:maxRevision+1]...)
		}
	}
	out.Reviews[taskID] = replayReviewsLocked(s.reviews[taskID], events)
	return out
}

func (s *MemoryStore) replayEventsLocked(taskID string, throughSequence int64) []OperationEvent {
	events := make([]OperationEvent, 0, len(s.events))
	for _, event := range s.events {
		if event.TaskID == taskID && (throughSequence == 0 || event.Sequence <= throughSequence) {
			events = append(events, event)
		}
	}
	sort.Slice(events, func(i, j int) bool { return events[i].Sequence < events[j].Sequence })
	return events
}

func replayTaskState(current SearchTask, events []OperationEvent) (SearchTask, bool) {
	task := current
	task.State = ""
	task.CompletedUnits = 0
	task.CurrentRevision = 0
	task.FailureCode = ""
	task.RunGeneration = 0
	include := false
	for _, event := range events {
		if event.EventType == "task_created" {
			include = true
		}
		if !include {
			continue
		}
		if event.ToState != "" {
			task.State = event.ToState
		}
		if event.FailureCode != "" {
			task.FailureCode = event.FailureCode
		}
		if event.RunGeneration != 0 {
			task.RunGeneration = event.RunGeneration
		}
		if event.RevisionNo != 0 || event.EventType == "search_completed" {
			task.CurrentRevision = event.RevisionNo
		}
		if !event.OccurredAt.IsZero() {
			task.UpdatedAt = event.OccurredAt
		}
		if event.EventType == "search_completed" {
			task.CompletedUnits = task.TotalUnits
		}
		if event.EventType == "review_submitted" {
			task.CurrentRevision = event.RevisionNo
		}
	}
	return task, include
}

func replayReviewsLocked(stored []review.ReviewEvent, events []OperationEvent) []review.ReviewEvent {
	allowed := map[string]int{}
	for _, event := range events {
		if event.EventType == "review_submitted" {
			allowed[event.PayloadDigest]++
		}
	}
	out := make([]review.ReviewEvent, 0, len(allowed))
	for _, event := range stored {
		if allowed[event.PayloadHash] > 0 {
			out = append(out, event)
			allowed[event.PayloadHash]--
		}
	}
	return out
}

func maxReplayRevision(events []OperationEvent) int {
	maxRevision := -1
	for _, event := range events {
		if event.EventType == "search_completed" && maxRevision < 0 {
			maxRevision = 0
		}
		if event.EventType == "review_submitted" && event.RevisionNo > maxRevision {
			maxRevision = event.RevisionNo
		}
	}
	return maxRevision
}

func hasEvent(events []OperationEvent, eventType string) bool {
	for _, event := range events {
		if event.EventType == eventType {
			return true
		}
	}
	return false
}
