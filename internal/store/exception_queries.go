package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"pharma-cold-chain-custody/internal/domain"
)

func (r *Repository) Exception(ctx context.Context, id string) (domain.ColdChainException, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return domain.ColdChainException{}, err
	}
	defer tx.Rollback()
	value, err := exceptionTx(ctx, tx, id)
	if err != nil {
		return value, err
	}
	return value, tx.Commit()
}

func exceptionTx(ctx context.Context, tx *sql.Tx, id string) (domain.ColdChainException, error) {
	var value domain.ColdChainException
	var opened string
	var resolved sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT id,zone_id,COALESCE(sample_id,''),status,reason,opened_at,resolved_at,COALESCE(disposition,''),COALESCE(signature,X'') FROM cold_chain_exceptions WHERE id=?`, id).Scan(&value.ID, &value.ZoneID, &value.SampleID, &value.Status, &value.Reason, &opened, &resolved, &value.Disposition, &value.Signature)
	if errors.Is(err, sql.ErrNoRows) {
		return value, domain.NewError(domain.CodeNotFound, "exception not found")
	}
	if err != nil {
		return value, err
	}
	value.OpenedAt, _ = time.Parse(time.RFC3339Nano, opened)
	if resolved.Valid {
		value.ResolvedAt, _ = time.Parse(time.RFC3339Nano, resolved.String)
	}
	rows, err := tx.QueryContext(ctx, `SELECT batch_id FROM exception_batches WHERE exception_id=? ORDER BY batch_id`, id)
	if err != nil {
		return value, err
	}
	for rows.Next() {
		var batch string
		if err = rows.Scan(&batch); err != nil {
			rows.Close()
			return value, err
		}
		value.BatchIDs = append(value.BatchIDs, batch)
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT id,exception_id,batch_id,sample_code,quantity,storage_location,custodian,collected_at FROM retained_samples WHERE exception_id=? ORDER BY collected_at,id`, id)
	if err != nil {
		return value, err
	}
	for rows.Next() {
		var sample domain.RetainedSample
		var at string
		if err = rows.Scan(&sample.ID, &sample.ExceptionID, &sample.BatchID, &sample.SampleCode, &sample.Quantity, &sample.StorageLocation, &sample.Custodian, &at); err != nil {
			rows.Close()
			return value, err
		}
		sample.CollectedAt, _ = time.Parse(time.RFC3339Nano, at)
		value.RetainedSamples = append(value.RetainedSamples, sample)
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT id,exception_id,sender,receiver,transferred_at FROM custody_transfers WHERE exception_id=? ORDER BY transferred_at,id`, id)
	if err != nil {
		return value, err
	}
	for rows.Next() {
		var transfer domain.CustodyTransfer
		var at string
		if err = rows.Scan(&transfer.ID, &transfer.ExceptionID, &transfer.From, &transfer.To, &at); err != nil {
			rows.Close()
			return value, err
		}
		transfer.TransferredAt, _ = time.Parse(time.RFC3339Nano, at)
		value.Transfers = append(value.Transfers, transfer)
	}
	rows.Close()
	return value, nil
}
