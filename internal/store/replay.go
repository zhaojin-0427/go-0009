package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"pharma-cold-chain-custody/internal/audit"
)

// EventHandler applies one event to a recoverable projection inside the checkpoint transaction.
type EventHandler func(context.Context, *sql.Tx, audit.Event) error

// Replayer verifies the complete chain before applying missing projections in sequence.
type Replayer struct {
	store    *SQLite
	handlers map[string]EventHandler
}

func NewReplayer(store *SQLite, handlers map[string]EventHandler) *Replayer {
	return &Replayer{store: store, handlers: handlers}
}

func (r *Replayer) VerifyAndReplay(ctx context.Context) error {
	events := make([]audit.Event, 0)
	after := int64(0)
	for {
		page, err := r.store.Repository().AuditAfter(ctx, after, 200)
		if err != nil {
			return err
		}
		events = append(events, page...)
		if len(page) < 200 {
			break
		}
		after = page[len(page)-1].Seq
	}
	if err := audit.Verify(events); err != nil {
		return fmt.Errorf("verify audit chain: %w", err)
	}
	known := map[string]bool{
		"batch.admitted": true, "batch.moved": true, "temperature.sampled": true, "expiry.scanned": true,
		"dispatch.created": true, "dispatch.lines_updated": true, "dispatch.cancelled": true,
		"dispatch.reviewed": true, "dispatch.sealed": true, "dispatch.released": true,
		"exception.sample_retained": true, "exception.transferred": true, "exception.resolved": true,
	}
	for _, event := range events {
		if _, custom := r.handlers[event.EventType]; !custom && !known[event.EventType] {
			return fmt.Errorf("unsupported recovery event type %q", event.EventType)
		}
	}
	var checkpoint int64
	if err := r.store.db.QueryRowContext(ctx, `SELECT last_applied_seq FROM recovery_checkpoint WHERE singleton = 1`).Scan(&checkpoint); err != nil {
		return fmt.Errorf("read recovery checkpoint: %w", err)
	}
	for _, event := range events {
		if event.Seq <= checkpoint {
			continue
		}
		handler, ok := r.handlers[event.EventType]
		if !ok {
			handler = func(context.Context, *sql.Tx, audit.Event) error { return nil }
		}
		err := r.store.WriteTx(ctx, TxOptions{Attempts: 3}, func(tx *sql.Tx) error {
			if err := handler(ctx, tx, event); err != nil {
				return err
			}
			result, err := tx.ExecContext(ctx, `UPDATE recovery_checkpoint SET last_applied_seq = ?
WHERE singleton = 1 AND last_applied_seq = ?`, event.Seq, event.Seq-1)
			if err != nil {
				return err
			}
			updated, err := result.RowsAffected()
			if err != nil || updated != 1 {
				return fmt.Errorf("recovery checkpoint is not contiguous")
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("replay audit event %d: %w", event.Seq, err)
		}
	}
	return r.store.WriteTx(ctx, TxOptions{Attempts: 3, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		return cleanupExpiredTx(ctx, tx, time.Now().UTC())
	})
}
