package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// TxOptions controls deterministic bounded retries for temporary SQLite contention.
type TxOptions struct {
	Attempts int
	Backoff  time.Duration
}

// WriteTx executes one atomic write unit and retries only SQLite busy/locked failures.
func (s *SQLite) WriteTx(ctx context.Context, options TxOptions, fn func(*sql.Tx) error) error {
	if options.Attempts < 1 {
		options.Attempts = 1
	}
	for attempt := 0; attempt < options.Attempts; attempt++ {
		tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
		if err == nil {
			err = fn(tx)
			if err == nil {
				err = tx.Commit()
			} else {
				tx.Rollback()
			}
		}
		if err == nil {
			return nil
		}
		if !isBusy(err) || attempt+1 == options.Attempts {
			return fmt.Errorf("SQLite write transaction: %w", err)
		}
		timer := time.NewTimer(time.Duration(attempt+1) * options.Backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}

func isBusy(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "database is locked") || strings.Contains(message, "database is busy")
}
