package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"radio-transient-dedispersion-review/internal/app"
	"radio-transient-dedispersion-review/internal/search"
	"radio-transient-dedispersion-review/internal/store"
)

func TestModel_SearchTaskReplayFailureCodeAtSequenceBoundary(t *testing.T) {
	st := store.NewMemoryStore()
	createdAt := time.Unix(100, 0).UTC()
	task := store.SearchTask{
		TaskID:         "failed-task",
		VersionID:      "observation-version",
		IdempotencyKey: "failed-task-key",
		RequestHash:    "request-hash",
		State:          store.StateQueued,
		TotalUnits:     8,
		RunGeneration:  1,
		CreatedAt:      createdAt,
		UpdatedAt:      createdAt,
	}
	var err error
	task, _, err = st.CreateTask(task)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	task.State = store.StateRunning
	task.UpdatedAt = createdAt.Add(time.Second)
	if err := st.UpdateTask(task, "task_started", store.StateQueued); err != nil {
		t.Fatalf("start task: %v", err)
	}
	task.State = store.StateFailed
	task.FailureCode = "dedispersion_computation_failed"
	task.UpdatedAt = createdAt.Add(2 * time.Second)
	if err := st.UpdateTask(task, "task_failed", store.StateRunning); err != nil {
		t.Fatalf("fail task: %v", err)
	}

	server := NewServer(app.NewService(st, search.NewEngine(), app.FixedClock{At: createdAt}, 1, 1))
	tests := []struct {
		name            string
		method          string
		path            string
		fromReplay      bool
		wantState       store.TaskState
		wantFailureCode string
	}{
		{
			name:            "current task detail exposes recorded failure",
			method:          http.MethodGet,
			path:            "/api/v1/search-tasks/" + task.TaskID,
			wantState:       store.StateFailed,
			wantFailureCode: "dedispersion_computation_failed",
		},
		{
			name:       "replay ending before task failed hides failure",
			method:     http.MethodPost,
			path:       "/api/v1/search-tasks/" + task.TaskID + "/replay?through_sequence=2",
			fromReplay: true,
			wantState:  store.StateRunning,
		},
		{
			name:            "replay including task failed restores failure",
			method:          http.MethodPost,
			path:            "/api/v1/search-tasks/" + task.TaskID + "/replay?through_sequence=3",
			fromReplay:      true,
			wantState:       store.StateFailed,
			wantFailureCode: "dedispersion_computation_failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			server.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}

			var got store.SearchTask
			if tt.fromReplay {
				var snapshot store.Snapshot
				if err := json.Unmarshal(rec.Body.Bytes(), &snapshot); err != nil {
					t.Fatalf("decode replay response: %v", err)
				}
				var ok bool
				got, ok = snapshot.Tasks[task.TaskID]
				if !ok {
					t.Fatalf("replay response has no task %q", task.TaskID)
				}
			} else if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode task response: %v", err)
			}

			if got.State != tt.wantState {
				t.Errorf("state = %q, want %q", got.State, tt.wantState)
			}
			if got.RunGeneration != 1 {
				t.Errorf("run_generation = %d, want 1", got.RunGeneration)
			}
			if got.FailureCode != tt.wantFailureCode {
				t.Errorf("failure_code = %q, want %q", got.FailureCode, tt.wantFailureCode)
			}
		})
	}
}
