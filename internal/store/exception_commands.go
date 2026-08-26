package store

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"time"

	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/service"
)

func (r *Repository) AddRetainedSample(ctx context.Context, command domain.RetainedSampleCommand, now time.Time) (domain.ColdChainException, error) {
	var result domain.ColdChainException
	err := (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 3, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		current, err := exceptionTx(ctx, tx, command.ExceptionID)
		if err != nil {
			return err
		}
		if current.Status != domain.ExceptionOpen {
			return domain.NewError(domain.CodeInvalidTransition, "resolved exception cannot accept evidence")
		}
		if command.BatchID == "" || command.SampleCode == "" || command.Quantity <= 0 || command.StorageLocation == "" || command.Custodian == "" {
			return domain.NewError(domain.CodeInvalid, "complete positive retained-sample evidence is required")
		}
		var linked int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM exception_batches WHERE exception_id=? AND batch_id=?`, command.ExceptionID, command.BatchID).Scan(&linked); err != nil {
			return err
		}
		if linked != 1 {
			return domain.NewError(domain.CodeInvalid, "retained sample batch is not linked to exception")
		}
		id, err := newID("retained")
		if err != nil {
			return err
		}
		collected := command.CollectedAt
		if collected.IsZero() {
			collected = now
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO retained_samples(id,exception_id,batch_id,sample_code,quantity,storage_location,custodian,collected_at) VALUES(?,?,?,?,?,?,?,?)`, id, command.ExceptionID, command.BatchID, command.SampleCode, command.Quantity, command.StorageLocation, command.Custodian, collected.UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
		if _, err = appendEvent(ctx, tx, "exception.sample_retained", "exception", command.ExceptionID, command.Actor, map[string]any{"sample_code": command.SampleCode, "batch_id": command.BatchID, "quantity": command.Quantity}, now); err != nil {
			return err
		}
		result, err = exceptionTx(ctx, tx, command.ExceptionID)
		return err
	})
	return result, publicStorageError(err)
}

func (r *Repository) AddTransfer(ctx context.Context, command domain.TransferCommand, now time.Time) (domain.ColdChainException, error) {
	var result domain.ColdChainException
	err := (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 3, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		current, err := exceptionTx(ctx, tx, command.ExceptionID)
		if err != nil {
			return err
		}
		if current.Status != domain.ExceptionOpen {
			return domain.NewError(domain.CodeInvalidTransition, "resolved exception cannot accept transfers")
		}
		if command.From == "" || command.To == "" || command.From == command.To {
			return domain.NewError(domain.CodeInvalid, "distinct sender and receiver are required")
		}
		at := command.TransferredAt
		if at.IsZero() {
			at = now
		}
		id, err := newID("transfer")
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO custody_transfers(id,exception_id,sender,receiver,transferred_at) VALUES(?,?,?,?,?)`, id, command.ExceptionID, command.From, command.To, at.UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
		if _, err = appendEvent(ctx, tx, "exception.transferred", "exception", command.ExceptionID, command.Actor, map[string]string{"from": command.From, "to": command.To}, now); err != nil {
			return err
		}
		result, err = exceptionTx(ctx, tx, command.ExceptionID)
		return err
	})
	return result, publicStorageError(err)
}

func (r *Repository) ResolveException(ctx context.Context, command domain.ResolveCommand, key ed25519.PublicKey, now time.Time) (domain.ColdChainException, error) {
	var result domain.ColdChainException
	err := (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 3, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		current, err := exceptionTx(ctx, tx, command.ExceptionID)
		if err != nil {
			return err
		}
		if current.Status != domain.ExceptionOpen {
			return domain.NewError(domain.CodeInvalidTransition, "exception is already resolved")
		}
		current.Disposition = command.Disposition
		current.Signature = command.Signature
		if err := service.NewExceptionService().VerifyResolution(key, current); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE cold_chain_exceptions SET status=?,resolved_at=?,disposition=?,signature=? WHERE id=?`, domain.ExceptionResolved, now.UTC().Format(time.RFC3339Nano), command.Disposition, command.Signature, current.ID); err != nil {
			return err
		}
		for _, batchID := range current.BatchIDs {
			var other int
			if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM exception_batches eb JOIN cold_chain_exceptions e ON e.id=eb.exception_id WHERE eb.batch_id=? AND e.status=? AND e.id<>?`, batchID, domain.ExceptionOpen, current.ID).Scan(&other); err != nil {
				return err
			}
			if other == 0 {
				if _, err = tx.ExecContext(ctx, `UPDATE batches SET status=?,status_before_freeze=NULL,version=version+1,updated_at=? WHERE id=? AND status=?`, domain.BatchStored, now.UTC().Format(time.RFC3339Nano), batchID, domain.BatchFrozen); err != nil {
					return err
				}
			}
		}
		if _, err = appendEvent(ctx, tx, "exception.resolved", "exception", current.ID, command.Actor, map[string]string{"disposition": command.Disposition}, now); err != nil {
			return err
		}
		result, err = exceptionTx(ctx, tx, current.ID)
		return err
	})
	return result, publicStorageError(err)
}
