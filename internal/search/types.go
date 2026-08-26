package search

import "radio-transient-dedispersion-review/internal/domain"

const AlgorithmVersion = "dedispersion-foundation-v1"

type ChannelQuality struct {
	BeamID      string `json:"beam_id"`
	Channel     int    `json:"channel"`
	Valid       bool   `json:"valid"`
	Reason      string `json:"reason,omitempty"`
	MaskedCount int    `json:"masked_count"`
}

type RawHit struct {
	HitID        string  `json:"hit_id"`
	BeamID       string  `json:"beam_id"`
	Sample       int     `json:"sample"`
	DMIndex      int     `json:"dm_index"`
	DMValue      float64 `json:"dm_value"`
	WidthSamples int     `json:"width_samples"`
	SNR          float64 `json:"snr"`
}

type Cluster struct {
	ClusterID         string   `json:"cluster_id"`
	RepresentativeHit RawHit   `json:"representative_hit"`
	MemberHitIDs      []string `json:"member_hit_ids"`
}

type AutomaticClass string

const (
	ClassPulseCandidate        AutomaticClass = "pulse_candidate"
	ClassBroadbandInterference AutomaticClass = "broadband_interference"
)

type Candidate struct {
	CandidateID       string         `json:"candidate_id"`
	RepresentativeHit RawHit         `json:"representative_hit"`
	MemberHitIDs      []string       `json:"member_hit_ids"`
	BeamIDs           []string       `json:"beam_ids"`
	ArrivalSample     int            `json:"arrival_sample"`
	DMValue           float64        `json:"dm_value"`
	WidthSamples      int            `json:"width_samples"`
	SNR               float64        `json:"snr"`
	AutomaticClass    AutomaticClass `json:"automatic_class"`
	PriorityKey       string         `json:"priority_key"`
	LineageDigest     string         `json:"lineage_digest"`
}

type Artifact struct {
	TaskID           string           `json:"task_id"`
	RunGeneration    int              `json:"run_generation"`
	AlgorithmVersion string           `json:"algorithm_version"`
	DelayTableDigest string           `json:"delay_table_digest"`
	ChannelQuality   []ChannelQuality `json:"channel_quality"`
	RawHits          []RawHit         `json:"raw_hits"`
	Clusters         []Cluster        `json:"clusters"`
	Candidates       []Candidate      `json:"candidates"`
	ScientificDigest string           `json:"scientific_digest"`
}

type Searcher interface {
	Search(version domain.ObservationVersion, taskID string, runGeneration int, workers int) (Artifact, error)
}
