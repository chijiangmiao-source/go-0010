package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"
)

type canonicalObservation struct {
	ObservedAt       string           `json:"observed_at"`
	SampleIntervalUS float64          `json:"sample_interval_us"`
	FrequenciesMHz   []float64        `json:"frequencies_mhz"`
	Beams            []canonicalBeam  `json:"beams"`
	Search           SearchParameters `json:"search_parameters"`
}

type canonicalBeam struct {
	ID          string      `json:"id"`
	PowerMatrix [][]float64 `json:"power_matrix"`
	Masks       []Mask      `json:"masks,omitempty"`
}

// NormalizeObservation implements the C2 immutable archival boundary.
func NormalizeObservation(in ObservationInput, createdAt time.Time) (ObservationVersion, SearchScale, error) {
	observedAt, params, scale, err := validateObservationShape(in)
	if err != nil {
		return ObservationVersion{}, SearchScale{}, err
	}
	beams := append([]BeamInput(nil), in.Beams...)
	sort.Slice(beams, func(i, j int) bool { return beams[i].ID < beams[j].ID })
	cbeams := make([]canonicalBeam, len(beams))
	beamIDs := make([]string, len(beams))
	powers := make([][][]float64, len(beams))
	masks := make([][]Mask, len(beams))
	for i, beam := range beams {
		beamIDs[i] = beam.ID
		powers[i] = cloneMatrix(beam.PowerMatrix)
		masks[i] = append([]Mask(nil), beam.Masks...)
		sort.Slice(masks[i], func(a, b int) bool {
			if masks[i][a].Channel == masks[i][b].Channel {
				return masks[i][a].Sample < masks[i][b].Sample
			}
			return masks[i][a].Channel < masks[i][b].Channel
		})
		cbeams[i] = canonicalBeam{ID: beam.ID, PowerMatrix: powers[i], Masks: masks[i]}
	}
	payload, err := json.Marshal(canonicalObservation{
		ObservedAt:       observedAt.UTC().Format(time.RFC3339Nano),
		SampleIntervalUS: in.SampleIntervalUS,
		FrequenciesMHz:   append([]float64(nil), in.FrequenciesMHz...),
		Beams:            cbeams,
		Search:           params,
	})
	if err != nil {
		return ObservationVersion{}, SearchScale{}, err
	}
	sum := sha256.Sum256(payload)
	hash := hex.EncodeToString(sum[:])
	return ObservationVersion{
		VersionID:        "ov_" + hash[:HashPrefixSize],
		FamilyID:         "of_" + hash[:12],
		VersionNo:        1,
		CanonicalPayload: payload,
		ContentHash:      hash,
		ObservedAt:       observedAt.UTC(),
		SampleIntervalUS: in.SampleIntervalUS,
		FrequenciesMHz:   append([]float64(nil), in.FrequenciesMHz...),
		BeamIDs:          beamIDs,
		PowerMatrices:    powers,
		InputMasks:       masks,
		Search:           params,
		CreatedAt:        createdAt.UTC(),
	}, scale, nil
}

func cloneMatrix(in [][]float64) [][]float64 {
	out := make([][]float64, len(in))
	for i := range in {
		out[i] = append([]float64(nil), in[i]...)
	}
	return out
}
