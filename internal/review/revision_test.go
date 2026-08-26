package review

import (
	"testing"
	"time"

	"radio-transient-dedispersion-review/internal/search"
)

func reviewArtifact() search.Artifact {
	return search.Artifact{
		ScientificDigest: "artifact",
		Candidates: []search.Candidate{{
			CandidateID: "cand-1",
			PriorityKey: "pulse:-9:1",
		}},
	}
}

func TestFirstReviewCreatesRevisionAndIdempotentRetry(t *testing.T) {
	svc := NewService(reviewArtifact(), time.Unix(0, 0))
	event := ReviewEvent{EventID: "ev-1", CandidateID: "cand-1", Verdict: VerdictRetained, ReasonCode: "visible", EvidenceDigest: "e"}
	rev, stored, err := svc.Submit(event, time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := svc.Submit(event, time.Unix(2, 0))
	if err != nil {
		t.Fatal(err)
	}
	if rev.RevisionNo != 1 || again.HandoffDigest != rev.HandoffDigest || stored.ReceivedSequence != 1 {
		t.Fatalf("unexpected revision or sequence")
	}
}

func TestReviewEventPayloadConflict(t *testing.T) {
	svc := NewService(reviewArtifact(), time.Unix(0, 0))
	event := ReviewEvent{EventID: "ev-1", CandidateID: "cand-1", Verdict: VerdictRetained, ReasonCode: "visible", EvidenceDigest: "e"}
	_, _, _ = svc.Submit(event, time.Unix(1, 0))
	event.EvidenceDigest = "changed"
	if _, _, err := svc.Submit(event, time.Unix(2, 0)); err == nil {
		t.Fatal("expected conflict")
	}
}

func TestSupersedesMustReferenceCurrentEvent(t *testing.T) {
	svc := NewService(reviewArtifact(), time.Unix(0, 0))
	first := ReviewEvent{EventID: "ev-1", CandidateID: "cand-1", Verdict: VerdictRetained, ReasonCode: "visible", EvidenceDigest: "e"}
	_, _, _ = svc.Submit(first, time.Unix(1, 0))
	second := ReviewEvent{EventID: "ev-2", CandidateID: "cand-1", Verdict: VerdictDiscarded, ReasonCode: "rfi", EvidenceDigest: "e2", SupersedesEventID: "ev-1"}
	if _, _, err := svc.Submit(second, time.Unix(2, 0)); err != nil {
		t.Fatal(err)
	}
	third := ReviewEvent{EventID: "ev-3", CandidateID: "cand-1", Verdict: VerdictRetained, ReasonCode: "again", EvidenceDigest: "e3", SupersedesEventID: "ev-1"}
	if _, _, err := svc.Submit(third, time.Unix(3, 0)); err == nil {
		t.Fatal("expected stale supersedes conflict")
	}
}
