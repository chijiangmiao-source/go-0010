package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"radio-transient-dedispersion-review/internal/domain"
	"radio-transient-dedispersion-review/internal/store"
)

func TestModel_SearchTaskCreationReportsFinalExecutionFailure(t *testing.T) {
	cases := []struct {
		name       string
		invalidate func(*domain.ObservationInput)
	}{
		{
			name: "zero scale channels",
			invalidate: func(input *domain.ObservationInput) {
				for bi := range input.Beams {
					for ci := range input.Beams[bi].PowerMatrix {
						for si := range input.Beams[bi].PowerMatrix[ci] {
							input.Beams[bi].PowerMatrix[ci][si] = 1
						}
					}
				}
			},
		},
		{
			name: "too many masked samples",
			invalidate: func(input *domain.ObservationInput) {
				for bi := range input.Beams {
					for ci := range input.Beams[bi].PowerMatrix {
						for si := 0; si < 65; si++ {
							input.Beams[bi].Masks = append(input.Beams[bi].Masks, domain.Mask{Channel: ci, Sample: si})
						}
					}
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := newTestServer()
			input := apiObservation()
			second := apiObservation().Beams[0]
			second.ID = "beam-b"
			input.Beams = append(input.Beams, second)
			tc.invalidate(&input)

			imported := postJSON(t, server, "/api/v1/observations", input)
			if imported.Code != http.StatusCreated {
				t.Fatalf("import status = %d body=%s", imported.Code, imported.Body.String())
			}
			var importBody struct {
				VersionID string `json:"version_id"`
			}
			if err := json.Unmarshal(imported.Body.Bytes(), &importBody); err != nil {
				t.Fatalf("decode import response: %v", err)
			}

			created := postJSON(t, server, "/api/v1/search-tasks", map[string]string{"version_id": importBody.VersionID})
			if created.Code != http.StatusAccepted {
				t.Fatalf("create status = %d body=%s", created.Code, created.Body.String())
			}
			var createBody struct {
				TaskID      string          `json:"task_id"`
				StateURL    string          `json:"state_url"`
				State       store.TaskState `json:"state"`
				FailureCode string          `json:"failure_code"`
			}
			if err := json.Unmarshal(created.Body.Bytes(), &createBody); err != nil {
				t.Fatalf("decode create response: %v", err)
			}

			stateResponse := httptest.NewRecorder()
			server.ServeHTTP(stateResponse, httptest.NewRequest(http.MethodGet, createBody.StateURL, nil))
			if stateResponse.Code != http.StatusOK {
				t.Fatalf("state status = %d body=%s", stateResponse.Code, stateResponse.Body.String())
			}
			var persisted store.SearchTask
			if err := json.Unmarshal(stateResponse.Body.Bytes(), &persisted); err != nil {
				t.Fatalf("decode state response: %v", err)
			}

			if createBody.StateURL != "/api/v1/search-tasks/"+createBody.TaskID {
				t.Errorf("state_url = %q for task %q", createBody.StateURL, createBody.TaskID)
			}
			if createBody.State != persisted.State || createBody.FailureCode != persisted.FailureCode {
				t.Fatalf("create reported state=%q failure_code=%q; persisted state=%q failure_code=%q",
					createBody.State, createBody.FailureCode, persisted.State, persisted.FailureCode)
			}
			if createBody.State != store.StateFailed || createBody.FailureCode != "no_valid_beams" {
				t.Fatalf("create reported state=%q failure_code=%q, want failed/no_valid_beams",
					createBody.State, createBody.FailureCode)
			}
		})
	}
}
