package search

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"sync"

	"radio-transient-dedispersion-review/internal/domain"
)

// ErrCancelled is returned by Search when an in-flight search is aborted
// because the owning task was cancelled.
var ErrCancelled = errors.New("search_cancelled")

type Engine struct {
	state *engineState
}

type engineState struct {
	mu      sync.Mutex
	cancels map[string]chan struct{}
}

func NewEngine() Engine {
	return Engine{state: &engineState{cancels: map[string]chan struct{}{}}}
}

// Cancel signals any in-flight Search for taskID to abort. It reports whether
// a search was registered and has now been signalled to stop. It is safe to
// call when no search is running, and idempotent if called more than once.
func (e Engine) Cancel(taskID string) bool {
	if e.state == nil {
		return false
	}
	e.state.mu.Lock()
	defer e.state.mu.Unlock()
	ch, ok := e.state.cancels[taskID]
	if !ok {
		return false
	}
	select {
	case <-ch:
		// Already closed by another caller.
	default:
		close(ch)
	}
	return true
}

func (e Engine) register(taskID string) <-chan struct{} {
	if e.state == nil {
		return nil
	}
	ch := make(chan struct{})
	e.state.mu.Lock()
	e.state.cancels[taskID] = ch
	e.state.mu.Unlock()
	return ch
}

func (e Engine) unregister(taskID string) {
	if e.state == nil {
		return
	}
	e.state.mu.Lock()
	delete(e.state.cancels, taskID)
	e.state.mu.Unlock()
}

func (e Engine) cancelled(stop <-chan struct{}) bool {
	if stop == nil {
		return false
	}
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

func (e Engine) Search(version domain.ObservationVersion, taskID string, runGeneration int, workers int) (Artifact, error) {
	stop := e.register(taskID)
	defer e.unregister(taskID)
	trials := DMTrials(version.Search.DMMin, version.Search.DMMax, version.Search.DMStep)
	delayDigest := DelayTableDigest(trials, version.FrequenciesMHz, version.SampleIntervalUS)
	var qualities []ChannelQuality
	var hits []RawHit
	activeBeams := 0
	for bi, beamID := range version.BeamIDs {
		if e.cancelled(stop) {
			return Artifact{}, ErrCancelled
		}
		normalized := normalizeBeam(beamID, version.PowerMatrices[bi], version.InputMasks[bi], version.Search.MaxBadChannelRatio)
		qualities = append(qualities, normalized.quality...)
		if validRatio(normalized.valid) < 1-version.Search.MaxBadChannelRatio {
			continue
		}
		activeBeams++
		for di, dm := range trials {
			if e.cancelled(stop) {
				return Artifact{}, ErrCancelled
			}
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
	compensation := make([]float64, limit)
	for ci, channel := range beam.values {
		if !beam.valid[ci] {
			continue
		}
		shift := delays[ci]
		for sample := 0; sample < limit; sample++ {
			y := channel[sample+shift] - compensation[sample]
			t := out[sample] + y
			compensation[sample] = (t - out[sample]) - y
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
