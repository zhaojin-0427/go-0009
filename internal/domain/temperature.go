package domain

import "time"

// SampleDecision is the persisted outcome of temperature evidence evaluation.
type SampleDecision string

const (
	SampleAccepted           SampleDecision = "ACCEPTED"
	SampleOutOfRange         SampleDecision = "OUT_OF_RANGE"
	SampleCalibrationExpired SampleDecision = "CALIBRATION_EXPIRED"
)

type TemperatureZone struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	MinMilliCelsius int64  `json:"min_milli_celsius"`
	MaxMilliCelsius int64  `json:"max_milli_celsius"`
}

// Contains uses a closed interval, including both configured limits.
func (z TemperatureZone) Contains(value int64) bool {
	return value >= z.MinMilliCelsius && value <= z.MaxMilliCelsius
}

type Probe struct {
	ID                string    `json:"id"`
	ZoneID            string    `json:"zone_id"`
	CalibratedFrom    time.Time `json:"calibrated_from"`
	CalibratedUntil   time.Time `json:"calibrated_until"`
	LastValidSampleAt time.Time `json:"last_valid_sample_at,omitempty"`
	Version           int64     `json:"version"`
}

func (p Probe) CalibratedAt(at time.Time) bool {
	return !at.Before(p.CalibratedFrom) && !at.After(p.CalibratedUntil)
}

type TemperatureSample struct {
	ID                string         `json:"id"`
	ProbeID           string         `json:"probe_id"`
	SampleKey         string         `json:"sample_key"`
	SampledAt         time.Time      `json:"sampled_at"`
	ValueMilliCelsius int64          `json:"value_milli_celsius"`
	Decision          SampleDecision `json:"decision"`
	RequestHash       string         `json:"request_hash"`
}

type ExpiryAlert struct {
	ID            string    `json:"id"`
	BatchID       string    `json:"batch_id"`
	ThresholdDays int       `json:"threshold_days"`
	ObservedDate  time.Time `json:"observed_date"`
	EventSeq      int64     `json:"event_seq"`
}
