package store

import (
	"context"
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// SQLite owns the database connection used by repositories and transactions.
type SQLite struct{ db *sql.DB }

// OpenSQLite opens a SQLite database and enables the integrity pragmas required by the service.
func OpenSQLite(ctx context.Context, dataSource string) (*SQLite, error) {
	if dataSource == "" {
		return nil, fmt.Errorf("SQLite data source is required")
	}
	db, err := sql.Open("sqlite", dataSource)
	if err != nil {
		return nil, fmt.Errorf("open SQLite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	for _, pragma := range []string{"PRAGMA foreign_keys = ON", "PRAGMA busy_timeout = 5000", "PRAGMA journal_mode = WAL"} {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("configure SQLite: %w", err)
		}
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping SQLite: %w", err)
	}
	return &SQLite{db: db}, nil
}

func (s *SQLite) Close() error { return s.db.Close() }

// DB exposes the standard transaction primitive to repository implementations.
func (s *SQLite) DB() *sql.DB { return s.db }
