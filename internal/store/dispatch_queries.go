package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"pharma-cold-chain-custody/internal/domain"
)

func (r *Repository) Dispatch(ctx context.Context, id string) (domain.DispatchView, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return domain.DispatchView{}, err
	}
	defer tx.Rollback()
	view, err := dispatchViewTx(ctx, tx, id)
	if err != nil {
		return domain.DispatchView{}, err
	}
	return view, tx.Commit()
}

func dispatchViewTx(ctx context.Context, tx *sql.Tx, id string) (domain.DispatchView, error) {
	var view domain.DispatchView
	var reviewed, sealed sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT id,idempotency_key,request_hash,status,version,COALESCE(reviewer_id,''),reviewed_at,COALESCE(review_payload_hash,''),COALESCE(signature,X''),sealed_at,COALESCE(response_json,X'') FROM dispatches WHERE id=?`, id).Scan(&view.Dispatch.ID, &view.Dispatch.IdempotencyKey, &view.Dispatch.RequestHash, &view.Dispatch.Status, &view.Dispatch.Version, &view.Dispatch.ReviewerID, &reviewed, &view.Dispatch.ReviewPayloadHash, &view.Dispatch.Signature, &sealed, &view.Dispatch.ResponseJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return view, domain.NewError(domain.CodeNotFound, "dispatch not found")
	}
	if err != nil {
		return view, err
	}
	if reviewed.Valid {
		view.Dispatch.ReviewedAt, _ = time.Parse(time.RFC3339Nano, reviewed.String)
	}
	if sealed.Valid {
		view.Dispatch.SealedAt, _ = time.Parse(time.RFC3339Nano, sealed.String)
	}
	rows, err := tx.QueryContext(ctx, `SELECT batch_id,batch_version,quantity,evidence_cutoff_seq FROM dispatch_lines WHERE dispatch_id=? ORDER BY batch_id`, id)
	if err != nil {
		return view, err
	}
	for rows.Next() {
		var line domain.DispatchLine
		if err = rows.Scan(&line.BatchID, &line.BatchVersion, &line.Quantity, &line.EvidenceCutoffSeq); err != nil {
			rows.Close()
			return view, err
		}
		view.Dispatch.Lines = append(view.Dispatch.Lines, line)
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT batch_id,dispatch_id,owner_token,acquired_at,expires_at FROM pick_locks WHERE dispatch_id=? ORDER BY batch_id`, id)
	if err != nil {
		return view, err
	}
	for rows.Next() {
		var lock domain.PickLock
		var acquired, expires string
		if err = rows.Scan(&lock.BatchID, &lock.DispatchID, &lock.OwnerToken, &acquired, &expires); err != nil {
			rows.Close()
			return view, err
		}
		lock.AcquiredAt, _ = time.Parse(time.RFC3339Nano, acquired)
		lock.ExpiresAt, _ = time.Parse(time.RFC3339Nano, expires)
		view.Locks = append(view.Locks, lock)
	}
	rows.Close()
	var box domain.TransportBox
	var boxTime string
	err = tx.QueryRowContext(ctx, `SELECT id,dispatch_id,seal_number,contents_hash,review_hash,sealed_at FROM transport_boxes WHERE dispatch_id=?`, id).Scan(&box.ID, &box.DispatchID, &box.SealNumber, &box.ContentsHash, &box.ReviewHash, &boxTime)
	if err == nil {
		box.SealedAt, _ = time.Parse(time.RFC3339Nano, boxTime)
		view.Box = &box
	} else if !errors.Is(err, sql.ErrNoRows) {
		return view, err
	}
	return view, nil
}
