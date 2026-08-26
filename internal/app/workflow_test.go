package app

import (
	"errors"
	"sync"
	"testing"
	"time"

	"radio-transient-dedispersion-review/internal/domain"
	"radio-transient-dedispersion-review/internal/search"
	"radio-transient-dedispersion-review/internal/store"
)

type blockingSearcher struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *blockingSearcher) Search(version domain.ObservationVersion, taskID string, runGeneration int, workers int) (search.Artifact, error) {
	s.once.Do(func() { close(s.started) })
	<-s.release
	return search.Artifact{
		TaskID:           taskID,
		RunGeneration:    runGeneration,
		AlgorithmVersion: search.AlgorithmVersion,
		ScientificDigest: "blocked-search-digest",
	}, nil
}

func appObservation() domain.ObservationInput {
	frequencies := make([]float64, 16)
	matrix := make([][]float64, 16)
	for c := range frequencies {
		frequencies[c] = 400 + float64(c)
		matrix[c] = make([]float64, 128)
		for s := range matrix[c] {
			matrix[c][s] = float64((s+c)%5 - 2)
		}
		matrix[c][40] += 80
	}
	return domain.ObservationInput{
		ObservedAt:       "2026-08-26T00:00:00Z",
		SampleIntervalUS: 1000,
		FrequenciesMHz:   frequencies,
		Beams:            []domain.BeamInput{{ID: "beam-a", PowerMatrix: matrix}},
		Search: domain.SearchParameters{
			DMMin: 0, DMMax: 0, DMStep: 1, SNRThreshold: 10, Widths: []int{1},
			MaxBadChannelRatio: 0.5, CoincidenceBeamThreshold: 2,
		},
	}
}

func TestWorkflowIdempotencyConflictAndQueueCapacity(t *testing.T) {
	st := store.NewMemoryStore()
	clock := FixedClock{At: time.Unix(100, 0)}
	svc := NewService(st, search.NewEngine(), clock, 1, 1)
	version, _, _, err := svc.ImportObservation(appObservation())
	if err != nil {
		t.Fatalf("import observation: %v", err)
	}
	deadline := clock.Now().Add(time.Hour)
	first, existed, err := svc.CreateTask(version.VersionID, "same", deadline)
	if err != nil || existed {
		t.Fatalf("create first = existed %v err %v", existed, err)
	}
	again, existed, err := svc.CreateTask(version.VersionID, "same", deadline)
	if err != nil || !existed || again.TaskID != first.TaskID {
		t.Fatalf("idempotent create = task %q existed %v err %v", again.TaskID, existed, err)
	}
	if _, _, err := svc.CreateTask(version.VersionID, "overflow", deadline); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("overflow err = %v", err)
	}
	if got := len(st.Snapshot().Tasks); got != 1 {
		t.Fatalf("queue-full create wrote %d tasks", got)
	}
	if _, err := svc.RunTask(first.TaskID); err != nil {
		t.Fatalf("run first task: %v", err)
	}
	otherInput := appObservation()
	otherInput.Beams[0].PowerMatrix[0][0] = 33
	other, _, _, err := svc.ImportObservation(otherInput)
	if err != nil {
		t.Fatalf("import other observation: %v", err)
	}
	if _, _, err := svc.CreateTask(other.VersionID, "same", deadline); err == nil {
		t.Fatalf("expected idempotency conflict for reused key with different request")
	}
}

func TestObservationImportIdempotencyKeyRejectsDifferentPayload(t *testing.T) {
	st := store.NewMemoryStore()
	clock := FixedClock{At: time.Unix(125, 0)}
	svc := NewService(st, search.NewEngine(), clock, 4, 1)
	first, _, existed, err := svc.ImportObservationWithKey(appObservation(), "obs-key")
	if err != nil || existed {
		t.Fatalf("first import existed=%v err=%v", existed, err)
	}
	again, _, existed, err := svc.ImportObservationWithKey(appObservation(), "obs-key")
	if err != nil || !existed || again.VersionID != first.VersionID {
		t.Fatalf("idempotent import version=%q existed=%v err=%v", again.VersionID, existed, err)
	}
	changed := appObservation()
	changed.Beams[0].PowerMatrix[0][0] = 44
	if _, _, _, err := svc.ImportObservationWithKey(changed, "obs-key"); err == nil {
		t.Fatal("expected observation idempotency conflict")
	}
}

