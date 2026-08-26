package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"

	"radio-transient-dedispersion-review/internal/search"
)

func BuildRevision(revisionNo int, artifact search.Artifact, effective map[string]ReviewEvent, createdAt time.Time) HandoffRevision {
	ordered := make([]ReviewedCandidate, len(artifact.Candidates))
	for i, candidate := range artifact.Candidates {
		item := ReviewedCandidate{Candidate: candidate, Verdict: "unreviewed"}
		if event, ok := effective[candidate.CandidateID]; ok {
			item.Verdict = string(event.Verdict)
			item.ReviewEventID = event.EventID
			item.ReasonCode = event.ReasonCode
		}
		ordered[i] = item
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].PriorityKey == ordered[j].PriorityKey {
			return ordered[i].CandidateID < ordered[j].CandidateID
		}
		return ordered[i].PriorityKey < ordered[j].PriorityKey
	})
	ids := make([]string, 0, len(effective))
	retained, discarded := 0, 0
	for _, item := range ordered {
		if item.ReviewEventID != "" {
			ids = append(ids, item.ReviewEventID)
		}
		switch item.Verdict {
		case string(VerdictRetained):
			retained++
		case string(VerdictDiscarded):
			discarded++
		}
	}
	sort.Strings(ids)
	rev := HandoffRevision{
		RevisionNo:              revisionNo,
		ArtifactDigest:          artifact.ScientificDigest,
		EffectiveReviewEventIDs: ids,
		OrderedCandidates:       ordered,
		RetainedCount:           retained,
		DiscardedCount:          discarded,
		UnreviewedCount:         len(ordered) - retained - discarded,
		CreatedAt:               createdAt.UTC(),
	}
	rev.HandoffDigest = digestRevision(rev)
	return rev
}

func digestRevision(rev HandoffRevision) string {
	payload, _ := json.Marshal(struct {
		RevisionNo              int                 `json:"revision_no"`
		ArtifactDigest          string              `json:"artifact_digest"`
		EffectiveReviewEventIDs []string            `json:"effective_review_event_ids"`
		OrderedCandidates       []ReviewedCandidate `json:"ordered_candidates"`
		RetainedCount           int                 `json:"retained_count"`
		DiscardedCount          int                 `json:"discarded_count"`
		UnreviewedCount         int                 `json:"unreviewed_count"`
	}{
		RevisionNo:              rev.RevisionNo,
		ArtifactDigest:          rev.ArtifactDigest,
		EffectiveReviewEventIDs: rev.EffectiveReviewEventIDs,
		OrderedCandidates:       rev.OrderedCandidates,
		RetainedCount:           rev.RetainedCount,
		DiscardedCount:          rev.DiscardedCount,
		UnreviewedCount:         rev.UnreviewedCount,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
