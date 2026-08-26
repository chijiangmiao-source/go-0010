package app

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"radio-transient-dedispersion-review/internal/domain"
	"radio-transient-dedispersion-review/internal/search"
	"radio-transient-dedispersion-review/internal/store"
)

type modelCancellableSearcher struct {
	started     chan struct{}
	stop        chan struct{}
	stopped     chan struct{}
	allowReturn chan struct{}
	stopOnce    sync.Once
	returnOnce  sync.Once
	cancelCalls atomic.Int32
}

func newModelCancellableSearcher() *modelCancellableSearcher {
	return &modelCancellableSearcher{
		started:     make(chan struct{}),
		stop:        make(chan struct{}),
		stopped:     make(chan struct{}),
		allowReturn: make(chan struct{}),
	}
}

func (s *modelCancellableSearcher) Search(_ domain.ObservationVersion, taskID string, generation, _ int) (search.Artifact, error) {
	close(s.started)
	<-s.stop
	close(s.stopped)
	<-s.allowReturn
	return search.Artifact{
		TaskID:           taskID,
		RunGeneration:    generation,
		AlgorithmVersion: search.AlgorithmVersion,
		ScientificDigest: "late-result-must-not-commit",
	}, nil
}

func (s *modelCancellableSearcher) Cancel(string) bool {
	s.cancelCalls.Add(1)
	s.stopOnce.Do(func() { close(s.stop) })
	return true
}

func (s *modelCancellableSearcher) cleanup() {
	s.stopOnce.Do(func() { close(s.stop) })
	s.returnOnce.Do(func() { close(s.allowReturn) })
}

func modelCancellationObservation() domain.ObservationInput {
	frequencies := make([]float64, 16)
	matrix := make([][]float64, 16)
	for channel := range frequencies {
		frequencies[channel] = 400 + float64(channel)
		matrix[channel] = make([]float64, 128)
	}
	return domain.ObservationInput{
		ObservedAt:       "2026-08-27T00:00:00Z",
		SampleIntervalUS: 1000,
		FrequenciesMHz:   frequencies,
		Beams:            []domain.BeamInput{{ID: "beam-a", PowerMatrix: matrix}},
		Search: domain.SearchParameters{
			DMMin: 0, DMMax: 0, DMStep: 1, SNRThreshold: 8, Widths: []int{1},
			MaxBadChannelRatio: 0.5, CoincidenceBeamThreshold: 1,
		},
	}
}

func TestModel_CancelRunningTaskStopsSearch(t *testing.T) {
	cases := []struct {
		name           string
		cancelRequests int
	}{
		{name: "running generation observes cancellation", cancelRequests: 1},
		{name: "repeated cancellation does not signal generation twice", cancelRequests: 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := store.NewMemoryStore()
			searcher := newModelCancellableSearcher()
			defer searcher.cleanup()
			clock := FixedClock{At: time.Unix(1_000, 0)}
			svc := NewService(st, searcher, clock, 1, 1)

			version, _, _, err := svc.ImportObservation(modelCancellationObservation())
			if err != nil {
				t.Fatalf("import observation: %v", err)
			}
			task, _, err := svc.CreateTask(version.VersionID, "model-cancel", clock.Now().Add(time.Hour))
			if err != nil {
				t.Fatalf("create task: %v", err)
			}

			runDone := make(chan error, 1)
			go func() {
				_, runErr := svc.RunTask(task.TaskID)
				runDone <- runErr
			}()
			select {
			case <-searcher.started:
			case <-time.After(2 * time.Second):
				t.Fatal("search did not start")
			}

			var cancelled store.SearchTask
			for request := 0; request < tc.cancelRequests; request++ {
				cancelled, err = svc.CancelTask(task.TaskID)
				if err != nil {
					t.Fatalf("cancel request %d: %v", request+1, err)
				}
			}
			select {
			case <-searcher.stopped:
			case <-time.After(2 * time.Second):
				t.Error("running search did not observe task cancellation")
			}
			if calls := searcher.cancelCalls.Load(); calls != 1 {
				t.Errorf("search cancellation signals = %d, want 1", calls)
			}
			if cancelled.State != store.StateCancelled || cancelled.RunGeneration != task.RunGeneration+1 {
				t.Errorf("cancelled task = state %s generation %d", cancelled.State, cancelled.RunGeneration)
			}

			searcher.returnOnce.Do(func() { close(searcher.allowReturn) })
			select {
			case runErr := <-runDone:
				if runErr == nil {
					t.Error("late search result unexpectedly committed")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("cancelled search did not return")
			}

			finalTask, ok := st.Task(task.TaskID)
			if !ok {
				t.Fatal("cancelled task disappeared")
			}
			if finalTask.State != store.StateCancelled || finalTask.CompletedUnits != 0 || finalTask.CurrentRevision != 0 {
				t.Errorf("final task = state %s completed %d revision %d", finalTask.State, finalTask.CompletedUnits, finalTask.CurrentRevision)
			}
			if _, ok := st.Artifact(task.TaskID); ok {
				t.Error("late search result wrote an artifact")
			}
			if _, ok := st.Revision(task.TaskID, 0); ok {
				t.Error("late search result wrote a revision")
			}
		})
	}
}
