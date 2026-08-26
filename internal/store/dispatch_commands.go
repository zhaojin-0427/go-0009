package store

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"time"

	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/service"
)

func (r *Repository) CreateDispatch(ctx context.Context, command domain.DispatchCreate, now time.Time) (domain.DispatchView, error) {
	_, normalized, err := service.NewDispatchService().RequestHash(command.Lines)
	if err != nil {
		return domain.DispatchView{}, err
	}
	command.Lines = normalized
	hash, _, err := requestDigest(command)
	if err != nil {
		return domain.DispatchView{}, err
	}
	if err = r.cleanupExpired(ctx, now); err != nil {
		return domain.DispatchView{}, publicStorageError(err)
	}
	var result domain.DispatchView
	err = (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 4, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		found, err := storedIdempotency(ctx, tx, command.IdempotencyKey, "dispatch.create", hash, &result)
		if err != nil || found {
			return err
		}
		if command.OwnerToken == "" || len(command.Lines) == 0 {
			return domain.NewError(domain.CodeInvalid, "owner token and dispatch lines are required")
		}
		id, err := newID("dispatch")
		if err != nil {
			return err
		}
		stamp := now.UTC()
		ttl := time.Duration(command.LockTTLSeconds) * time.Second
		if ttl <= 0 {
			ttl = 15 * time.Minute
		}
		if ttl > 24*time.Hour {
			return domain.NewError(domain.CodeInvalid, "lock TTL must not exceed 24 hours")
		}
		dispatch := domain.Dispatch{ID: id, IdempotencyKey: command.IdempotencyKey, RequestHash: hash, Status: domain.DispatchPreparing, Version: 1, Lines: command.Lines}
		if _, err = tx.ExecContext(ctx, `INSERT INTO dispatches(id,idempotency_key,request_hash,status,version) VALUES(?,?,?,?,1)`, id, command.IdempotencyKey, hash, domain.DispatchPreparing); err != nil {
			return err
		}
		for _, line := range command.Lines {
			batch, err := batchTx(ctx, tx, line.BatchID)
			if err != nil {
				return err
			}
			var lockCount int
			if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pick_locks WHERE batch_id=?`, line.BatchID).Scan(&lockCount); err != nil {
				return err
			}
			if lockCount > 0 {
				return domain.NewError(domain.CodeLockConflict, "batch pick lock is held by another dispatch")
			}
			if batch.Version != line.BatchVersion {
				failure := domain.NewError(domain.CodeStaleBatchVersion, "batch version is stale")
				failure.CurrentVersion = batch.Version
				return failure
			}
			if batch.Status != domain.BatchStored {
				return domain.NewError(domain.CodeInvalidTransition, "only stored batches can enter picking")
			}
			if utcDateStore(batch.ExpiryDate).Sub(utcDateStore(now)) <= 0 {
				return domain.NewError(domain.CodeQualityEvidenceNeeded, "expired batch cannot be picked")
			}
			if line.Quantity > batch.Quantity-batch.ReservedQuantity {
				return domain.NewError(domain.CodeInvalid, "dispatch quantity exceeds available quantity")
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO pick_locks(batch_id,dispatch_id,owner_token,acquired_at,expires_at) VALUES(?,?,?,?,?)`, line.BatchID, id, command.OwnerToken, stamp.Format(time.RFC3339Nano), stamp.Add(ttl).Format(time.RFC3339Nano)); err != nil {
				return domain.NewError(domain.CodeLockConflict, "batch pick lock is held by another dispatch")
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO dispatch_lines(dispatch_id,batch_id,batch_version,quantity,evidence_cutoff_seq) VALUES(?,?,?,?,?)`, id, line.BatchID, line.BatchVersion, line.Quantity, line.EvidenceCutoffSeq); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `UPDATE batches SET reserved_quantity=reserved_quantity+?,status=?,version=version+1,updated_at=? WHERE id=? AND version=?`, line.Quantity, domain.BatchPicking, stamp.Format(time.RFC3339Nano), line.BatchID, line.BatchVersion); err != nil {
				return err
			}
		}
		result = domain.DispatchView{Dispatch: dispatch}
		for _, line := range command.Lines {
			result.Locks = append(result.Locks, domain.PickLock{BatchID: line.BatchID, DispatchID: id, OwnerToken: command.OwnerToken, AcquiredAt: stamp, ExpiresAt: stamp.Add(ttl)})
		}
		if _, err = appendEvent(ctx, tx, "dispatch.created", "dispatch", id, command.Actor, result, stamp); err != nil {
			return err
		}
		return saveIdempotency(ctx, tx, command.IdempotencyKey, "dispatch.create", hash, 201, result, stamp)
	})
	return result, publicStorageError(err)
}

func (r *Repository) UpdateDispatch(ctx context.Context, command domain.DispatchMutation, now time.Time) (domain.DispatchView, error) {
	_, normalized, err := service.NewDispatchService().RequestHash(command.Lines)
	if err != nil {
		return domain.DispatchView{}, err
	}
	command.Lines = normalized
	if err := r.cleanupExpired(ctx, now); err != nil {
		return domain.DispatchView{}, publicStorageError(err)
	}
	var result domain.DispatchView
	err = (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 4, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		current, err := dispatchViewTx(ctx, tx, command.DispatchID)
		if err != nil {
			return err
		}
		if current.Dispatch.Version != command.ExpectedVersion {
			failure := domain.NewError(domain.CodeStaleBatchVersion, "dispatch version is stale")
			failure.CurrentVersion = current.Dispatch.Version
			return failure
		}
		if current.Dispatch.Status != domain.DispatchPreparing {
			return domain.NewError(domain.CodeImmutableAfterReview, "reviewed dispatch lines are immutable")
		}
		if !ownsAll(current.Locks, command.OwnerToken) {
			return domain.NewError(domain.CodeLockConflict, "only the pick-lock owner can change lines")
		}
		oldQuantities := make(map[string]int64, len(current.Dispatch.Lines))
		for _, line := range current.Dispatch.Lines {
			oldQuantities[line.BatchID] = line.Quantity
		}
		for _, line := range command.Lines {
			batch, readErr := batchTx(ctx, tx, line.BatchID)
			if readErr != nil {
				return readErr
			}
			if batch.Version != line.BatchVersion {
				failure := domain.NewError(domain.CodeStaleBatchVersion, "batch version is stale")
				failure.CurrentVersion = batch.Version
				return failure
			}
			oldQuantity, alreadyOwned := oldQuantities[line.BatchID]
			if (!alreadyOwned && batch.Status != domain.BatchStored) || (alreadyOwned && batch.Status != domain.BatchPicking) || line.Quantity > batch.Quantity-batch.ReservedQuantity+oldQuantity {
				return domain.NewError(domain.CodeLockConflict, "batch is not available for replacement line")
			}
		}
		if err = releaseLinesTx(ctx, tx, current.Dispatch.Lines, command.DispatchID, now); err != nil {
			return err
		}
		for _, line := range command.Lines {
			if _, err = tx.ExecContext(ctx, `INSERT INTO pick_locks(batch_id,dispatch_id,owner_token,acquired_at,expires_at) VALUES(?,?,?,?,?)`, line.BatchID, command.DispatchID, command.OwnerToken, now.UTC().Format(time.RFC3339Nano), now.UTC().Add(15*time.Minute).Format(time.RFC3339Nano)); err != nil {
				return domain.NewError(domain.CodeLockConflict, "batch pick lock is held")
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO dispatch_lines(dispatch_id,batch_id,batch_version,quantity,evidence_cutoff_seq) VALUES(?,?,?,?,?)`, command.DispatchID, line.BatchID, line.BatchVersion, line.Quantity, line.EvidenceCutoffSeq); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `UPDATE batches SET reserved_quantity=reserved_quantity+?,status=?,version=version+1,updated_at=? WHERE id=?`, line.Quantity, domain.BatchPicking, now.UTC().Format(time.RFC3339Nano), line.BatchID); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE dispatches SET version=version+1 WHERE id=?`, command.DispatchID); err != nil {
			return err
		}
		if _, err = appendEvent(ctx, tx, "dispatch.lines_updated", "dispatch", command.DispatchID, command.Actor, command.Lines, now); err != nil {
			return err
		}
		result, err = dispatchViewTx(ctx, tx, command.DispatchID)
		return err
	})
	return result, publicStorageError(err)
}

func (r *Repository) CancelDispatch(ctx context.Context, command domain.DispatchMutation, now time.Time) (domain.DispatchView, error) {
	if err := r.cleanupExpired(ctx, now); err != nil {
		return domain.DispatchView{}, publicStorageError(err)
	}
	var result domain.DispatchView
	err := (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 4, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		current, err := dispatchViewTx(ctx, tx, command.DispatchID)
		if err != nil {
			return err
		}
		if current.Dispatch.Version != command.ExpectedVersion {
			failure := domain.NewError(domain.CodeStaleBatchVersion, "dispatch version is stale")
			failure.CurrentVersion = current.Dispatch.Version
			return failure
		}
		if current.Dispatch.Status != domain.DispatchPreparing {
			return domain.NewError(domain.CodeImmutableAfterReview, "reviewed dispatch cannot be cancelled")
		}
		if !ownsAll(current.Locks, command.OwnerToken) {
			return domain.NewError(domain.CodeLockConflict, "only the pick-lock owner can cancel")
		}
		if err = cancelDispatchTx(ctx, tx, command.DispatchID, now, "client cancelled"); err != nil {
			return err
		}
		if _, err = appendEvent(ctx, tx, "dispatch.cancelled", "dispatch", command.DispatchID, command.Actor, map[string]string{"reason": "client cancelled"}, now); err != nil {
			return err
		}
		result, err = dispatchViewTx(ctx, tx, command.DispatchID)
		return err
	})
	return result, publicStorageError(err)
}

func (r *Repository) ReviewDispatch(ctx context.Context, command domain.ReviewCommand, key ed25519.PublicKey, now time.Time) (domain.DispatchView, error) {
	if err := r.cleanupExpired(ctx, now); err != nil {
		return domain.DispatchView{}, publicStorageError(err)
	}
	var result domain.DispatchView
	err := (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 3, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		current, err := dispatchViewTx(ctx, tx, command.DispatchID)
		if err != nil {
			return err
		}
		if current.Dispatch.Version != command.ExpectedVersion {
			failure := domain.NewError(domain.CodeStaleBatchVersion, "dispatch version is stale")
			failure.CurrentVersion = current.Dispatch.Version
			return failure
		}
		if current.Dispatch.Status != domain.DispatchPreparing {
			return domain.NewError(domain.CodeImmutableAfterReview, "dispatch is no longer reviewable")
		}
		if !ownsAll(current.Locks, command.OwnerToken) {
			return domain.NewError(domain.CodeLockConflict, "review requires every active pick lock")
		}
		if command.ReviewerID == "" || command.ReviewedAt.IsZero() {
			return domain.NewError(domain.CodeInvalid, "reviewer and signed timestamp are required")
		}
		payload, digest, err := service.NewReviewService(service.NewDispatchService()).Payload(command.DispatchID, current.Dispatch.Version, current.Dispatch.Lines, command.ReviewerID, command.ReviewedAt)
		if err != nil {
			return err
		}
		if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, payload, command.Signature) {
			return domain.NewError(domain.CodeSignatureInvalid, "review signature is invalid")
		}
		if _, err = tx.ExecContext(ctx, `UPDATE dispatches SET status=?,version=version+1,reviewer_id=?,reviewed_at=?,review_payload_hash=?,signature=? WHERE id=?`, domain.DispatchReviewed, command.ReviewerID, command.ReviewedAt.UTC().Format(time.RFC3339Nano), digest, command.Signature, command.DispatchID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM pick_locks WHERE dispatch_id=?`, command.DispatchID); err != nil {
			return err
		}
		for _, line := range current.Dispatch.Lines {
			if _, err = tx.ExecContext(ctx, `UPDATE batches SET status=?,version=version+1,updated_at=? WHERE id=? AND status=?`, domain.BatchReviewed, now.UTC().Format(time.RFC3339Nano), line.BatchID, domain.BatchPicking); err != nil {
				return err
			}
		}
		if _, err = appendEvent(ctx, tx, "dispatch.reviewed", "dispatch", command.DispatchID, command.Actor, map[string]any{"review_hash": digest, "reviewer": command.ReviewerID}, now); err != nil {
			return err
		}
		result, err = dispatchViewTx(ctx, tx, command.DispatchID)
		return err
	})
	return result, publicStorageError(err)
}