func TestWorkflowCancelBlocksLateArtifactCommit(t *testing.T) {
	st := store.NewMemoryStore()
	searcher := &blockingSearcher{started: make(chan struct{}), release: make(chan struct{})}
	clock := FixedClock{At: time.Unix(200, 0)}
	svc := NewService(st, searcher, clock, 2, 1)
	version, _, _, err := svc.ImportObservation(appObservation())
	if err != nil {
		t.Fatalf("import observation: %v", err)
	}
	task, _, err := svc.CreateTask(version.VersionID, "cancel", clock.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, runErr := svc.RunTask(task.TaskID)
		done <- runErr
	}()
	<-searcher.started
	cancelled, err := svc.CancelTask(task.TaskID)
	if err != nil {
		t.Fatalf("cancel task: %v", err)
	}
	if cancelled.State != store.StateCancelled || cancelled.RunGeneration != 2 {
		t.Fatalf("cancelled state = %s generation = %d", cancelled.State, cancelled.RunGeneration)
	}
	close(searcher.release)
	if err := <-done; err == nil {
		t.Fatalf("late artifact commit unexpectedly succeeded")
	}
	if _, ok := st.Artifact(task.TaskID); ok {
		t.Fatalf("stale generation wrote artifact")
	}
	finalTask, _ := st.Task(task.TaskID)
	if finalTask.State != store.StateCancelled || finalTask.CompletedUnits != 0 {
		t.Fatalf("final task = state %s completed %d", finalTask.State, finalTask.CompletedUnits)
	}
}

func TestWorkflowTimeoutAndRestartRecovery(t *testing.T) {
	st := store.NewMemoryStore()
	clock := FixedClock{At: time.Unix(300, 0)}
	svc := NewService(st, search.NewEngine(), clock, 4, 1)
	version, _, _, err := svc.ImportObservation(appObservation())
	if err != nil {
		t.Fatalf("import observation: %v", err)
	}
	expired, _, err := svc.CreateTask(version.VersionID, "expired", clock.Now())
	if err != nil {
		t.Fatalf("create expired task: %v", err)
	}
	if _, err := svc.RunTask(expired.TaskID); !errors.Is(err, ErrTimedOut) {
		t.Fatalf("expired run err = %v", err)
	}
	timedOut, _ := st.Task(expired.TaskID)
	if timedOut.State != store.StateTimedOut || timedOut.RunGeneration != 2 {
		t.Fatalf("timed out task = state %s generation %d", timedOut.State, timedOut.RunGeneration)
	}
	queued, _, err := svc.CreateTask(version.VersionID, "queued", clock.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("create queued task: %v", err)
	}
	running, _, err := svc.CreateTask(version.VersionID, "running", clock.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("create running task: %v", err)
	}
	running.State = store.StateRunning
	running.UpdatedAt = clock.Now()
	if err := st.UpdateTask(running, "task_started", store.StateQueued); err != nil {
		t.Fatalf("mark running: %v", err)
	}
	reopened := store.NewMemoryStoreFromSnapshot(st.Snapshot())
	recovered := reopened.Recover(clock.Now().Add(time.Minute))
	if len(recovered) != 2 {
		t.Fatalf("recovered tasks = %d", len(recovered))
	}
	recoveredQueued, _ := reopened.Task(queued.TaskID)
	recoveredRunning, _ := reopened.Task(running.TaskID)
	if recoveredQueued.State != store.StateQueued || recoveredQueued.RunGeneration != 1 {
		t.Fatalf("queued recovery = state %s generation %d", recoveredQueued.State, recoveredQueued.RunGeneration)
	}
	if recoveredRunning.State != store.StateQueued || recoveredRunning.RunGeneration != 2 {
		t.Fatalf("running recovery = state %s generation %d", recoveredRunning.State, recoveredRunning.RunGeneration)
	}
	if final, _ := reopened.Task(expired.TaskID); final.State != store.StateTimedOut {
		t.Fatalf("terminal task changed during recovery: %s", final.State)
	}
}
