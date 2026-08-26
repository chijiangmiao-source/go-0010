package store

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestModel_BoltStoreRollsBackStateWhenPersistenceFails(t *testing.T) {
	cases := []struct {
		name      string
		state     TaskState
		eventType string
		from      TaskState
		seedTask  bool
	}{
		{name: "create", state: StateQueued},
		{name: "start", state: StateRunning, eventType: "task_started", from: StateQueued, seedTask: true},
		{name: "cancel", state: StateCancelled, eventType: "task_cancelled", from: StateQueued, seedTask: true},
		{name: "timeout", state: StateTimedOut, eventType: "task_timed_out", from: StateQueued, seedTask: true},
		{name: "fail", state: StateFailed, eventType: "task_failed", from: StateQueued, seedTask: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.db")
			st, err := OpenBoltStore(path)
			if err != nil {
				t.Fatal(err)
			}

			now := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
			task := SearchTask{
				TaskID: "task-under-test", IdempotencyKey: "retry-key", RequestHash: "payload-hash",
				State: StateQueued, RunGeneration: 1, CreatedAt: now, UpdatedAt: now,
			}
			if tc.seedTask {
				if _, _, err := st.CreateTask(task); err != nil {
					t.Fatal(err)
				}
			}
			before := st.Snapshot()
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}

			if tc.seedTask {
				changed := task
				changed.State = tc.state
				changed.UpdatedAt = now.Add(time.Minute)
				if tc.state == StateRunning {
					changed.RunGeneration++
				}
				if err := st.UpdateTask(changed, tc.eventType, tc.from); err == nil {
					t.Fatal("state update unexpectedly succeeded after persistence was made unavailable")
				}
			} else {
				created, existed, err := st.CreateTask(task)
				if err == nil {
					t.Fatalf("task creation unexpectedly succeeded: task=%#v existed=%v", created, existed)
				}
				if _, existed, retryErr := st.CreateTask(task); retryErr == nil || existed {
					t.Fatalf("same-key retry observed an uncommitted task: existed=%v err=%v", existed, retryErr)
				}
			}

			if got := st.Snapshot(); !reflect.DeepEqual(got, before) {
				t.Fatalf("failed write changed in-process snapshot\nbefore: %#v\nafter:  %#v", before, got)
			}
			gotByKey, foundByKey := st.TaskByIdempotency(task.IdempotencyKey)
			if foundByKey != tc.seedTask || (foundByKey && gotByKey != task) {
				t.Fatalf("idempotency lookup exposed failed write: found=%v task=%#v", foundByKey, gotByKey)
			}

			reopened, err := OpenBoltStore(path)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			if got := reopened.Snapshot(); !reflect.DeepEqual(got, before) {
				t.Fatalf("disk snapshot changed after failed write\nbefore: %#v\nafter:  %#v", before, got)
			}

			probe := SearchTask{
				TaskID: "sequence-probe", IdempotencyKey: "sequence-key", RequestHash: "probe-hash",
				State: StateQueued, RunGeneration: 1, CreatedAt: now.Add(2 * time.Minute), UpdatedAt: now.Add(2 * time.Minute),
			}
			if _, _, err := reopened.CreateTask(probe); err != nil {
				t.Fatal(err)
			}
			events := reopened.Events(probe.TaskID)
			wantSequence := int64(len(before.Events) + 1)
			if len(events) != 1 || events[0].Sequence != wantSequence {
				t.Fatalf("event sequence was not restored: events=%#v want sequence=%d", events, wantSequence)
			}
		})
	}
}