func (r *Repository) SealDispatch(ctx context.Context, command domain.SealCommand, now time.Time) (domain.DispatchView, error) {
	var result domain.DispatchView
	err := (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 3, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		current, err := dispatchViewTx(ctx, tx, command.DispatchID)
		if err != nil {
			return err
		}
		if current.Dispatch.Version != command.ExpectedVersion {
			failure := domain.NewError(domain.CodeStaleBatchVersion, "dispatch version is stale")
			failure.CurrentVersion = current.Dispatch.Version
			return failure
		}
		if current.Dispatch.Status != domain.DispatchReviewed {
			return domain.NewError(domain.CodeInvalidTransition, "only reviewed dispatches can be sealed")
		}
		contents, err := service.NewSealService().ContentsHash(current.Dispatch.Lines)
		if err != nil {
			return err
		}
		if command.ContentsHash != "" && command.ContentsHash != contents {
			return domain.NewError(domain.CodeContentsMismatch, "provided contents digest does not match dispatch")
		}
		if command.SealNumber == "" {
			return domain.NewError(domain.CodeInvalid, "seal number is required")
		}
		boxID, err := newID("box")
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO transport_boxes(id,dispatch_id,seal_number,contents_hash,review_hash,sealed_at) VALUES(?,?,?,?,?,?)`, boxID, command.DispatchID, command.SealNumber, contents, current.Dispatch.ReviewPayloadHash, now.UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE dispatches SET status=?,version=version+1,sealed_at=? WHERE id=?`, domain.DispatchSealed, now.UTC().Format(time.RFC3339Nano), command.DispatchID); err != nil {
			return err
		}
		for _, line := range current.Dispatch.Lines {
			if _, err = tx.ExecContext(ctx, `UPDATE batches SET status=?,version=version+1,updated_at=? WHERE id=?`, domain.BatchSealed, now.UTC().Format(time.RFC3339Nano), line.BatchID); err != nil {
				return err
			}
		}
		if _, err = appendEvent(ctx, tx, "dispatch.sealed", "dispatch", command.DispatchID, command.Actor, map[string]string{"seal_number": command.SealNumber, "contents_hash": contents}, now); err != nil {
			return err
		}
		result, err = dispatchViewTx(ctx, tx, command.DispatchID)
		return err
	})
	return result, publicStorageError(err)
}

