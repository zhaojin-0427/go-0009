package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"pharma-cold-chain-custody/internal/domain"
)

// AdmitBatch atomically allocates capacity, persists the aggregate, audit link,
// checkpoint, and durable idempotent response.
func (r *Repository) AdmitBatch(ctx context.Context, command domain.BatchAdmission, now time.Time) (domain.AdmissionResult, error) {
	hash, _, err := requestDigest(command)
	if err != nil {
		return domain.AdmissionResult{}, err
	}
	var result domain.AdmissionResult
	err = (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 4, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		found, err := storedIdempotency(ctx, tx, command.IdempotencyKey, "batch.admit", hash, &result)
		if err != nil || found {
			return err
		}
		if command.DrugCode == "" || command.LotNumber == "" || command.LocationID == "" || command.ZoneID == "" || command.Quantity <= 0 || command.UnitCapacity <= 0 || command.ExpiryDate.IsZero() {
			return domain.NewError(domain.CodeInvalid, "drug, lot, expiry, quantity, unit capacity, zone and location are required")
		}
		var location domain.StorageLocation
		err = tx.QueryRowContext(ctx, `SELECT id,zone_id,capacity_units,occupied_units,version FROM storage_locations WHERE id=?`, command.LocationID).Scan(&location.ID, &location.ZoneID, &location.CapacityUnits, &location.OccupiedUnits, &location.Version)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NewError(domain.CodeNotFound, "storage location not found")
		}
		if err != nil {
			return err
		}
		if location.ZoneID != command.ZoneID {
			return domain.NewError(domain.CodeZoneMismatch, "batch temperature zone does not match location")
		}
		units := command.Quantity * command.UnitCapacity
		if units/command.UnitCapacity != command.Quantity || units > location.CapacityUnits-location.OccupiedUnits {
			return domain.NewError(domain.CodeCapacityExceeded, "storage location has insufficient capacity")
		}
		id, err := newID("batch")
		if err != nil {
			return err
		}
		stamp := now.UTC()
		expiry := utcDateStore(command.ExpiryDate)
		result.Batch = domain.Batch{ID: id, DrugCode: command.DrugCode, LotNumber: command.LotNumber, ExpiryDate: expiry, Quantity: command.Quantity, UnitCapacity: command.UnitCapacity, LocationID: command.LocationID, Status: domain.BatchStored, Version: 1, CreatedAt: stamp, UpdatedAt: stamp}
		if _, err = tx.ExecContext(ctx, `INSERT INTO batches(id,drug_code,lot_number,expiry_date,quantity,reserved_quantity,unit_capacity,location_id,status,version,created_at,updated_at) VALUES(?,?,?,?,?,0,?,?,?,?,?,?)`, id, command.DrugCode, command.LotNumber, expiry.Format(time.RFC3339), command.Quantity, command.UnitCapacity, command.LocationID, domain.BatchStored, 1, stamp.Format(time.RFC3339Nano), stamp.Format(time.RFC3339Nano)); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE storage_locations SET occupied_units=occupied_units+?,version=version+1 WHERE id=? AND occupied_units+?<=capacity_units`, units, command.LocationID, units)
		if err != nil {
			return err
		}
		changed, _ := res.RowsAffected()
		if changed != 1 {
			return domain.NewError(domain.CodeCapacityExceeded, "storage location has insufficient capacity")
		}
		location.OccupiedUnits += units
		location.Version++
		result.Location = location
		if _, err = appendEvent(ctx, tx, "batch.admitted", "batch", id, command.Actor, result, stamp); err != nil {
			return err
		}
		return saveIdempotency(ctx, tx, command.IdempotencyKey, "batch.admit", hash, 201, result, stamp)
	})
	return result, publicStorageError(err)
}

// MoveBatch transfers occupancy using optimistic batch and location updates.
func (r *Repository) MoveBatch(ctx context.Context, command domain.BatchMove, now time.Time) (domain.Batch, error) {
	var result domain.Batch
	err := (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 4, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		batch, err := batchTx(ctx, tx, command.BatchID)
		if err != nil {
			return err
		}
		if batch.Version != command.ExpectedVersion {
			failure := domain.NewError(domain.CodeStaleBatchVersion, "batch version is stale")
			failure.CurrentVersion = batch.Version
			return failure
		}
		if batch.Status == domain.BatchReviewed || batch.Status == domain.BatchSealed || batch.Status == domain.BatchReleased {
			return domain.NewError(domain.CodeImmutableAfterReview, "reviewed batch location is immutable")
		}
		if batch.ReservedQuantity > 0 {
			return domain.NewError(domain.CodeLockConflict, "a reserved batch cannot move")
		}
		var oldZone, newZone string
		var newCapacity, newOccupied int64
		if err = tx.QueryRowContext(ctx, `SELECT zone_id FROM storage_locations WHERE id=?`, batch.LocationID).Scan(&oldZone); err != nil {
			return err
		}
		if err = tx.QueryRowContext(ctx, `SELECT zone_id,capacity_units,occupied_units FROM storage_locations WHERE id=?`, command.TargetLocationID).Scan(&newZone, &newCapacity, &newOccupied); errors.Is(err, sql.ErrNoRows) {
			return domain.NewError(domain.CodeNotFound, "target location not found")
		}
		if err != nil {
			return err
		}
		if oldZone != newZone || newZone != command.ZoneID {
			return domain.NewError(domain.CodeZoneMismatch, "target location has a different temperature zone")
		}
		units := batch.OccupiedUnits()
		if newOccupied+units > newCapacity {
			return domain.NewError(domain.CodeCapacityExceeded, "target location has insufficient capacity")
		}
		if _, err = tx.ExecContext(ctx, `UPDATE storage_locations SET occupied_units=occupied_units-?,version=version+1 WHERE id=?`, units, batch.LocationID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE storage_locations SET occupied_units=occupied_units+?,version=version+1 WHERE id=?`, units, command.TargetLocationID); err != nil {
			return err
		}
		result = batch
		result.LocationID = command.TargetLocationID
		result.Version++
		result.UpdatedAt = now.UTC()
		res, err := tx.ExecContext(ctx, `UPDATE batches SET location_id=?,version=?,updated_at=? WHERE id=? AND version=?`, result.LocationID, result.Version, result.UpdatedAt.Format(time.RFC3339Nano), result.ID, batch.Version)
		if err != nil {
			return err
		}
		changed, _ := res.RowsAffected()
		if changed != 1 {
			return domain.NewError(domain.CodeStaleBatchVersion, "batch version changed")
		}
		_, err = appendEvent(ctx, tx, "batch.moved", "batch", result.ID, command.Actor, map[string]any{"from": batch.LocationID, "to": result.LocationID, "version": result.Version}, now)
		return err
	})
	return result, publicStorageError(err)
}

func batchTx(ctx context.Context, tx *sql.Tx, id string) (domain.Batch, error) {
	var b domain.Batch
	var expiry, created, updated string
	err := tx.QueryRowContext(ctx, `SELECT id,drug_code,lot_number,expiry_date,quantity,reserved_quantity,unit_capacity,location_id,status,COALESCE(status_before_freeze,''),version,created_at,updated_at FROM batches WHERE id=?`, id).Scan(&b.ID, &b.DrugCode, &b.LotNumber, &expiry, &b.Quantity, &b.ReservedQuantity, &b.UnitCapacity, &b.LocationID, &b.Status, &b.StatusBeforeFreeze, &b.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return b, domain.NewError(domain.CodeNotFound, "batch not found")
	}
	if err != nil {
		return b, err
	}
	b.ExpiryDate, err = time.Parse(time.RFC3339, expiry)
	if err != nil {
		return b, err
	}
	b.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return b, err
	}
	b.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	return b, err
}

func utcDateStore(value time.Time) time.Time {
	value = value.UTC()
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}
