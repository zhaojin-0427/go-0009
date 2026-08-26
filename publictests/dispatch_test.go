package publictests

import (
	"context"
	"errors"
	"testing"
	"time"

	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/service"
)

func TestDispatchHashIsIndependentOfLineOrder(t *testing.T) {
	svc := service.NewDispatchService()
	a := []domain.DispatchLine{{BatchID: "b", BatchVersion: 1, Quantity: 2}, {BatchID: "a", BatchVersion: 3, Quantity: 1}}
	b := []domain.DispatchLine{a[1], a[0]}
	hashA, normalized, err := svc.RequestHash(a)
	if err != nil {
		t.Fatal(err)
	}
	hashB, _, err := svc.RequestHash(b)
	if err != nil || hashA != hashB || normalized[0].BatchID != "a" {
		t.Fatalf("hashA=%s hashB=%s normalized=%+v err=%v", hashA, hashB, normalized, err)
	}
}

func TestPersistentPickLockHasSingleWinnerAndCancelReleases(t *testing.T) {
	db := openTestStore(t)
	repo := db.Repository()
	ctx := context.Background()
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	admitted, err := repo.AdmitBatch(ctx, domain.BatchAdmission{IdempotencyKey: "lock-batch", DrugCode: "RX-L", LotNumber: "L", ExpiryDate: now.AddDate(1, 0, 0), Quantity: 10, UnitCapacity: 1, LocationID: "cold-A", ZoneID: "cold-2-8"}, now)
	if err != nil {
		t.Fatal(err)
	}
	line := domain.DispatchLine{BatchID: admitted.Batch.ID, BatchVersion: 1, Quantity: 3}
	first, err := repo.CreateDispatch(ctx, domain.DispatchCreate{IdempotencyKey: "dispatch-a", OwnerToken: "owner-a", Lines: []domain.DispatchLine{line}}, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.CreateDispatch(ctx, domain.DispatchCreate{IdempotencyKey: "dispatch-b", OwnerToken: "owner-b", Lines: []domain.DispatchLine{{BatchID: line.BatchID, BatchVersion: 2, Quantity: 2}}}, now)
	var failure *domain.Error
	if !errors.As(err, &failure) || failure.Code != domain.CodeLockConflict {
		t.Fatalf("expected lock conflict, got %v", err)
	}
	cancelled, err := repo.CancelDispatch(ctx, domain.DispatchMutation{DispatchID: first.Dispatch.ID, OwnerToken: "owner-a", ExpectedVersion: 1}, now)
	if err != nil || cancelled.Dispatch.Status != domain.DispatchCancelled {
		t.Fatalf("cancel=%+v err=%v", cancelled, err)
	}
	batch, err := repo.Batch(ctx, line.BatchID)
	if err != nil || batch.ReservedQuantity != 0 || batch.Status != domain.BatchStored {
		t.Fatalf("batch=%+v err=%v", batch, err)
	}
}

func TestDispatchRejectsDuplicateBatch(t *testing.T) {
	lines := []domain.DispatchLine{{BatchID: "a", BatchVersion: 1, Quantity: 1}, {BatchID: "a", BatchVersion: 1, Quantity: 2}}
	if _, _, err := service.NewDispatchService().RequestHash(lines); err == nil {
		t.Fatal("expected duplicate batch to fail")
	}
}
