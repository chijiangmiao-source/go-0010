package search_test

import (
	"math"
	"testing"
	"time"

	"radio-transient-dedispersion-review/internal/domain"
	"radio-transient-dedispersion-review/internal/search"
)

func TestModel_HighDynamicRangeCandidateSurvivesThresholdChanges(t *testing.T) {
	const (
		channelCount = 16
		sampleCount  = 128
		pulseSample  = 40
	)

	base := make([]float64, sampleCount)
	for sample := range base {
		if sample%2 == 0 {
			base[sample] = 1
		} else {
			base[sample] = -1
		}
	}
	matrix := make([][]float64, channelCount)
	for channel := range matrix {
		matrix[channel] = make([]float64, sampleCount)
		sign := 1.0
		if channel%2 == 1 {
			sign = -1
		}
		for sample, value := range base {
			matrix[channel][sample] = sign * value
		}
	}

	// The pulse is the small residual between opposing high-dynamic-range
	// channels. The second adjustment keeps every channel's median and MAD
	// unchanged while remaining a negative, non-candidate sample.
	matrix[0][pulseSample] = 1e16
	matrix[1][pulseSample] = 1
	matrix[1][61] = -1
	matrix[2][pulseSample] = 1
	matrix[3][pulseSample] = -1e16

	frequencies := make([]float64, channelCount)
	for channel := range frequencies {
		frequencies[channel] = 400 + float64(channel)
	}

	cases := []struct {
		name      string
		threshold float64
		workers   int
	}{
		{name: "initial threshold", threshold: 0.49, workers: 1},
		{name: "lowered threshold", threshold: 0.25, workers: 4},
		{name: "raised threshold again", threshold: 0.49, workers: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			version, _, err := domain.NormalizeObservation(domain.ObservationInput{
				ObservedAt:       "2026-08-26T00:00:00Z",
				SampleIntervalUS: 1000,
				FrequenciesMHz:   frequencies,
				Beams: []domain.BeamInput{{
					ID:          "beam-a",
					PowerMatrix: matrix,
				}},
				Search: domain.SearchParameters{
					DMMin:                    0,
					DMMax:                    0,
					DMStep:                   1,
					SNRThreshold:             tc.threshold,
					Widths:                   []int{1},
					MaxBadChannelRatio:       0.5,
					CoincidenceBeamThreshold: 2,
				},
			}, time.Unix(0, 0))
			if err != nil {
				t.Fatalf("normalize observation: %v", err)
			}

			artifact, err := search.NewEngine().Search(version, "task-high-range", 1, tc.workers)
			if err != nil {
				t.Fatalf("search observation: %v", err)
			}
			if len(artifact.Candidates) != 1 {
				t.Fatalf("candidate count = %d, want 1", len(artifact.Candidates))
			}
			candidate := artifact.Candidates[0]
			if candidate.ArrivalSample != pulseSample {
				t.Fatalf("arrival sample = %d, want %d", candidate.ArrivalSample, pulseSample)
			}
			if math.Abs(candidate.SNR-0.5) > 1e-12 {
				t.Fatalf("candidate SNR = %.17g, want 0.5", candidate.SNR)
			}
		})
	}
}
