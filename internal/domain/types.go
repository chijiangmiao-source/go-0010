package domain

import "time"

const (
	MinBeams       = 1
	MaxBeams       = 8
	MinChannels    = 16
	MaxChannels    = 512
	MinSamples     = 128
	MaxSamples     = 8192
	MaxPowerCells  = 4_000_000
	MaxDMTrials    = 4096
	MaxPulseWidth  = 256
	MinPulseWidth  = 1
	HashPrefixSize = 16
)

// Mask marks one known bad power cell before channel quality filtering.
type Mask struct {
	Channel int `json:"channel"`
	Sample  int `json:"sample"`
}

// BeamInput carries one beam's frequency-time power matrix.
type BeamInput struct {
	ID          string      `json:"id"`
	PowerMatrix [][]float64 `json:"power_matrix"`
	Masks       []Mask      `json:"masks,omitempty"`
}

// SearchParameters are the deterministic search controls accepted at import.
type SearchParameters struct {
	DMMin                    float64 `json:"dm_min"`
	DMMax                    float64 `json:"dm_max"`
	DMStep                   float64 `json:"dm_step"`
	SNRThreshold             float64 `json:"snr_threshold"`
	Widths                   []int   `json:"widths"`
	MaxBadChannelRatio       float64 `json:"max_bad_channel_ratio"`
	CoincidenceBeamThreshold int     `json:"coincidence_beam_threshold"`
}

// ObservationInput is the request boundary for observation archiving.
type ObservationInput struct {
	ObservedAt       string           `json:"observed_at"`
	SampleIntervalUS float64          `json:"sample_interval_us"`
	FrequenciesMHz   []float64        `json:"frequencies_mhz"`
	Beams            []BeamInput      `json:"beams"`
	Search           SearchParameters `json:"search_parameters"`
}

// ObservationVersion is the immutable C2 archival result.
type ObservationVersion struct {
	VersionID        string           `json:"version_id"`
	FamilyID         string           `json:"family_id"`
	VersionNo        int              `json:"version_no"`
	CanonicalPayload []byte           `json:"canonical_payload"`
	ContentHash      string           `json:"content_hash"`
	ObservedAt       time.Time        `json:"observed_at"`
	SampleIntervalUS float64          `json:"sample_interval_us"`
	FrequenciesMHz   []float64        `json:"frequencies_mhz"`
	BeamIDs          []string         `json:"beam_ids"`
	PowerMatrices    [][][]float64    `json:"power_matrices"`
	InputMasks       [][]Mask         `json:"input_masks"`
	Search           SearchParameters `json:"search_parameters"`
	CreatedAt        time.Time        `json:"created_at"`
}

// SearchScale describes bounded work units before a task is queued.
type SearchScale struct {
	DMTrials   int `json:"dm_trials"`
	Widths     int `json:"widths"`
	Beams      int `json:"beams"`
	TotalUnits int `json:"total_units"`
}
