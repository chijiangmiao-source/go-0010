package search

import (
	"testing"
	"time"

	"radio-transient-dedispersion-review/internal/domain"
)

func searchVersion() domain.ObservationVersion {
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
	input := domain.ObservationInput{
		ObservedAt:       "2026-08-26T00:00:00Z",
		SampleIntervalUS: 1000,
		FrequenciesMHz:   frequencies,
		Beams:            []domain.BeamInput{{ID: "beam-a", PowerMatrix: matrix}},
		Search: domain.SearchParameters{
			DMMin: 0, DMMax: 0, DMStep: 1, SNRThreshold: 10, Widths: []int{1},
			MaxBadChannelRatio: 0.5, CoincidenceBeamThreshold: 2,
		},
	}
	version, _, err := domain.NormalizeObservation(input, time.Unix(0, 0))
	if err != nil {
		panic(err)
	}
	return version
}

func TestSearchFindsInjectedPulse(t *testing.T) {
	artifact, err := NewEngine().Search(searchVersion(), "task-1", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifact.Candidates) == 0 {
		t.Fatal("expected candidate")
	}
	if got := artifact.Candidates[0].ArrivalSample; got != 40 {
		t.Fatalf("arrival sample = %d, want 40", got)
	}
}

func TestDelaySamplesUseFixedRoundingAndNoNegativeShift(t *testing.T) {
	delays := DelaySamples(10, []float64{400, 401, 402}, 1000)
	if delays[2] != 0 || delays[0] < delays[1] {
		t.Fatalf("unexpected delay ordering: %#v", delays)
	}
}

func TestSearchDigestIgnoresWorkerCount(t *testing.T) {
	version := searchVersion()
	one, err := NewEngine().Search(version, "task-a", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	four, err := NewEngine().Search(version, "task-b", 1, 4)
	if err != nil {
		t.Fatal(err)
	}
	if one.ScientificDigest != four.ScientificDigest {
		t.Fatalf("digest changed with worker count")
	}
}
