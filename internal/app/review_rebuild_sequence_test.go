package app

import (
	"path/filepath"
	"testing"
	"time"

	"radio-transient-dedispersion-review/internal/review"
	"radio-transient-dedispersion-review/internal/search"
	"radio-transient-dedispersion-review/internal/store"
)

func TestModel_PersistedReviewSequenceSupportsContinuousSupersession(t *testing.T) {
	now := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	seed := func(t *testing.T) (*Service, *store.BoltStore, review.ReviewEvent, review.ReviewEvent) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "reviews.db")
		st, err := store.OpenBoltStore(path)
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		task := store.SearchTask{
			TaskID:        "task-review-chain",
			State:         store.StateRunning,
			RunGeneration: 1,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if _, _, err := st.CreateTask(task); err != nil {
			t.Fatalf("create task: %v", err)
		}
		artifact := search.Artifact{
			TaskID:           task.TaskID,
			RunGeneration:    task.RunGeneration,
			ScientificDigest: "artifact-review-chain",
			Candidates: []search.Candidate{{
				CandidateID: "candidate-1",
				PriorityKey: "pulse:-10:1",
			}},
		}
		initial := review.BuildRevision(0, artifact, map[string]review.ReviewEvent{}, now)
		if err := st.PutArtifact(task, artifact, initial); err != nil {
			t.Fatalf("put artifact: %v", err)
		}
		svc := NewService(st, nil, FixedClock{At: now}, 1, 1)
		first := review.ReviewEvent{
			EventID: "review-1", TaskID: task.TaskID, CandidateID: "candidate-1",
			Verdict: review.VerdictRetained, ReasonCode: "astronomical", EvidenceDigest: "evidence-1",
		}
		second := review.ReviewEvent{
			EventID: "review-2", TaskID: task.TaskID, CandidateID: "candidate-1",
			Verdict: review.VerdictDiscarded, ReasonCode: "rfi", EvidenceDigest: "evidence-2",
			SupersedesEventID: first.EventID,
		}
		if revision, err := svc.SubmitReview(task.TaskID, first); err != nil || revision.RevisionNo != 1 {
			t.Fatalf("submit first review: revision=%d err=%v", revision.RevisionNo, err)
		}
		if revision, err := svc.SubmitReview(task.TaskID, second); err != nil || revision.RevisionNo != 2 {
			t.Fatalf("submit second review: revision=%d err=%v", revision.RevisionNo, err)
		}
		if err := st.Close(); err != nil {
			t.Fatalf("close store: %v", err)
		}
		reopened, err := store.OpenBoltStore(path)
		if err != nil {
			t.Fatalf("reopen store: %v", err)
		}
		t.Cleanup(func() { _ = reopened.Close() })
		return NewService(reopened, nil, FixedClock{At: now.Add(time.Minute)}, 1, 1), reopened, first, second
	}

	cases := []struct {
		name string
		run  func(*testing.T, *Service, *store.BoltStore, review.ReviewEvent, review.ReviewEvent)
	}{
		{
			name: "latest persisted event can be superseded",
			run: func(t *testing.T, svc *Service, st *store.BoltStore, first, second review.ReviewEvent) {
				third := review.ReviewEvent{
					EventID: "review-3", TaskID: second.TaskID, CandidateID: second.CandidateID,
					Verdict: review.VerdictRetained, ReasonCode: "confirmed", EvidenceDigest: "evidence-3",
					SupersedesEventID: second.EventID,
				}
				revision, err := svc.SubmitReview(second.TaskID, third)
				if err != nil {
					t.Fatalf("submit third review: %v", err)
				}
				if revision.RevisionNo != 3 || revision.RetainedCount != 1 || revision.DiscardedCount != 0 {
					t.Fatalf("third revision = no %d retained %d discarded %d", revision.RevisionNo, revision.RetainedCount, revision.DiscardedCount)
				}
				if len(revision.EffectiveReviewEventIDs) != 1 || revision.EffectiveReviewEventIDs[0] != third.EventID {
					t.Fatalf("effective review events = %v", revision.EffectiveReviewEventIDs)
				}
				for revisionNo, wantEvent := range []string{"", first.EventID, second.EventID, third.EventID} {
					got, ok := svc.Candidates(second.TaskID, revisionNo)
					if !ok {
						t.Fatalf("revision %d not found", revisionNo)
					}
					if revisionNo == 0 {
						if len(got.EffectiveReviewEventIDs) != 0 {
							t.Fatalf("revision 0 effective events = %v", got.EffectiveReviewEventIDs)
						}
						continue
					}
					if len(got.EffectiveReviewEventIDs) != 1 || got.EffectiveReviewEventIDs[0] != wantEvent {
						t.Fatalf("revision %d effective events = %v, want %q", revisionNo, got.EffectiveReviewEventIDs, wantEvent)
					}
				}
			},
		},
		{
			name: "persisted retry remains idempotent",
			run: func(t *testing.T, svc *Service, st *store.BoltStore, first, second review.ReviewEvent) {
				before := len(st.Reviews(second.TaskID))
				revision, err := svc.SubmitReview(second.TaskID, second)
				if err != nil || revision.RevisionNo != 2 {
					t.Fatalf("retry second review: revision=%d err=%v", revision.RevisionNo, err)
				}
				if after := len(st.Reviews(second.TaskID)); after != before {
					t.Fatalf("retry stored %d reviews, want %d", after, before)
				}
			},
		},
		{
			name: "persisted event payload conflict remains rejected",
			run: func(t *testing.T, svc *Service, st *store.BoltStore, first, second review.ReviewEvent) {
				second.EvidenceDigest = "different-evidence"
				if _, err := svc.SubmitReview(second.TaskID, second); err == nil || err.Error() != "event_payload_conflict" {
					t.Fatalf("payload conflict error = %v", err)
				}
			},
		},
		{
			name: "stale persisted predecessor remains rejected",
			run: func(t *testing.T, svc *Service, st *store.BoltStore, first, second review.ReviewEvent) {
				stale := review.ReviewEvent{
					EventID: "review-stale", TaskID: second.TaskID, CandidateID: second.CandidateID,
					Verdict: review.VerdictRetained, ReasonCode: "stale", EvidenceDigest: "stale-evidence",
					SupersedesEventID: first.EventID,
				}
				if _, err := svc.SubmitReview(second.TaskID, stale); err == nil || err.Error() != "supersedes_not_current" {
					t.Fatalf("stale supersedes error = %v", err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, st, first, second := seed(t)
			tc.run(t, svc, st, first, second)
		})
	}
}
