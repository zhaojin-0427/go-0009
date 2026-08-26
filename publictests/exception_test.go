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

func TestExceptionRequiresCompleteEvidence(t *testing.T) {
	exception := domain.ColdChainException{ID: "e", Disposition: "release"}
	if _, err := service.NewExceptionService().ResolutionPayload(exception); err == nil {
		t.Fatal("expected missing sample and transfer to fail")
	}
}

func TestPersistentExceptionResolutionUnfreezesAtomically(t *testing.T) {
	db := openTestStore(t)
	repo := db.Repository()
	ctx := context.Background()
	now := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	admitted, err := repo.AdmitBatch(ctx, domain.BatchAdmission{IdempotencyKey: "exception-batch", DrugCode: "RX-E", LotNumber: "E", ExpiryDate: now.AddDate(1, 0, 0), Quantity: 3, UnitCapacity: 1, LocationID: "cold-A", ZoneID: "cold-2-8"}, now)
	if err != nil {
		t.Fatal(err)
	}
	out, err := repo.SubmitSample(ctx, domain.SampleSubmission{ProbeID: "probe-1", SampleKey: "exception-reading", SampledAt: now, ValueMilliCelsius: 9000}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = repo.AddRetainedSample(ctx, domain.RetainedSampleCommand{ExceptionID: out.ExceptionID, BatchID: admitted.Batch.ID, SampleCode: "RS-1", Quantity: 1, StorageLocation: "quality-lab", Custodian: "alice", CollectedAt: now}, now); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.AddTransfer(ctx, domain.TransferCommand{ExceptionID: out.ExceptionID, From: "alice", To: "bob", TransferredAt: now.Add(time.Minute)}, now); err != nil {
		t.Fatal(err)
	}
	privateKey := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{4}, ed25519.SeedSize))
	publicKey := privateKey.Public().(ed25519.PublicKey)
	evidence, err := repo.Exception(ctx, out.ExceptionID)
	if err != nil {
		t.Fatal(err)
	}
	evidence.Disposition = "release"
	payload, err := service.NewExceptionService().ResolutionPayload(evidence)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := repo.ResolveException(ctx, domain.ResolveCommand{ExceptionID: out.ExceptionID, Disposition: "release", Signature: ed25519.Sign(privateKey, payload)}, publicKey, now.Add(2*time.Minute))
	if err != nil || resolved.Status != domain.ExceptionResolved {
		t.Fatalf("resolved=%+v err=%v", resolved, err)
	}
	batch, err := repo.Batch(ctx, admitted.Batch.ID)
	if err != nil || batch.Status != domain.BatchStored {
		t.Fatalf("batch=%+v err=%v", batch, err)
	}
}

func TestExceptionDispositionSignature(t *testing.T) {
	privateKey := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{3}, ed25519.SeedSize))
	publicKey := privateKey.Public().(ed25519.PublicKey)
	exception := domain.ColdChainException{
		ID: "e", Disposition: "release",
		RetainedSamples: []domain.RetainedSample{{SampleCode: "s", Quantity: 1, StorageLocation: "lab", Custodian: "alice"}},
		Transfers:       []domain.CustodyTransfer{{From: "alice", To: "bob", TransferredAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}},
	}
	svc := service.NewExceptionService()
	payload, err := svc.ResolutionPayload(exception)
	if err != nil {
		t.Fatal(err)
	}
	exception.Signature = ed25519.Sign(privateKey, payload)
	if err := svc.VerifyResolution(publicKey, exception); err != nil {
		t.Fatal(err)
	}
	exception.Disposition = "destroy"
	if err := svc.VerifyResolution(publicKey, exception); err == nil {
		t.Fatal("expected changed disposition to fail")
	}
}
