package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"

	"radio-transient-dedispersion-review/internal/search"
)

type Service struct {
	artifact  search.Artifact
	events    map[string]ReviewEvent
	effective map[string]ReviewEvent
	revisions []HandoffRevision
	nextSeq   int64
}

func NewService(artifact search.Artifact, createdAt time.Time) *Service {
	s := &Service{
		artifact:  artifact,
		events:    map[string]ReviewEvent{},
		effective: map[string]ReviewEvent{},
	}
	s.revisions = append(s.revisions, BuildRevision(0, artifact, s.effective, createdAt))
	return s
}

func (s *Service) Submit(in ReviewEvent, now time.Time) (HandoffRevision, ReviewEvent, error) {
	if !slices.ContainsFunc(s.artifact.Candidates, func(c search.Candidate) bool { return c.CandidateID == in.CandidateID }) {
		return HandoffRevision{}, ReviewEvent{}, ConflictError{Code: "unknown_candidate"}
	}
	if in.Verdict != VerdictRetained && in.Verdict != VerdictDiscarded {
		return HandoffRevision{}, ReviewEvent{}, ConflictError{Code: "invalid_verdict"}
	}
	in.PayloadHash = payloadHash(in)
	if existing, ok := s.events[in.EventID]; ok {
		if existing.PayloadHash == in.PayloadHash {
			return s.revisions[existing.CreatedRevision], existing, nil
		}
		return HandoffRevision{}, ReviewEvent{}, ConflictError{Code: "event_payload_conflict"}
	}
	if in.SupersedesEventID != "" {
		current, ok := s.effective[in.CandidateID]
		if !ok || current.EventID != in.SupersedesEventID {
			return HandoffRevision{}, ReviewEvent{}, ConflictError{Code: "supersedes_not_current"}
		}
	}
	s.nextSeq++
	in.ReceivedSequence = s.nextSeq
	in.CreatedRevision = len(s.revisions)
	in.OccurredAt = now.UTC()
	s.events[in.EventID] = in
	s.effective[in.CandidateID] = in
	revision := BuildRevision(len(s.revisions), s.artifact, s.effective, now)
	s.revisions = append(s.revisions, revision)
	return revision, in, nil
}

func (s *Service) Revision(no int) (HandoffRevision, bool) {
	if no < 0 || no >= len(s.revisions) {
		return HandoffRevision{}, false
	}
	return s.revisions[no], true
}

func (s *Service) Events() []ReviewEvent {
	out := make([]ReviewEvent, 0, len(s.events))
	for _, event := range s.events {
		out = append(out, event)
	}
	slices.SortFunc(out, func(a, b ReviewEvent) int {
		if a.ReceivedSequence < b.ReceivedSequence {
			return -1
		}
		if a.ReceivedSequence > b.ReceivedSequence {
			return 1
		}
		return 0
	})
	return out
}

func payloadHash(event ReviewEvent) string {
	payload, _ := json.Marshal(struct {
		EventID           string  `json:"event_id"`
		TaskID            string  `json:"task_id"`
		CandidateID       string  `json:"candidate_id"`
		Verdict           Verdict `json:"verdict"`
		ReasonCode        string  `json:"reason_code"`
		EvidenceDigest    string  `json:"evidence_digest"`
		SupersedesEventID string  `json:"supersedes_event_id,omitempty"`
	}{
		EventID:           event.EventID,
		TaskID:            event.TaskID,
		CandidateID:       event.CandidateID,
		Verdict:           event.Verdict,
		ReasonCode:        event.ReasonCode,
		EvidenceDigest:    event.EvidenceDigest,
		SupersedesEventID: event.SupersedesEventID,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
