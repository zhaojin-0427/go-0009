package service

import (
	"time"

	"pharma-cold-chain-custody/internal/domain"
)

// BatchService owns batch/location admission rules that precede an atomic repository write.
type BatchService struct{}

func NewBatchService() *BatchService { return &BatchService{} }

// ValidateAdmission checks zone, aggregate and initial-state invariants.
func (s *BatchService) ValidateAdmission(batch domain.Batch, location domain.StorageLocation, batchZone string) error {
	if err := batch.Validate(); err != nil {
		return err
	}
	if batch.Status != domain.BatchReceived || batch.Version != 1 {
		return domain.NewError(domain.CodeInvalid, "new batches must be RECEIVED at version 1")
	}
	if batch.LocationID != location.ID || batchZone != location.ZoneID {
		return domain.NewError(domain.CodeZoneMismatch, "batch temperature zone does not match location")
	}
	copy := location
	return copy.Allocate(batch.OccupiedUnits())
}

// Move validates optimistic version and capacity without mutating either supplied aggregate.
func (s *BatchService) Move(batch domain.Batch, expected int64, from, to domain.StorageLocation, toZone string, at time.Time) (domain.Batch, domain.StorageLocation, domain.StorageLocation, error) {
	if batch.Version != expected {
		err := domain.NewError(domain.CodeStaleBatchVersion, "batch version is stale")
		err.CurrentVersion = batch.Version
		return batch, from, to, err
	}
	if batch.Status == domain.BatchReviewed || batch.Status == domain.BatchSealed || batch.Status == domain.BatchReleased {
		return batch, from, to, domain.NewError(domain.CodeImmutableAfterReview, "reviewed batch location is immutable")
	}
	if batch.LocationID != from.ID || to.ZoneID != toZone {
		return batch, from, to, domain.NewError(domain.CodeZoneMismatch, "target location has a different temperature zone")
	}
	units := batch.OccupiedUnits()
	if err := to.Allocate(units); err != nil {
		return batch, from, to, err
	}
	if err := from.Release(units); err != nil {
		return batch, from, to, err
	}
	batch.LocationID = to.ID
	batch.Version++
	batch.UpdatedAt = at.UTC()
	return batch, from, to, nil
}
