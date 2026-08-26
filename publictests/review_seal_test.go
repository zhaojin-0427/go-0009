package publictests

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"testing"
	"time"

	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/service"
)

func TestReviewPayloadVerifiesAndDetectsTampering(t *testing.T) {
	privateKey := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, ed25519.SeedSize))
	publicKey := privateKey.Public().(ed25519.PublicKey)
	dispatches := service.NewDispatchService()
	reviews := service.NewReviewService(dispatches)
	lines := []domain.DispatchLine{{BatchID: "b", BatchVersion: 2, Quantity: 3, EvidenceCutoffSeq: 9}}
	payload, digest, err := reviews.Payload("dispatch-1", 2, lines, "reviewer-1", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || digest == "" {
		t.Fatalf("payload failed: digest=%q err=%v", digest, err)
	}
	signature := ed25519.Sign(privateKey, payload)
	if err := reviews.Verify(publicKey, payload, signature); err != nil {
		t.Fatal(err)
	}
	payload[len(payload)-2] ^= 1
	if err := reviews.Verify(publicKey, payload, signature); err == nil {
		t.Fatal("expected tampered payload to fail")
	}
}

func TestPersistentReviewSealAndReleaseFreesCapacity(t *testing.T) {
	db := openTestStore(t)
	repo := db.Repository()
	ctx := context.Background()
	now := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	admitted, err := repo.AdmitBatch(ctx, domain.BatchAdmission{IdempotencyKey: "release-batch", DrugCode: "RX-S", LotNumber: "S", ExpiryDate: now.AddDate(1, 0, 0), Quantity: 4, UnitCapacity: 5, LocationID: "cold-A", ZoneID: "cold-2-8"}, now)
	if err != nil {
		t.Fatal(err)
	}
	line := domain.DispatchLine{BatchID: admitted.Batch.ID, BatchVersion: 1, Quantity: 4, EvidenceCutoffSeq: 1}
	dispatch, err := repo.CreateDispatch(ctx, domain.DispatchCreate{IdempotencyKey: "release-dispatch", OwnerToken: "owner", Lines: []domain.DispatchLine{line}}, now)
	if err != nil {
		t.Fatal(err)
	}
	privateKey := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{9}, ed25519.SeedSize))
	publicKey := privateKey.Public().(ed25519.PublicKey)
	reviewedAt := now.Add(time.Minute)
	payload, _, err := service.NewReviewService(service.NewDispatchService()).Payload(dispatch.Dispatch.ID, 1, []domain.DispatchLine{line}, "reviewer", reviewedAt)
	if err != nil {
		t.Fatal(err)
	}
	reviewed, err := repo.ReviewDispatch(ctx, domain.ReviewCommand{DispatchID: dispatch.Dispatch.ID, OwnerToken: "owner", ReviewerID: "reviewer", ExpectedVersion: 1, ReviewedAt: reviewedAt, Signature: ed25519.Sign(privateKey, payload)}, publicKey, reviewedAt)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := repo.SealDispatch(ctx, domain.SealCommand{DispatchID: dispatch.Dispatch.ID, SealNumber: "SEAL-PERSIST", ExpectedVersion: reviewed.Dispatch.Version}, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	released, err := repo.ReleaseDispatch(ctx, domain.ReleaseCommand{DispatchID: dispatch.Dispatch.ID, ExpectedVersion: sealed.Dispatch.Version}, now.Add(3*time.Minute))
	if err != nil || released.Dispatch.Status != domain.DispatchReleased {
		t.Fatalf("released=%+v err=%v", released, err)
	}
	location, err := repo.Location(ctx, "cold-A")
	if err != nil || location.OccupiedUnits != 0 {
		t.Fatalf("location=%+v err=%v", location, err)
	}
}

func TestSealDigestIsSortedAndValidated(t *testing.T) {
	seals := service.NewSealService()
	a := []domain.DispatchLine{{BatchID: "b", BatchVersion: 1, Quantity: 1}, {BatchID: "a", BatchVersion: 1, Quantity: 1}}
	b := []domain.DispatchLine{a[1], a[0]}
	hashA, _ := seals.ContentsHash(a)
	hashB, _ := seals.ContentsHash(b)
	box := domain.TransportBox{SealNumber: "seal-1", ContentsHash: hashA, ReviewHash: "review"}
	if hashA != hashB {
		t.Fatal("contents digest changed with line order")
	}
	if err := seals.ValidateRelease(box, hashB, "review"); err != nil {
		t.Fatal(err)
	}
	if err := seals.ValidateRelease(box, "tampered", "review"); err == nil {
		t.Fatal("expected contents mismatch to fail")
	}
}
