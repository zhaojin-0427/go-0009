package publictests

import (
	"context"
	"testing"
	"time"

	"pharma-cold-chain-custody/internal/audit"
	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/store"
)

func openTestStore(t *testing.T) *store.SQLite {
	t.Helper()
	database, err := store.OpenSQLite(context.Background(), t.TempDir()+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return database
}

func TestLaggingCheckpointReplaysKnownEventsOnce(t *testing.T) {
	database := openTestStore(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err := database.Repository().AdmitBatch(context.Background(), domain.BatchAdmission{IdempotencyKey: "recover-admit", DrugCode: "RX-R", LotNumber: "R", ExpiryDate: now.AddDate(1, 0, 0), Quantity: 1, UnitCapacity: 1, LocationID: "cold-A", ZoneID: "cold-2-8"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = database.DB().Exec(`UPDATE recovery_checkpoint SET last_applied_seq=0 WHERE singleton=1`); err != nil {
		t.Fatal(err)
	}
	replayer := store.NewReplayer(database, map[string]store.EventHandler{})
	if err = replayer.VerifyAndReplay(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err = replayer.VerifyAndReplay(context.Background()); err != nil {
		t.Fatal(err)
	}
	var checkpoint int64
	if err = database.DB().QueryRow(`SELECT last_applied_seq FROM recovery_checkpoint WHERE singleton=1`).Scan(&checkpoint); err != nil || checkpoint != 1 {
		t.Fatalf("checkpoint=%d err=%v", checkpoint, err)
	}
}

func TestMigrationAndEmptyRecoveryAreRepeatable(t *testing.T) {
	database := openTestStore(t)
	if err := database.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := store.NewReplayer(database, map[string]store.EventHandler{}).VerifyAndReplay(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestTamperedAuditPayloadBlocksRecovery(t *testing.T) {
	database := openTestStore(t)
	event, err := audit.Link(nil, audit.Event{
		EventType: "batch.created", EntityType: "batch", EntityID: "b", Actor: "test",
		PayloadJSON: []byte(`{"id":"b"}`), CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = database.DB().Exec(`INSERT INTO audit_events
(seq,event_type,entity_type,entity_id,actor,payload_json,previous_hash,event_hash,created_at)
VALUES(?,?,?,?,?,?,?,?,?)`, event.Seq, event.EventType, event.EntityType, event.EntityID, event.Actor,
		[]byte(`{"id":"tampered"}`), event.PreviousHash, event.EventHash, event.CreatedAt.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.NewReplayer(database, map[string]store.EventHandler{}).VerifyAndReplay(context.Background()); err == nil {
		t.Fatal("expected tampered chain to block recovery")
	}
}
