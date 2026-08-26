package store

import (
	"context"
	"fmt"
)

const schema = `
CREATE TABLE IF NOT EXISTS temperature_zones (
  id TEXT PRIMARY KEY, name TEXT NOT NULL,
  min_milli_celsius INTEGER NOT NULL, max_milli_celsius INTEGER NOT NULL,
  CHECK (min_milli_celsius <= max_milli_celsius)
);
CREATE TABLE IF NOT EXISTS storage_locations (
  id TEXT PRIMARY KEY, zone_id TEXT NOT NULL REFERENCES temperature_zones(id),
  capacity_units INTEGER NOT NULL CHECK (capacity_units >= 0),
  occupied_units INTEGER NOT NULL DEFAULT 0,
  version INTEGER NOT NULL DEFAULT 1,
  CHECK (occupied_units >= 0 AND occupied_units <= capacity_units)
);
CREATE TABLE IF NOT EXISTS batches (
  id TEXT PRIMARY KEY, drug_code TEXT NOT NULL, lot_number TEXT NOT NULL,
  expiry_date TEXT NOT NULL, quantity INTEGER NOT NULL CHECK (quantity >= 0),
  reserved_quantity INTEGER NOT NULL DEFAULT 0,
  unit_capacity INTEGER NOT NULL CHECK (unit_capacity > 0),
  location_id TEXT NOT NULL REFERENCES storage_locations(id), status TEXT NOT NULL,
  status_before_freeze TEXT, version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (drug_code, lot_number),
  CHECK (reserved_quantity >= 0 AND reserved_quantity <= quantity)
);
CREATE TABLE IF NOT EXISTS probes (
  id TEXT PRIMARY KEY, zone_id TEXT NOT NULL REFERENCES temperature_zones(id),
  calibrated_from TEXT NOT NULL, calibrated_until TEXT NOT NULL,
  last_valid_sample_at TEXT, version INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS temperature_samples (
  id TEXT PRIMARY KEY, probe_id TEXT NOT NULL REFERENCES probes(id), sample_key TEXT NOT NULL UNIQUE,
  sampled_at TEXT NOT NULL, value_milli_celsius INTEGER NOT NULL,
  decision TEXT NOT NULL, request_hash TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS expiry_alerts (
  id TEXT PRIMARY KEY, batch_id TEXT NOT NULL REFERENCES batches(id), threshold_days INTEGER NOT NULL,
  observed_date TEXT NOT NULL, event_seq INTEGER NOT NULL, UNIQUE (batch_id, threshold_days)
);
CREATE TABLE IF NOT EXISTS dispatches (
  id TEXT PRIMARY KEY, idempotency_key TEXT NOT NULL UNIQUE, request_hash TEXT NOT NULL,
  status TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1, reviewer_id TEXT,
  reviewed_at TEXT, review_payload_hash TEXT, signature BLOB, sealed_at TEXT, response_json BLOB
);
CREATE TABLE IF NOT EXISTS dispatch_lines (
  dispatch_id TEXT NOT NULL REFERENCES dispatches(id), batch_id TEXT NOT NULL REFERENCES batches(id),
  batch_version INTEGER NOT NULL, quantity INTEGER NOT NULL CHECK (quantity > 0),
  evidence_cutoff_seq INTEGER NOT NULL, PRIMARY KEY (dispatch_id, batch_id)
);
CREATE TABLE IF NOT EXISTS pick_locks (
  batch_id TEXT PRIMARY KEY REFERENCES batches(id), dispatch_id TEXT NOT NULL REFERENCES dispatches(id),
  owner_token TEXT NOT NULL, acquired_at TEXT NOT NULL, expires_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS transport_boxes (
  id TEXT PRIMARY KEY, dispatch_id TEXT NOT NULL UNIQUE REFERENCES dispatches(id),
  seal_number TEXT NOT NULL UNIQUE, contents_hash TEXT NOT NULL,
  review_hash TEXT NOT NULL, sealed_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS cold_chain_exceptions (
  id TEXT PRIMARY KEY, zone_id TEXT NOT NULL REFERENCES temperature_zones(id), sample_id TEXT REFERENCES temperature_samples(id),
  status TEXT NOT NULL, reason TEXT NOT NULL, opened_at TEXT NOT NULL, resolved_at TEXT,
  disposition TEXT, signature BLOB
);
CREATE TABLE IF NOT EXISTS exception_batches (
  exception_id TEXT NOT NULL REFERENCES cold_chain_exceptions(id), batch_id TEXT NOT NULL REFERENCES batches(id),
  PRIMARY KEY (exception_id, batch_id)
);
CREATE TABLE IF NOT EXISTS retained_samples (
  id TEXT PRIMARY KEY, exception_id TEXT NOT NULL REFERENCES cold_chain_exceptions(id),
  batch_id TEXT NOT NULL REFERENCES batches(id), sample_code TEXT NOT NULL UNIQUE,
  quantity INTEGER NOT NULL CHECK (quantity > 0), storage_location TEXT NOT NULL,
  custodian TEXT NOT NULL, collected_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS custody_transfers (
  id TEXT PRIMARY KEY, exception_id TEXT NOT NULL REFERENCES cold_chain_exceptions(id),
  sender TEXT NOT NULL, receiver TEXT NOT NULL, transferred_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS audit_events (
  seq INTEGER PRIMARY KEY, event_type TEXT NOT NULL, entity_type TEXT NOT NULL,
  entity_id TEXT NOT NULL, actor TEXT NOT NULL, payload_json BLOB NOT NULL,
  previous_hash TEXT NOT NULL, event_hash TEXT NOT NULL, created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS recovery_checkpoint (
  singleton INTEGER PRIMARY KEY CHECK (singleton = 1), last_applied_seq INTEGER NOT NULL
);
INSERT OR IGNORE INTO recovery_checkpoint(singleton, last_applied_seq) VALUES (1, 0);
CREATE TABLE IF NOT EXISTS idempotency_records (
  key TEXT PRIMARY KEY, operation TEXT NOT NULL, request_hash TEXT NOT NULL,
  http_status INTEGER NOT NULL, response_json BLOB NOT NULL, created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_batches_location ON batches(location_id);
CREATE INDEX IF NOT EXISTS idx_batches_status ON batches(status);
CREATE INDEX IF NOT EXISTS idx_exception_batches_batch ON exception_batches(batch_id);
INSERT OR IGNORE INTO temperature_zones(id,name,min_milli_celsius,max_milli_celsius)
VALUES('cold-2-8','Default 2-8C cold room',2000,8000);
INSERT OR IGNORE INTO storage_locations(id,zone_id,capacity_units,occupied_units,version)
VALUES('cold-A','cold-2-8',1000000,0,1);
INSERT OR IGNORE INTO probes(id,zone_id,calibrated_from,calibrated_until,last_valid_sample_at,version)
VALUES('probe-1','cold-2-8','2020-01-01T00:00:00Z','2100-01-01T00:00:00Z',NULL,1);`

// Migrate creates the stable persistence model in one transaction.
func (s *SQLite) Migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		tx.Rollback()
		return fmt.Errorf("apply migration: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration: %w", err)
	}
	return nil
}
