package search

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
)

func ClusterHits(inputHash string, hits []RawHit, coincidenceThreshold int) ([]Cluster, []Candidate) {
	sorted := append([]RawHit(nil), hits...)
	sortHits(sorted)
	seen := make([]bool, len(sorted))
	var clusters []Cluster
	var memberSets [][]RawHit
	for i := range sorted {
		if seen[i] {
			continue
		}
		queue := []int{i}
		seen[i] = true
		var members []RawHit
		for len(queue) > 0 {
			next := queue[0]
			queue = queue[1:]
			members = append(members, sorted[next])
			for j := range sorted {
				if seen[j] || !adjacent(sorted[next], sorted[j]) {
					continue
				}
				seen[j] = true
				queue = append(queue, j)
			}
		}
		sortHits(members)
		rep := representative(members)
		memberIDs := make([]string, len(members))
		for j, hit := range members {
			memberIDs[j] = hit.HitID
		}
		clusters = append(clusters, Cluster{
			ClusterID:         fmt.Sprintf("cluster_%04d", len(clusters)+1),
			RepresentativeHit: rep,
			MemberHitIDs:      memberIDs,
		})
		memberSets = append(memberSets, members)
	}
	candidates := candidatesFromClusters(inputHash, clusters, memberSets, coincidenceThreshold)
	return clusters, candidates
}

func sortHits(hits []RawHit) {
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.BeamID != b.BeamID {
			return a.BeamID < b.BeamID
		}
		if a.Sample != b.Sample {
			return a.Sample < b.Sample
		}
		if a.DMIndex != b.DMIndex {
			return a.DMIndex < b.DMIndex
		}
		return a.WidthSamples < b.WidthSamples
	})
}

func adjacent(a, b RawHit) bool {
	half := a.WidthSamples
	if b.WidthSamples > half {
		half = b.WidthSamples
	}
	half = (half + 1) / 2
	return abs(a.Sample-b.Sample) <= half && abs(a.DMIndex-b.DMIndex) <= 1
}

func representative(hits []RawHit) RawHit {
	best := hits[0]
	for _, hit := range hits[1:] {
		if hit.SNR > best.SNR ||
			hit.SNR == best.SNR && (hit.Sample < best.Sample ||
				hit.Sample == best.Sample && (hit.DMIndex < best.DMIndex ||
					hit.DMIndex == best.DMIndex && (hit.WidthSamples < best.WidthSamples ||
						hit.WidthSamples == best.WidthSamples && hit.BeamID < best.BeamID))) {
			best = hit
		}
	}
	return best
}

func candidatesFromClusters(inputHash string, clusters []Cluster, memberSets [][]RawHit, coincidenceThreshold int) []Candidate {
	candidates := make([]Candidate, len(clusters))
	for i, cluster := range clusters {
		rep := cluster.RepresentativeHit
		beamSet := map[string]bool{}
		for _, hit := range memberSets[i] {
			beamSet[hit.BeamID] = true
		}
		beamSet[rep.BeamID] = true
		beams := make([]string, 0, len(beamSet))
		for beam := range beamSet {
			beams = append(beams, beam)
		}
		sort.Strings(beams)
		class := ClassPulseCandidate
		if len(beams) >= coincidenceThreshold {
			class = ClassBroadbandInterference
		}
		lineage := digestString(fmt.Sprintf("%s|%s|%d|%d|%d|%s", inputHash, AlgorithmVersion, rep.Sample, rep.DMIndex, rep.WidthSamples, rep.BeamID))
		candidates[i] = Candidate{
			CandidateID:       "cand_" + lineage[:16],
			RepresentativeHit: rep,
			MemberHitIDs:      append([]string(nil), cluster.MemberHitIDs...),
			BeamIDs:           beams,
			ArrivalSample:     rep.Sample,
			DMValue:           rep.DMValue,
			WidthSamples:      rep.WidthSamples,
			SNR:               rep.SNR,
			AutomaticClass:    class,
			PriorityKey:       fmt.Sprintf("%s:%012.6f:%06d:%s", class, -rep.SNR, rep.Sample, lineage[:16]),
			LineageDigest:     lineage,
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].PriorityKey == candidates[j].PriorityKey {
			return candidates[i].CandidateID < candidates[j].CandidateID
		}
		return candidates[i].PriorityKey < candidates[j].PriorityKey
	})
	return candidates
}

func digestString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
