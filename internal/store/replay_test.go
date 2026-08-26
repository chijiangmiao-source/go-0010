package store

import (
	"testing"
	"time"
)

func taskFixture() SearchTask {
	now := time.Unix(0, 0)
	return SearchTask{TaskID: "task-1", VersionID: "ov-1", IdempotencyKey: "k", RequestHash: "h", State: StateQueued, RunGeneration: 1, CreatedAt: now, UpdatedAt: now}
}

func TestCreateTaskAppendsReplayableEvent(t *testing.T) {
	st := NewMemoryStore()
	task, _, err := st.CreateTask(taskFixture())
	if err != nil {
		t.Fatal(err)
	}
	snapshot := st.Replay(task.TaskID, 1)
	if len(snapshot.Events) != 1 || snapshot.Events[0].EventType != "task_created" {
		t.Fatalf("unexpected replay events: %#v", snapshot.Events)
	}
}

func TestReplayReconstructsTaskAtRequestedSequence(t *testing.T) {
	st := NewMemoryStore()
	task, _, err := st.CreateTask(taskFixture())
	if err != nil {
		t.Fatal(err)
	}
	running := task
	running.State = StateRunning
	running.RunGeneration = 1
	running.UpdatedAt = time.Unix(1, 0)
	if err := st.UpdateTask(running, "task_started", StateQueued); err != nil {
		t.Fatal(err)
	}
	cancelled := running
	cancelled.State = StateCancelled
	cancelled.RunGeneration = 2
	cancelled.UpdatedAt = time.Unix(2, 0)
	if err := st.UpdateTask(cancelled, "task_cancelled", StateRunning); err != nil {
		t.Fatal(err)
	}
	early := st.Replay(task.TaskID, 1)
	if early.Tasks[task.TaskID].State != StateQueued {
		t.Fatalf("early replay state = %s", early.Tasks[task.TaskID].State)
	}
	full := st.Replay(task.TaskID, 0)
	if full.Tasks[task.TaskID].State != StateCancelled || full.Tasks[task.TaskID].RunGeneration != 2 {
		t.Fatalf("full replay task = %#v", full.Tasks[task.TaskID])
	}
}

func TestRecoverRequeuesRunningBeforeDeadline(t *testing.T) {
	st := NewMemoryStore()
	task := taskFixture()
	task.State = StateRunning
	task.DeadlineAt = time.Unix(100, 0)
	_, _, _ = st.CreateTask(task)
	requeued := st.Recover(time.Unix(10, 0))
	if len(requeued) != 1 || requeued[0].RunGeneration != 2 || requeued[0].State != StateQueued {
		t.Fatalf("unexpected recovery: %#v", requeued)
	}
}

func TestRecoverTimesOutExpiredRunningTask(t *testing.T) {
	st := NewMemoryStore()
	task := taskFixture()
	task.State = StateRunning
	task.DeadlineAt = time.Unix(5, 0)
	_, _, _ = st.CreateTask(task)
	requeued := st.Recover(time.Unix(10, 0))
	current, _ := st.Task(task.TaskID)
	if len(requeued) != 0 || current.State != StateTimedOut {
		t.Fatalf("unexpected timeout recovery: %#v %#v", requeued, current)
	}
}
