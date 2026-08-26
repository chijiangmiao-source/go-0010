package search

import (
	"math"
	"sort"

	"radio-transient-dedispersion-review/internal/domain"
)

type normalizedBeam struct {
	beamID  string
	values  [][]float64
	valid   []bool
	quality []ChannelQuality
}

func normalizeBeam(beamID string, matrix [][]float64, masks []domain.Mask, maxBadRatio float64) normalizedBeam {
	masked := map[[2]int]bool{}
	for _, mask := range masks {
		masked[[2]int{mask.Channel, mask.Sample}] = true
	}
	out := normalizedBeam{
		beamID: beamID,
		values: make([][]float64, len(matrix)),
		valid:  make([]bool, len(matrix)),
	}
	for ci, channel := range matrix {
		out.values[ci] = make([]float64, len(channel))
		samples := make([]float64, 0, len(channel))
		maskedCount := 0
		for si, value := range channel {
			if masked[[2]int{ci, si}] {
				maskedCount++
				continue
			}
			samples = append(samples, value)
		}
		reason := ""
		if len(samples) < 3 {
			reason = "insufficient_samples"
		}
		if float64(maskedCount)/float64(len(channel)) > maxBadRatio {
			reason = "too_many_masked_samples"
		}
		med := median(samples)
		deviations := make([]float64, len(samples))
		for i, sample := range samples {
			deviations[i] = math.Abs(sample - med)
		}
		scale := median(deviations)
		if scale == 0 || math.IsNaN(scale) {
			reason = "zero_scale"
		}
		if reason == "" {
			out.valid[ci] = true
			for si, value := range channel {
				if masked[[2]int{ci, si}] {
					continue
				}
				out.values[ci][si] = (value - med) / scale
			}
		}
		out.quality = append(out.quality, ChannelQuality{
			BeamID:      beamID,
			Channel:     ci,
			Valid:       out.valid[ci],
			Reason:      reason,
			MaskedCount: maskedCount,
		})
	}
	return out
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return math.NaN()
	}
	cp := append([]float64(nil), values...)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}
