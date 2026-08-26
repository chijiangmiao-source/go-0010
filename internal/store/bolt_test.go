package store

import (
	"path/filepath"
	"testing"
	"time"

	"radio-transient-dedispersion-review/internal/review"
	"radio-transient-dedispersion-review/internal/search"
)

func TestBoltStorePersistsTasksAndEventsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "review.db")
	st, err := OpenBoltStore(path)
	if err != nil {
		t.Fatal(err)
	}
	task := taskFixture()
	if _, _, err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenBoltStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, ok := reopened.Task(task.TaskID)
	if !ok || got.TaskID != task.TaskID {
		t.Fatalf("task did not survive reopen: %#v", got)
	}
	events := reopened.Events(task.TaskID)
	if len(events) != 1 || events[0].EventType != "task_created" {
		t.Fatalf("events did not survive reopen: %#v", events)
	}
}

func TestBoltStorePersistsArtifactAndRevisionAtomically(t *testing.T) {
	path := filepath.Join(t.TempDir(), "review.db")
	st, err := OpenBoltStore(path)
	if err != nil {
		t.Fatal(err)
	}
	task := taskFixture()
	task.State = StateRunning
	task.TotalUnits = 1
	if _, _, err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	artifact := search.Artifact{
		TaskID:           task.TaskID,
		RunGeneration:    task.RunGeneration,
		AlgorithmVersion: search.AlgorithmVersion,
		ScientificDigest: "digest",
		Candidates: []search.Candidate{{
			CandidateID: "cand-1",
			PriorityKey: "pulse:-10:1",
		}},
	}
	rev := review.BuildRevision(0, artifact, map[string]review.ReviewEvent{}, time.Unix(1, 0))
	task.UpdatedAt = time.Unix(1, 0)
	if err := st.PutArtifact(task, artifact, rev); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenBoltStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	current, _ := reopened.Task(task.TaskID)
	if current.State != StateCompleted || current.CurrentRevision != 0 {
		t.Fatalf("task completion was not persisted atomically: %#v", current)
	}
	if _, ok := reopened.Artifact(task.TaskID); !ok {
		t.Fatal("artifact missing after reopen")
	}
	if _, ok := reopened.Revision(task.TaskID, 0); !ok {
		t.Fatal("revision missing after reopen")
	}
}