func (r *Repository) ReleaseDispatch(ctx context.Context, command domain.ReleaseCommand, now time.Time) (domain.DispatchView, error) {
	var result domain.DispatchView
	err := (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 3, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		current, err := dispatchViewTx(ctx, tx, command.DispatchID)
		if err != nil {
			return err
		}
		if current.Dispatch.Version != command.ExpectedVersion {
			failure := domain.NewError(domain.CodeStaleBatchVersion, "dispatch version is stale")
			failure.CurrentVersion = current.Dispatch.Version
			return failure
		}
		if current.Dispatch.Status != domain.DispatchSealed || current.Box == nil {
			return domain.NewError(domain.CodeQualityEvidenceNeeded, "reviewed seal evidence is required")
		}
		contents, err := service.NewSealService().ContentsHash(current.Dispatch.Lines)
		if err != nil {
			return err
		}
		if current.Box.ContentsHash != contents || current.Box.ReviewHash != current.Dispatch.ReviewPayloadHash {
			return domain.NewError(domain.CodeContentsMismatch, "sealed contents or review digest changed")
		}
		for _, line := range current.Dispatch.Lines {
			batch, err := batchTx(ctx, tx, line.BatchID)
			if err != nil {
				return err
			}
			if batch.Status == domain.BatchFrozen {
				return domain.NewError(domain.CodeQualityEvidenceNeeded, "frozen batch cannot be released")
			}
			remaining := batch.Quantity - line.Quantity
			if remaining < 0 {
				return domain.NewError(domain.CodeInvalid, "release exceeds batch quantity")
			}
			status := domain.BatchStored
			if remaining == 0 {
				status = domain.BatchReleased
			}
			if _, err = tx.ExecContext(ctx, `UPDATE batches SET quantity=?,reserved_quantity=MAX(0,reserved_quantity-?),status=?,version=version+1,updated_at=? WHERE id=?`, remaining, line.Quantity, status, now.UTC().Format(time.RFC3339Nano), line.BatchID); err != nil {
				return err
			}
			units := line.Quantity * batch.UnitCapacity
			if _, err = tx.ExecContext(ctx, `UPDATE storage_locations SET occupied_units=occupied_units-?,version=version+1 WHERE id=?`, units, batch.LocationID); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM pick_locks WHERE dispatch_id=?`, command.DispatchID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE dispatches SET status=?,version=version+1 WHERE id=?`, domain.DispatchReleased, command.DispatchID); err != nil {
			return err
		}
		if _, err = appendEvent(ctx, tx, "dispatch.released", "dispatch", command.DispatchID, command.Actor, map[string]string{"seal_number": current.Box.SealNumber}, now); err != nil {
			return err
		}
		result, err = dispatchViewTx(ctx, tx, command.DispatchID)
		return err
	})
	return result, publicStorageError(err)
}

