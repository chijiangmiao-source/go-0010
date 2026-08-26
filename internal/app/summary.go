package app

import (
	"sort"

	"radio-transient-dedispersion-review/internal/store"
)

type StateCount struct {
	State string `json:"state"`
	Count int    `json:"count"`
}

type ServiceSummary struct {
	ObservationVersions int          `json:"observation_versions"`
	Tasks               int          `json:"tasks"`
	Artifacts           int          `json:"artifacts"`
	ReviewEvents        int          `json:"review_events"`
	OperationEvents     int          `json:"operation_events"`
	CurrentRevisionMax  int          `json:"current_revision_max"`
	States              []StateCount `json:"states"`
}

func (s *Service) Summary() ServiceSummary {
	snapshot := s.store.Snapshot()
	counts := map[store.TaskState]int{}
	reviews := 0
	maxRevision := 0
	for _, task := range snapshot.Tasks {
		counts[task.State]++
		if task.CurrentRevision > maxRevision {
			maxRevision = task.CurrentRevision
		}
	}
	for _, events := range snapshot.Reviews {
		reviews += len(events)
	}
	states := make([]StateCount, 0, len(counts))
	for state, count := range counts {
		states = append(states, StateCount{State: string(state), Count: count})
	}
	sort.Slice(states, func(i, j int) bool {
		return states[i].State < states[j].State
	})
	return ServiceSummary{
		ObservationVersions: len(snapshot.Versions),
		Tasks:               len(snapshot.Tasks),
		Artifacts:           len(snapshot.Artifacts),
		ReviewEvents:        reviews,
		OperationEvents:     len(snapshot.Events),
		CurrentRevisionMax:  maxRevision,
		States:              states,
	}
}
