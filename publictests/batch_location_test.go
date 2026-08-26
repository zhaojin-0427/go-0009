package publictests

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/service"
)

func TestBatchAdmissionChecksCapacityAndZone(t *testing.T) {
	svc := service.NewBatchService()
	batch := validBatch()
	location := domain.StorageLocation{ID: batch.LocationID, ZoneID: "cold", CapacityUnits: 20}
	if err := svc.ValidateAdmission(batch, location, "cold"); err != nil {
		t.Fatalf("expected valid admission: %v", err)
	}
	location.CapacityUnits = 19
	var failure *domain.Error
	if err := svc.ValidateAdmission(batch, location, "cold"); !errors.As(err, &failure) || failure.Code != domain.CodeCapacityExceeded {
		t.Fatalf("expected capacity failure, got %v", err)
	}
	location.CapacityUnits = 20
	if err := svc.ValidateAdmission(batch, location, "frozen"); !errors.As(err, &failure) || failure.Code != domain.CodeZoneMismatch {
		t.Fatalf("expected zone failure, got %v", err)
	}
}

func TestPersistentAdmissionIsDurablyIdempotent(t *testing.T) {
	db := openTestStore(t)
	repo := db.Repository()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	command := domain.BatchAdmission{IdempotencyKey: "admit-once", DrugCode: "RX-1", LotNumber: "LOT-A", ExpiryDate: now.AddDate(1, 0, 0), Quantity: 5, UnitCapacity: 2, LocationID: "cold-A", ZoneID: "cold-2-8", Actor: "test"}
	first, err := repo.AdmitBatch(context.Background(), command, now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := repo.AdmitBatch(context.Background(), command, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if first.Batch.ID != second.Batch.ID || first.Location.OccupiedUnits != 10 || second.Location.OccupiedUnits != 10 {
		t.Fatalf("idempotent admission changed: first=%+v second=%+v", first, second)
	}
	location, err := repo.Location(context.Background(), "cold-A")
	if err != nil || location.OccupiedUnits != 10 {
		t.Fatalf("location=%+v err=%v", location, err)
	}
}

func TestConcurrentAdmissionCannotOverfillLocation(t *testing.T) {
	db := openTestStore(t)
	ctx := context.Background()
	_, err := db.DB().Exec(`UPDATE storage_locations SET capacity_units=10 WHERE id='cold-A'`)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	start := make(chan struct{})
	results := make(chan error, 2)
	var wait sync.WaitGroup
	for i := 0; i < 2; i++ {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			<-start
			_, err := db.Repository().AdmitBatch(ctx, domain.BatchAdmission{IdempotencyKey: fmt.Sprintf("cap-%d", i), DrugCode: fmt.Sprintf("RX-%d", i), LotNumber: "L", ExpiryDate: now.AddDate(1, 0, 0), Quantity: 6, UnitCapacity: 1, LocationID: "cold-A", ZoneID: "cold-2-8"}, now)
			results <- err
		}(i)
	}
	close(start)
	wait.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		}
	}
	location, err := db.Repository().Location(ctx, "cold-A")
	if err != nil || success != 1 || location.OccupiedUnits != 6 {
		t.Fatalf("success=%d location=%+v err=%v", success, location, err)
	}
}

func TestBatchMoveRejectsStaleVersionWithoutMutation(t *testing.T) {
	svc := service.NewBatchService()
	batch := validBatch()
	batch.Status = domain.BatchStored
	from := domain.StorageLocation{ID: "location-1", ZoneID: "cold", CapacityUnits: 50, OccupiedUnits: 20, Version: 1}
	to := domain.StorageLocation{ID: "location-2", ZoneID: "cold", CapacityUnits: 50, Version: 1}
	gotBatch, gotFrom, gotTo, err := svc.Move(batch, 99, from, to, "cold", time.Now())
	if err == nil || gotBatch != batch || gotFrom != from || gotTo != to {
		t.Fatalf("stale move changed state: batch=%+v from=%+v to=%+v err=%v", gotBatch, gotFrom, gotTo, err)
	}
}

func TestFreezeRemembersSourceAndUnfreezesToStored(t *testing.T) {
	batch := validBatch()
	batch.Status = domain.BatchPicking
	stamp := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	if err := batch.Transition(1, domain.BatchFrozen, stamp); err != nil {
		t.Fatal(err)
	}
	if batch.StatusBeforeFreeze != domain.BatchPicking {
		t.Fatalf("freeze source = %q", batch.StatusBeforeFreeze)
	}
	if err := batch.Transition(2, domain.BatchStored, stamp.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if batch.Status != domain.BatchStored || batch.StatusBeforeFreeze != "" || batch.Version != 3 {
		t.Fatalf("unexpected thaw result: %+v", batch)
	}
}
