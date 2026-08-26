package search

import "testing"

func TestLocalPeaksUseLeftStrictRightNonStrictRule(t *testing.T) {
	got := LocalPeaks([]float64{0, 5, 5, 4}, 3)
	if len(got) != 1 || got[0] != 1 {
		t.Fatalf("peaks = %#v, want [1]", got)
	}
}

func TestClusterRepresentativeUsesStableTieBreakers(t *testing.T) {
	hits := []RawHit{
		{HitID: "late", BeamID: "b", Sample: 11, DMIndex: 1, DMValue: 1, WidthSamples: 2, SNR: 8},
		{HitID: "early", BeamID: "a", Sample: 10, DMIndex: 1, DMValue: 1, WidthSamples: 2, SNR: 8},
	}
	clusters, _ := ClusterHits("input", hits, 3)
	if clusters[0].RepresentativeHit.HitID != "early" {
		t.Fatalf("representative = %s", clusters[0].RepresentativeHit.HitID)
	}
}

func TestClusterClassifiesBroadbandCoincidence(t *testing.T) {
	hits := []RawHit{
		{HitID: "a", BeamID: "a", Sample: 10, DMIndex: 1, DMValue: 1, WidthSamples: 4, SNR: 8},
		{HitID: "b", BeamID: "b", Sample: 11, DMIndex: 1, DMValue: 1, WidthSamples: 4, SNR: 7},
	}
	_, candidates := ClusterHits("input", hits, 2)
	if candidates[0].AutomaticClass != ClassBroadbandInterference {
		t.Fatalf("class = %s", candidates[0].AutomaticClass)
	}
}
