package publictests

import (
	"context"
	"time"

	"pharma-cold-chain-custody/internal/audit"
	"pharma-cold-chain-custody/internal/domain"
)

type fixedClock struct{ value time.Time }

func (c fixedClock) Now() time.Time { return c.value }

type fakeQueries struct {
	batch    domain.Batch
	location domain.StorageLocation
	events   []audit.Event
	err      error
}

func (q fakeQueries) Batch(context.Context, string) (domain.Batch, error) {
	return q.batch, q.err
}

func (q fakeQueries) Location(context.Context, string) (domain.StorageLocation, error) {
	return q.location, q.err
}

func (q fakeQueries) AuditAfter(context.Context, int64, int) ([]audit.Event, error) {
	return q.events, q.err
}

func validBatch() domain.Batch {
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return domain.Batch{
		ID: "batch-1", DrugCode: "drug-1", LotNumber: "lot-1",
		ExpiryDate: stamp.AddDate(1, 0, 0), Quantity: 10, UnitCapacity: 2,
		LocationID: "location-1", Status: domain.BatchReceived, Version: 1,
		CreatedAt: stamp, UpdatedAt: stamp,
	}
}
