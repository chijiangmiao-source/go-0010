package search

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"

	"radio-transient-dedispersion-review/internal/domain"
)

type Engine struct{}

func NewEngine() Engine {
	return Engine{}
}

func (Engine) Search(version domain.ObservationVersion, taskID string, runGeneration int, workers int) (Artifact, error) {
	trials := DMTrials(version.Search.DMMin, version.Search.DMMax, version.Search.DMStep)
	delayDigest := DelayTableDigest(trials, version.FrequenciesMHz, version.SampleIntervalUS)
	var qualities []ChannelQuality
	var hits []RawHit
	activeBeams := 0
	for bi, beamID := range version.BeamIDs {
		normalized := normalizeBeam(beamID, version.PowerMatrices[bi], version.InputMasks[bi], version.Search.MaxBadChannelRatio)
		qualities = append(qualities, normalized.quality...)
		if validRatio(normalized.valid) < 1-version.Search.MaxBadChannelRatio {
			continue
		}
		activeBeams++
		for di, dm := range trials {
			delays := DelaySamples(dm, version.FrequenciesMHz, version.SampleIntervalUS)
			series, ok := dedisperse(normalized, delays)
			if !ok {
				continue
			}
			for _, width := range version.Search.Widths {
				matched := boxcar(series, width)
				for _, sample := range LocalPeaks(matched, version.Search.SNRThreshold) {
					snr := matched[sample]
					if math.IsNaN(snr) || math.IsInf(snr, 0) {
						return Artifact{}, errors.New("non_finite_search_result")
					}
					hits = append(hits, RawHit{
						HitID:        hitID(beamID, sample, di, width),
						BeamID:       beamID,
						Sample:       sample,
						DMIndex:      di,
						DMValue:      dm,
						WidthSamples: width,
						SNR:          snr,
					})
				}
			}
		}
	}
	if activeBeams == 0 {
		return Artifact{}, errors.New("no_valid_beams")
	}
	sortHits(hits)
	clusters, candidates := ClusterHits(version.ContentHash, hits, version.Search.CoincidenceBeamThreshold)
	artifact := Artifact{
		TaskID:           taskID,
		RunGeneration:    runGeneration,
		AlgorithmVersion: AlgorithmVersion,
		DelayTableDigest: delayDigest,
		ChannelQuality:   qualities,
		RawHits:          hits,
		Clusters:         clusters,
		Candidates:       candidates,
	}
	artifact.ScientificDigest = scientificDigest(artifact)
	return artifact, nil
}

func dedisperse(beam normalizedBeam, delays []int) ([]float64, bool) {
	if len(beam.values) == 0 {
		return nil, false
	}
	maxDelay := 0
	validCount := 0
	for i, valid := range beam.valid {
		if valid {
			validCount++
			if delays[i] > maxDelay {
				maxDelay = delays[i]
			}
		}
	}
	if validCount == 0 || maxDelay >= len(beam.values[0]) {
		return nil, false
	}
	limit := len(beam.values[0]) - maxDelay
	out := make([]float64, limit)
	comp := make([]float64, limit)
	for ci, channel := range beam.values {
		if !beam.valid[ci] {
			continue
		}
		shift := delays[ci]
		// Compensated summation across channels in stable index order:
		// high-dynamic-range observations carry large opposing channels
		// whose residual is the signal; naive accumulation or float32
		// rounding erases the marginal pulse that should clear threshold.
		for sample := 0; sample < limit; sample++ {
			x := channel[sample+shift]
			y := x - comp[sample]
			t := out[sample] + y
			comp[sample] = (t - out[sample]) - y
			out[sample] = t
		}
	}
	scale := math.Sqrt(float64(validCount))
	for i := range out {
		out[i] /= scale
	}
	return out, true
}

func boxcar(values []float64, width int) []float64 {
	out := make([]float64, len(values))
	if width <= 1 {
		copy(out, values)
		return out
	}
	var sum float64
	for i := range values {
		sum += values[i]
		if i >= width {
			sum -= values[i-width]
		}
		if i >= width-1 {
			center := i - width/2
			out[center] = sum / math.Sqrt(float64(width))
		}
	}
	return out
}

func validRatio(valid []bool) float64 {
	if len(valid) == 0 {
		return 0
	}
	count := 0
	for _, v := range valid {
		if v {
			count++
		}
	}
	return float64(count) / float64(len(valid))
}

func scientificDigest(artifact Artifact) string {
	payload, _ := json.Marshal(struct {
		AlgorithmVersion string      `json:"algorithm_version"`
		DelayTableDigest string      `json:"delay_table_digest"`
		RawHits          []RawHit    `json:"raw_hits"`
		Clusters         []Cluster   `json:"clusters"`
		Candidates       []Candidate `json:"candidates"`
	}{
		AlgorithmVersion: artifact.AlgorithmVersion,
		DelayTableDigest: artifact.DelayTableDigest,
		RawHits:          artifact.RawHits,
		Clusters:         artifact.Clusters,
		Candidates:       artifact.Candidates,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
