package review

import (
	"time"

	"radio-transient-dedispersion-review/internal/search"
)

type Verdict string

const (
	VerdictRetained  Verdict = "retained"
	VerdictDiscarded Verdict = "discarded"
)

type ReviewEvent struct {
	EventID           string    `json:"event_id"`
	TaskID            string    `json:"task_id"`
	CandidateID       string    `json:"candidate_id"`
	Verdict           Verdict   `json:"verdict"`
	ReasonCode        string    `json:"reason_code"`
	EvidenceDigest    string    `json:"evidence_digest"`
	SupersedesEventID string    `json:"supersedes_event_id,omitempty"`
	PayloadHash       string    `json:"payload_hash"`
	ReceivedSequence  int64     `json:"received_sequence"`
	CreatedRevision   int       `json:"created_revision"`
	OccurredAt        time.Time `json:"occurred_at"`
}

type HandoffRevision struct {
	RevisionNo              int                 `json:"revision_no"`
	ArtifactDigest          string              `json:"artifact_digest"`
	EffectiveReviewEventIDs []string            `json:"effective_review_event_ids"`
	OrderedCandidates       []ReviewedCandidate `json:"ordered_candidates"`
	RetainedCount           int                 `json:"retained_count"`
	DiscardedCount          int                 `json:"discarded_count"`
	UnreviewedCount         int                 `json:"unreviewed_count"`
	HandoffDigest           string              `json:"handoff_digest"`
	CreatedAt               time.Time           `json:"created_at"`
}

type ReviewedCandidate struct {
	search.Candidate
	Verdict       string `json:"verdict"`
	ReviewEventID string `json:"review_event_id,omitempty"`
	ReasonCode    string `json:"reason_code,omitempty"`
}

type ConflictError struct {
	Code string
}

func (e ConflictError) Error() string { return e.Code }
