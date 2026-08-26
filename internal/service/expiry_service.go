package service

import (
	"time"

	"pharma-cold-chain-custody/internal/domain"
)

// ExpiryAssessment contains threshold alerts and whether a batch must freeze.
type ExpiryAssessment struct {
	RemainingDays int
	Thresholds    []int
	Freeze        bool
}

type ExpiryService struct{ clock Clock }

func NewExpiryService(clock Clock) *ExpiryService { return &ExpiryService{clock: clock} }

func (s *ExpiryService) Assess(batch domain.Batch) ExpiryAssessment {
	now := utcDate(s.clock.Now())
	expiry := utcDate(batch.ExpiryDate)
	days := int(expiry.Sub(now) / (24 * time.Hour))
	assessment := ExpiryAssessment{RemainingDays: days, Freeze: days <= 0}
	for _, threshold := range []int{90, 30, 7} {
		if days <= threshold {
			assessment.Thresholds = append(assessment.Thresholds, threshold)
		}
	}
	return assessment
}

func utcDate(value time.Time) time.Time {
	value = value.UTC()
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}
