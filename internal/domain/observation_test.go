package domain

import (
	"math"
	"testing"
	"time"
)

func validObservation() ObservationInput {
	frequencies := make([]float64, 16)
	for i := range frequencies {
		frequencies[i] = 400 + float64(i)
	}
	beams := make([]BeamInput, 2)
	for b, id := range []string{"beam-b", "beam-a"} {
		matrix := make([][]float64, len(frequencies))
		for c := range matrix {
			matrix[c] = make([]float64, 128)
			for s := range matrix[c] {
				matrix[c][s] = float64((s+c)%7 - 3)
			}
		}
		beams[b] = BeamInput{ID: id, PowerMatrix: matrix}
	}
	return ObservationInput{
		ObservedAt:       "2026-08-26T00:00:00Z",
		SampleIntervalUS: 1000,
		FrequenciesMHz:   frequencies,
		Beams:            beams,
		Search: SearchParameters{
			DMMin:                    0,
			DMMax:                    2,
			DMStep:                   1,
			SNRThreshold:             5,
			Widths:                   []int{4, 1, 2},
			MaxBadChannelRatio:       0.5,
			CoincidenceBeamThreshold: 2,
		},
	}
}

func TestNormalizeObservationProducesStableDigest(t *testing.T) {
	in := validObservation()
	got, scale, err := NormalizeObservation(in, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	in.Beams[0], in.Beams[1] = in.Beams[1], in.Beams[0]
	in.Search.Widths = []int{2, 4, 1}
	again, _, err := NormalizeObservation(in, time.Unix(99, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got.ContentHash != again.ContentHash {
		t.Fatalf("content hash changed after canonical ordering")
	}
	if got.BeamIDs[0] != "beam-a" || got.Search.Widths[0] != 1 || scale.TotalUnits != 18 {
		t.Fatalf("unexpected normalized order or scale: %#v %#v", got.BeamIDs, scale)
	}
}

func TestNormalizeObservationReturnsSortedFieldErrors(t *testing.T) {
	in := validObservation()
	in.FrequenciesMHz[3] = in.FrequenciesMHz[2]
	in.Beams[0].PowerMatrix[1] = in.Beams[0].PowerMatrix[1][:64]
	in.Beams[1].PowerMatrix[2][7] = math.Inf(1)
	_, _, err := NormalizeObservation(in, time.Unix(0, 0))
	ve, ok := err.(*ValidationError)
	if !ok {
		t.Fatalf("got %T, want validation error", err)
	}
	if len(ve.Errors) != 4 {
		t.Fatalf("got %d errors: %#v", len(ve.Errors), ve.Errors)
	}
	for i := 1; i < len(ve.Errors); i++ {
		if ve.Errors[i-1].Path > ve.Errors[i].Path {
			t.Fatalf("errors are not sorted: %#v", ve.Errors)
		}
	}
}

func TestValidateSearchParametersRejectsDuplicateWidthAndTrialLimit(t *testing.T) {
	params := validObservation().Search
	params.Widths = []int{2, 2, 3}
	params.DMMax = 5000
	_, _, err := ValidateSearchParameters(params)
	if err == nil {
		t.Fatal("expected validation error")
	}
}