func ownsAll(locks []domain.PickLock, owner string) bool {
	if owner == "" || len(locks) == 0 {
		return false
	}
	for _, lock := range locks {
		if lock.OwnerToken != owner {
			return false
		}
	}
	return true
}

func releaseLinesTx(ctx context.Context, tx *sql.Tx, lines []domain.DispatchLine, dispatchID string, now time.Time) error {
	for _, line := range lines {
		if _, err := tx.ExecContext(ctx, `UPDATE batches SET reserved_quantity=MAX(0,reserved_quantity-?),status=CASE WHEN status=? THEN ? ELSE status END,version=version+1,updated_at=? WHERE id=?`, line.Quantity, domain.BatchPicking, domain.BatchStored, now.UTC().Format(time.RFC3339Nano), line.BatchID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pick_locks WHERE dispatch_id=?`, dispatchID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM dispatch_lines WHERE dispatch_id=?`, dispatchID)
	return err
}

func cleanupExpiredTx(ctx context.Context, tx *sql.Tx, now time.Time) error {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT dispatch_id FROM pick_locks WHERE expires_at<=?`, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err = cancelDispatchTx(ctx, tx, id, now, "lock expired"); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) cleanupExpired(ctx context.Context, now time.Time) error {
	return (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 3, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error { return cleanupExpiredTx(ctx, tx, now) })
}
