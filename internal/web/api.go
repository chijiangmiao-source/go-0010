package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"radio-transient-dedispersion-review/internal/app"
	"radio-transient-dedispersion-review/internal/domain"
	"radio-transient-dedispersion-review/internal/ingest"
	"radio-transient-dedispersion-review/internal/review"
	"radio-transient-dedispersion-review/internal/store"
)

func (s *Server) handleObservations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input domain.ObservationInput
	if !s.decodeJSON(w, r, &input) {
		return
	}
	version, scale, existed, err := s.service.ImportObservationWithKey(input, s.ingest.IdempotencyKey(r, ""))
	if err != nil {
		if ve := new(domain.ValidationError); errors.As(err, &ve) {
			writeJSON(w, http.StatusUnprocessableEntity, ve)
			return
		}
		if _, ok := err.(store.ConflictError); ok {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"version_id":      version.VersionID,
		"version_no":      version.VersionNo,
		"content_hash":    version.ContentHash,
		"search_scale":    scale,
		"already_existed": existed,
	})
}

func (s *Server) handleSearchTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input ingest.TaskCreateRequest
	if !s.decodeJSON(w, r, &input) {
		return
	}
	deadline, err := s.ingest.ValidateTaskCreate(input, s.service.ClockNow())
	if err != nil {
		status, problem := s.ingest.ProblemFromError(err)
		writeProblem(w, status, problem)
		return
	}
	task, _, err := s.service.CreateTask(input.VersionID, s.ingest.IdempotencyKey(r, input.VersionID), deadline)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, app.ErrQueueFull) {
			status = http.StatusTooManyRequests
		}
		writeError(w, status, err.Error())
		return
	}
	_, _ = s.service.RunTask(task.TaskID)
	current, ok := s.service.Task(task.TaskID)
	if !ok {
		current = task
	}
	body := map[string]any{
		"task_id":    current.TaskID,
		"state_url":  "/api/v1/search-tasks/" + current.TaskID,
		"state":      current.State,
		"generation": current.RunGeneration,
	}
	if current.FailureCode != "" {
		body["failure_code"] = current.FailureCode
	}
	writeJSON(w, http.StatusAccepted, body)
}

func (s *Server) handleTaskResource(w http.ResponseWriter, r *http.Request) {
	taskID, rest := taskPath(strings.TrimPrefix(r.URL.Path, "/api/v1/search-tasks/"))
	if taskID == "" {
		http.NotFound(w, r)
		return
	}
	switch rest {
	case "":
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		task, ok := s.service.Task(taskID)
		if !ok {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeJSON(w, http.StatusOK, task)
	case "cancel":
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		task, err := s.service.CancelTask(taskID)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, task)
	case "candidates":
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		revisionNo := queryInt(r, "revision", -1)
		revision, ok := s.service.Candidates(taskID, revisionNo)
		if !ok {
			writeError(w, http.StatusNotFound, "revision_not_found")
			return
		}
		writeJSON(w, http.StatusOK, revision)
	case "reviews":
		s.handleReviews(w, r, taskID)
	case "events":
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, s.service.Events(taskID))
	case "replay":
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		through := int64(queryInt(r, "through_sequence", 0))
		writeJSON(w, http.StatusOK, s.service.Replay(taskID, through))
	case "export":
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		s.handleExport(w, r, taskID)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleReviews(w http.ResponseWriter, r *http.Request, taskID string) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var event review.ReviewEvent
	if !s.decodeJSON(w, r, &event) {
		return
	}
	event.TaskID = taskID
	revision, err := s.service.SubmitReview(taskID, event)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, revision)
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request, taskID string) {
	kind := r.URL.Query().Get("kind")
	switch kind {
	case "events":
		writeDownload(w, kind+".json", s.service.Events(taskID))
	case "candidates", "handoff":
		revision, ok := s.service.Candidates(taskID, queryInt(r, "revision", -1))
		if !ok {
			writeError(w, http.StatusNotFound, "revision_not_found")
			return
		}
		if kind == "candidates" {
			writeDownload(w, kind+".json", revision.OrderedCandidates)
			return
		}
		writeDownload(w, kind+".json", revision)
	default:
		writeError(w, http.StatusUnprocessableEntity, "invalid_export_kind")
	}
}

func (s *Server) decodeJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	if err := s.ingest.DecodeStrictJSON(r, out); err != nil {
		status, problem := s.ingest.ProblemFromError(err)
		writeProblem(w, status, problem)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeDownload(w http.ResponseWriter, name string, value any) {
	w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(name))
	writeJSON(w, http.StatusOK, value)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func writeProblem(w http.ResponseWriter, status int, problem ingest.Problem) {
	writeJSON(w, status, problem)
}

func queryInt(r *http.Request, name string, fallback int) int {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

var _ = store.StateQueued
