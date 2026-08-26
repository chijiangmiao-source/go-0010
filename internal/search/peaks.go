package search

import (
	"fmt"
	"math"
)

func LocalPeaks(values []float64, threshold float64) []int {
	var out []int
	for i, value := range values {
		left := math.Inf(-1)
		right := math.Inf(-1)
		if i > 0 {
			left = values[i-1]
		}
		if i+1 < len(values) {
			right = values[i+1]
		}
		if value > threshold && value > left && value >= right {
			out = append(out, i)
		}
	}
	return out
}

func hitID(beamID string, sample, dmIndex, width int) string {
	return fmt.Sprintf("hit_%s_%06d_%04d_%03d", beamID, sample, dmIndex, width)
}
