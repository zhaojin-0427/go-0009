package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"pharma-cold-chain-custody/internal/audit"
	"pharma-cold-chain-custody/internal/domain"
)

// Repository supplies stable read models and audit events to services and HTTP queries.
type Repository struct{ db *sql.DB }

func (s *SQLite) Repository() *Repository { return &Repository{db: s.db} }

func (r *Repository) Batch(ctx context.Context, id string) (domain.Batch, error) {
	const query = `SELECT id, drug_code, lot_number, expiry_date, quantity, reserved_quantity,
unit_capacity, location_id, status, COALESCE(status_before_freeze,''), version, created_at, updated_at
FROM batches WHERE id = ?`
	var batch domain.Batch
	var expiry, created, updated string
	err := r.db.QueryRowContext(ctx, query, id).Scan(
		&batch.ID, &batch.DrugCode, &batch.LotNumber, &expiry, &batch.Quantity,
		&batch.ReservedQuantity, &batch.UnitCapacity, &batch.LocationID, &batch.Status,
		&batch.StatusBeforeFreeze, &batch.Version, &created, &updated,
	)
	if err == sql.ErrNoRows {
		return domain.Batch{}, domain.NewError(domain.CodeNotFound, "batch not found")
	}
	if err != nil {
		return domain.Batch{}, fmt.Errorf("query batch: %w", err)
	}
	if batch.ExpiryDate, err = time.Parse(time.RFC3339, expiry); err != nil {
		return domain.Batch{}, fmt.Errorf("parse batch expiry: %w", err)
	}
	if batch.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return domain.Batch{}, fmt.Errorf("parse batch created time: %w", err)
	}
	if batch.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated); err != nil {
		return domain.Batch{}, fmt.Errorf("parse batch updated time: %w", err)
	}
	return batch, nil
}

func (r *Repository) Location(ctx context.Context, id string) (domain.StorageLocation, error) {
	var location domain.StorageLocation
	err := r.db.QueryRowContext(ctx, `SELECT id, zone_id, capacity_units, occupied_units, version
FROM storage_locations WHERE id = ?`, id).Scan(&location.ID, &location.ZoneID, &location.CapacityUnits, &location.OccupiedUnits, &location.Version)
	if err == sql.ErrNoRows {
		return domain.StorageLocation{}, domain.NewError(domain.CodeNotFound, "storage location not found")
	}
	if err != nil {
		return domain.StorageLocation{}, fmt.Errorf("query storage location: %w", err)
	}
	return location, nil
}

func (r *Repository) AuditAfter(ctx context.Context, after int64, limit int) ([]audit.Event, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := r.db.QueryContext(ctx, `SELECT seq, event_type, entity_type, entity_id, actor,
payload_json, previous_hash, event_hash, created_at FROM audit_events WHERE seq > ? ORDER BY seq LIMIT ?`, after, limit)
	if err != nil {
		return nil, fmt.Errorf("query audit events: %w", err)
	}
	defer rows.Close()
	events := make([]audit.Event, 0)
	for rows.Next() {
		var event audit.Event
		var payload []byte
		var created string
		if err := rows.Scan(&event.Seq, &event.EventType, &event.EntityType, &event.EntityID, &event.Actor,
			&payload, &event.PreviousHash, &event.EventHash, &created); err != nil {
			return nil, fmt.Errorf("scan audit event: %w", err)
		}
		if !json.Valid(payload) {
			return nil, fmt.Errorf("audit event %d contains invalid JSON", event.Seq)
		}
		event.PayloadJSON = payload
		event.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return nil, fmt.Errorf("parse audit event %d time: %w", event.Seq, err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate audit events: %w", err)
	}
	return events, nil
}
