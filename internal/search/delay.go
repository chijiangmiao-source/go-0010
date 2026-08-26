package search

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
)

const dispersionConstant = 4.148808e6

func DMTrials(min, max, step float64) []float64 {
	var trials []float64
	for dm := min; dm <= max+step*1e-9; dm += step {
		trials = append(trials, dm)
	}
	return trials
}

func DelaySamples(dm float64, frequenciesMHz []float64, sampleIntervalUS float64) []int {
	ref := frequenciesMHz[0]
	for _, f := range frequenciesMHz[1:] {
		if f > ref {
			ref = f
		}
	}
	out := make([]int, len(frequenciesMHz))
	for i, f := range frequenciesMHz {
		delayMS := dispersionConstant * dm * (math.Pow(f, -2) - math.Pow(ref, -2))
		out[i] = roundHalfAway(delayMS * 1000 / sampleIntervalUS)
	}
	return out
}

func DelayTableDigest(trials []float64, frequenciesMHz []float64, sampleIntervalUS float64) string {
	table := make([][]int, len(trials))
	for i, dm := range trials {
		table[i] = DelaySamples(dm, frequenciesMHz, sampleIntervalUS)
	}
	payload, _ := json.Marshal(table)
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func roundHalfAway(v float64) int {
	if v >= 0 {
		return int(math.Floor(v + 0.5))
	}
	return int(math.Ceil(v - 0.5))
}
