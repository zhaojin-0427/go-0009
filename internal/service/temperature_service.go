package service

import (
	"time"

	"pharma-cold-chain-custody/internal/domain"
)

// TemperatureService performs calibration, monotonic-time and closed-boundary decisions.
type TemperatureService struct{}

func NewTemperatureService() *TemperatureService { return &TemperatureService{} }

func (s *TemperatureService) Decide(probe domain.Probe, zone domain.TemperatureZone, sampledAt time.Time, value int64) (domain.SampleDecision, error) {
	if probe.ZoneID != zone.ID {
		return "", domain.NewError(domain.CodeZoneMismatch, "probe is assigned to a different temperature zone")
	}
	if !probe.LastValidSampleAt.IsZero() && sampledAt.Before(probe.LastValidSampleAt) {
		return "", domain.NewError(domain.CodeInvalid, "sample time precedes the last valid sample")
	}
	if !probe.CalibratedAt(sampledAt) {
		return domain.SampleCalibrationExpired, nil
	}
	if !zone.Contains(value) {
		return domain.SampleOutOfRange, nil
	}
	return domain.SampleAccepted, nil
}
