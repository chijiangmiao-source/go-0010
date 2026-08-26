package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"radio-transient-dedispersion-review/internal/app"
	"radio-transient-dedispersion-review/internal/domain"
	"radio-transient-dedispersion-review/internal/search"
	"radio-transient-dedispersion-review/internal/store"
)

func apiObservation() domain.ObservationInput {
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

func newTestServer() *Server {
	service := app.NewService(store.NewMemoryStore(), search.NewEngine(), app.FixedClock{At: time.Unix(0, 0)}, 4, 1)
	return NewServer(service)
}

func postJSON(t *testing.T, h http.Handler, path string, value any) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(value)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "test-key")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAPIObservationTaskReviewReplayAndExports(t *testing.T) {
	server := newTestServer()
	imported := postJSON(t, server, "/api/v1/observations", apiObservation())
	if imported.Code != http.StatusCreated {
		t.Fatalf("import status = %d body=%s", imported.Code, imported.Body.String())
	}
	var importBody map[string]any
	_ = json.Unmarshal(imported.Body.Bytes(), &importBody)
	taskRec := postJSON(t, server, "/api/v1/search-tasks", map[string]string{"version_id": importBody["version_id"].(string)})
	if taskRec.Code != http.StatusAccepted {
		t.Fatalf("task status = %d body=%s", taskRec.Code, taskRec.Body.String())
	}
	var taskBody map[string]any
	_ = json.Unmarshal(taskRec.Body.Bytes(), &taskBody)
	taskID := taskBody["task_id"].(string)
	candidates := httptest.NewRecorder()
	server.ServeHTTP(candidates, httptest.NewRequest(http.MethodGet, "/api/v1/search-tasks/"+taskID+"/candidates", nil))
	if candidates.Code != http.StatusOK {
		t.Fatalf("candidates status = %d", candidates.Code)
	}
	var revision struct {
		OrderedCandidates []struct {
			CandidateID string `json:"candidate_id"`
		} `json:"ordered_candidates"`
	}
	_ = json.Unmarshal(candidates.Body.Bytes(), &revision)
	reviewRec := postJSON(t, server, "/api/v1/search-tasks/"+taskID+"/reviews", map[string]string{
		"event_id": "ev-1", "candidate_id": revision.OrderedCandidates[0].CandidateID,
		"verdict": "retained", "reason_code": "visible", "evidence_digest": "digest",
	})
	if reviewRec.Code != http.StatusCreated {
		t.Fatalf("review status = %d body=%s", reviewRec.Code, reviewRec.Body.String())
	}
	checks := map[string]string{
		"/api/v1/search-tasks/" + taskID + "/events":                    http.MethodGet,
		"/api/v1/search-tasks/" + taskID + "/replay?through_sequence=1": http.MethodPost,
		"/api/v1/search-tasks/" + taskID + "/export?kind=candidates":    http.MethodGet,
		"/api/v1/search-tasks/" + taskID + "/export?kind=handoff":       http.MethodGet,
		"/api/v1/search-tasks/" + taskID + "/export?kind=events":        http.MethodGet,
	}
	for path, method := range checks {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d body=%s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestAPIValidationErrorUses422(t *testing.T) {
	server := newTestServer()
	input := apiObservation()
	input.FrequenciesMHz[1] = input.FrequenciesMHz[0]
	rec := postJSON(t, server, "/api/v1/observations", input)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAPIRejectsInvalidExportKind(t *testing.T) {
	server := newTestServer()
	imported := postJSON(t, server, "/api/v1/observations", apiObservation())
	var importBody map[string]any
	_ = json.Unmarshal(imported.Body.Bytes(), &importBody)
	taskRec := postJSON(t, server, "/api/v1/search-tasks", map[string]string{"version_id": importBody["version_id"].(string)})
	var taskBody map[string]any
	_ = json.Unmarshal(taskRec.Body.Bytes(), &taskBody)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/search-tasks/"+taskBody["task_id"].(string)+"/export?kind=nope", nil))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d", rec.Code)
	}
}
