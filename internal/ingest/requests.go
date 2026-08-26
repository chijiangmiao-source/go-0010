package ingest

import (
	"net/http"
	"strings"
	"time"
)

type TaskCreateRequest struct {
	VersionID  string `json:"version_id"`
	DeadlineAt string `json:"deadline_at,omitempty"`
}

func (r TaskCreateRequest) Validate(now time.Time) (time.Time, error) {
	if strings.TrimSpace(r.VersionID) == "" {
		return time.Time{}, DecodeError{Status: http.StatusUnprocessableEntity, Code: "version_id_required"}
	}
	if strings.TrimSpace(r.DeadlineAt) == "" {
		return time.Time{}, nil
	}
	deadline, err := time.Parse(time.RFC3339Nano, r.DeadlineAt)
	if err != nil {
		return time.Time{}, DecodeError{Status: http.StatusUnprocessableEntity, Code: "invalid_deadline"}
	}
	if !deadline.After(now) {
		return time.Time{}, DecodeError{Status: http.StatusUnprocessableEntity, Code: "deadline_not_future"}
	}
	return deadline.UTC(), nil
}

func (b Boundary) ValidateTaskCreate(r TaskCreateRequest, now time.Time) (time.Time, error) {
	return r.Validate(now)
}

func IdempotencyKey(r *http.Request, fallback string) string {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key != "" {
		return key
	}
	return fallback
}

func (b Boundary) IdempotencyKey(r *http.Request, fallback string) string {
	return IdempotencyKey(r, fallback)
}
