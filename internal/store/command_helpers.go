package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"pharma-cold-chain-custody/internal/audit"
	"pharma-cold-chain-custody/internal/domain"
)

func newID(prefix string) (string, error) {
	var value [12]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate identifier: %w", err)
	}
	return prefix + "-" + hex.EncodeToString(value[:]), nil
}

func requestDigest(value any) (string, []byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", nil, err
	}
	canonical, err := audit.CanonicalJSON(raw)
	if err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), canonical, nil
}

func appendEvent(ctx context.Context, tx *sql.Tx, eventType, entityType, entityID, actor string, payload any, at time.Time) (int64, error) {
	if actor == "" {
		actor = "system"
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	var previous audit.Event
	var created string
	err = tx.QueryRowContext(ctx, `SELECT seq,event_hash,created_at FROM audit_events ORDER BY seq DESC LIMIT 1`).Scan(&previous.Seq, &previous.EventHash, &created)
	var prior *audit.Event
	if err == nil {
		prior = &previous
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	event, err := audit.Link(prior, audit.Event{EventType: eventType, EntityType: entityType, EntityID: entityID, Actor: actor, PayloadJSON: raw, CreatedAt: at.UTC()})
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_events(seq,event_type,entity_type,entity_id,actor,payload_json,previous_hash,event_hash,created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		event.Seq, event.EventType, event.EntityType, event.EntityID, event.Actor, []byte(event.PayloadJSON), event.PreviousHash, event.EventHash, event.CreatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE recovery_checkpoint SET last_applied_seq=? WHERE singleton=1`, event.Seq)
	return event.Seq, err
}

func storedIdempotency(ctx context.Context, tx *sql.Tx, key, operation, hash string, target any) (bool, error) {
	if key == "" {
		return false, domain.NewError(domain.CodeInvalid, "idempotency key is required")
	}
	var existingOperation, existingHash string
	var body []byte
	err := tx.QueryRowContext(ctx, `SELECT operation,request_hash,response_json FROM idempotency_records WHERE key=?`, key).Scan(&existingOperation, &existingHash, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if existingOperation != operation || existingHash != hash {
		return false, domain.NewError(domain.CodeIdempotencyMismatch, "idempotency key is bound to a different request")
	}
	if err := json.Unmarshal(body, target); err != nil {
		return false, fmt.Errorf("decode idempotent response: %w", err)
	}
	return true, nil
}

func saveIdempotency(ctx context.Context, tx *sql.Tx, key, operation, hash string, status int, value any, at time.Time) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO idempotency_records(key,operation,request_hash,http_status,response_json,created_at) VALUES(?,?,?,?,?,?)`, key, operation, hash, status, body, at.UTC().Format(time.RFC3339Nano))
	return err
}

func publicStorageError(err error) error {
	if err == nil {
		return nil
	}
	var failure *domain.Error
	if errors.As(err, &failure) {
		return err
	}
	message := err.Error()
	switch {
	case containsAny(message, "UNIQUE constraint failed: batches.drug_code", "batches.drug_code, batches.lot_number"):
		return domain.NewError(domain.CodeInvalid, "drug code and lot number already exist")
	case containsAny(message, "UNIQUE constraint failed: transport_boxes.seal_number"):
		return domain.NewError(domain.CodeSealConflict, "seal number is already in use")
	case isBusy(err):
		return domain.NewError(domain.CodeDBUnavailable, "database is temporarily unavailable")
	default:
		return fmt.Errorf("persistence operation failed: %w", err)
	}
}

func containsAny(value string, candidates ...string) bool {
	for _, candidate := range candidates {
		if len(candidate) > 0 && len(value) >= len(candidate) && strings.Contains(value, candidate) {
			return true
		}
	}
	return false
}
