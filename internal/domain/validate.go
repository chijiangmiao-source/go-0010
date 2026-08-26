package domain

import (
	"fmt"
	"math"
	"sort"
	"time"
)

func ValidateSearchParameters(in SearchParameters) (SearchParameters, SearchScale, error) {
	var errs ValidationError
	out := in
	if !finite(in.DMMin) {
		errs.add("search_parameters.dm_min", "not_finite")
	}
	if !finite(in.DMMax) {
		errs.add("search_parameters.dm_max", "not_finite")
	}
	if !finite(in.DMStep) || in.DMStep <= 0 {
		errs.add("search_parameters.dm_step", "invalid")
	}
	if !finite(in.SNRThreshold) || in.SNRThreshold <= 0 {
		errs.add("search_parameters.snr_threshold", "invalid")
	}
	if !finite(in.MaxBadChannelRatio) || in.MaxBadChannelRatio < 0 || in.MaxBadChannelRatio > 1 {
		errs.add("search_parameters.max_bad_channel_ratio", "invalid")
	}
	if in.CoincidenceBeamThreshold < MinBeams || in.CoincidenceBeamThreshold > MaxBeams {
		errs.add("search_parameters.coincidence_beam_threshold", "invalid")
	}
	out.Widths = append([]int(nil), in.Widths...)
	sort.Ints(out.Widths)
	seen := map[int]bool{}
	for i, width := range out.Widths {
		path := fmt.Sprintf("search_parameters.widths[%d]", i)
		if width < MinPulseWidth || width > MaxPulseWidth || !isPowerOfTwo(width) {
			errs.add(path, "invalid_width")
		}
		if seen[width] {
			errs.add(path, "duplicate_width")
		}
		seen[width] = true
	}
	if len(out.Widths) == 0 {
		errs.add("search_parameters.widths", "required")
	}
	trials := 0
	if finite(in.DMMin) && finite(in.DMMax) && finite(in.DMStep) && in.DMStep > 0 {
		if in.DMMax < in.DMMin {
			errs.add("search_parameters.dm_max", "less_than_min")
		} else {
			trials = int(math.Floor((in.DMMax-in.DMMin)/in.DMStep+1e-9)) + 1
			if trials > MaxDMTrials {
				errs.add("search_parameters", "too_many_dm_trials")
			}
		}
	}
	scale := SearchScale{DMTrials: trials, Widths: len(out.Widths)}
	return out, scale, errs.nilIfEmpty()
}

func validateObservationShape(in ObservationInput) (time.Time, SearchParameters, SearchScale, error) {
	var errs ValidationError
	observedAt, err := time.Parse(time.RFC3339Nano, in.ObservedAt)
	if err != nil {
		errs.add("observed_at", "invalid_time")
	}
	if !finite(in.SampleIntervalUS) || in.SampleIntervalUS <= 0 {
		errs.add("sample_interval_us", "invalid")
	}
	if len(in.Beams) < MinBeams || len(in.Beams) > MaxBeams {
		errs.add("beams", "invalid_count")
	}
	if len(in.FrequenciesMHz) < MinChannels || len(in.FrequenciesMHz) > MaxChannels {
		errs.add("frequencies_mhz", "invalid_count")
	}
	for i, f := range in.FrequenciesMHz {
		if !finite(f) {
			errs.add(fmt.Sprintf("frequencies_mhz[%d]", i), "not_finite")
		}
		if i > 0 && f <= in.FrequenciesMHz[i-1] {
			errs.add(fmt.Sprintf("frequencies_mhz[%d]", i), "not_strictly_increasing")
		}
	}
	params, scale, paramErr := ValidateSearchParameters(in.Search)
	if ve, ok := paramErr.(*ValidationError); ok {
		errs.Errors = append(errs.Errors, ve.Errors...)
	}
	channelCount := len(in.FrequenciesMHz)
	sampleCount := -1
	ids := map[string]bool{}
	total := 0
	for bi, beam := range in.Beams {
		if beam.ID == "" {
			errs.add(fmt.Sprintf("beams[%d].id", bi), "required")
		}
		if ids[beam.ID] {
			errs.add(fmt.Sprintf("beams[%d].id", bi), "duplicate")
		}
		ids[beam.ID] = true
		if len(beam.PowerMatrix) != channelCount {
			errs.add(fmt.Sprintf("beams[%d].power_matrix", bi), "channel_count_mismatch")
			continue
		}
		for ci, channel := range beam.PowerMatrix {
			if sampleCount == -1 && len(channel) > 0 {
				sampleCount = len(channel)
			}
			if len(channel) < MinSamples || len(channel) > MaxSamples {
				errs.add(fmt.Sprintf("beams[%d].power_matrix[%d]", bi, ci), "invalid_sample_count")
			}
			if sampleCount != -1 && len(channel) != sampleCount {
				errs.add(fmt.Sprintf("beams[%d].power_matrix[%d]", bi, ci), "sample_count_mismatch")
			}
			for si, value := range channel {
				if !finite(value) {
					errs.add(fmt.Sprintf("beams[%d].power_matrix[%d][%d]", bi, ci, si), "not_finite")
				}
			}
			total += len(channel)
		}
		for mi, mask := range beam.Masks {
			if mask.Channel < 0 || mask.Channel >= channelCount || sampleCount >= 0 && (mask.Sample < 0 || mask.Sample >= sampleCount) {
				errs.add(fmt.Sprintf("beams[%d].masks[%d]", bi, mi), "out_of_range")
			}
		}
	}
	if total > MaxPowerCells {
		errs.add("beams", "too_many_power_cells")
	}
	scale.Beams = len(in.Beams)
	scale.TotalUnits = scale.DMTrials * scale.Widths * scale.Beams
	return observedAt, params, scale, errs.nilIfEmpty()
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isPowerOfTwo(v int) bool {
	return v > 0 && v&(v-1) == 0
}
