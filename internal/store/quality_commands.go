package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/service"
)

func (r *Repository) SubmitSample(ctx context.Context, command domain.SampleSubmission, now time.Time) (domain.SampleResult, error) {
	hash, _, err := requestDigest(command)
	if err != nil {
		return domain.SampleResult{}, err
	}
	var result domain.SampleResult
	err = (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 4, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		var existing domain.TemperatureSample
		var sampled string
		err := tx.QueryRowContext(ctx, `SELECT id,probe_id,sample_key,sampled_at,value_milli_celsius,decision,request_hash FROM temperature_samples WHERE sample_key=?`, command.SampleKey).Scan(&existing.ID, &existing.ProbeID, &existing.SampleKey, &sampled, &existing.ValueMilliCelsius, &existing.Decision, &existing.RequestHash)
		if err == nil {
			if existing.RequestHash != hash {
				return domain.NewError(domain.CodeSampleKeyReused, "sample key is bound to different evidence")
			}
			existing.SampledAt, _ = time.Parse(time.RFC3339Nano, sampled)
			result.Sample = existing
			tx.QueryRowContext(ctx, `SELECT COALESCE(id,'') FROM cold_chain_exceptions WHERE sample_id=?`, existing.ID).Scan(&result.ExceptionID)
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if command.ProbeID == "" || command.SampleKey == "" || command.SampledAt.IsZero() {
			return domain.NewError(domain.CodeInvalid, "probe, sample key and sampled_at are required")
		}
		var probe domain.Probe
		var from, until, last sql.NullString
		var zone domain.TemperatureZone
		if err = tx.QueryRowContext(ctx, `SELECT id,zone_id,calibrated_from,calibrated_until,last_valid_sample_at,version FROM probes WHERE id=?`, command.ProbeID).Scan(&probe.ID, &probe.ZoneID, &from, &until, &last, &probe.Version); errors.Is(err, sql.ErrNoRows) {
			return domain.NewError(domain.CodeNotFound, "probe not found")
		}
		if err != nil {
			return err
		}
		probe.CalibratedFrom, _ = time.Parse(time.RFC3339Nano, from.String)
		probe.CalibratedUntil, _ = time.Parse(time.RFC3339Nano, until.String)
		if last.Valid {
			probe.LastValidSampleAt, _ = time.Parse(time.RFC3339Nano, last.String)
		}
		if err = tx.QueryRowContext(ctx, `SELECT id,name,min_milli_celsius,max_milli_celsius FROM temperature_zones WHERE id=?`, probe.ZoneID).Scan(&zone.ID, &zone.Name, &zone.MinMilliCelsius, &zone.MaxMilliCelsius); err != nil {
			return err
		}
		at := command.SampledAt.UTC()
		decision, err := service.NewTemperatureService().Decide(probe, zone, at, command.ValueMilliCelsius)
		if err != nil {
			return err
		}
		id, err := newID("sample")
		if err != nil {
			return err
		}
		result.Sample = domain.TemperatureSample{ID: id, ProbeID: probe.ID, SampleKey: command.SampleKey, SampledAt: at, ValueMilliCelsius: command.ValueMilliCelsius, Decision: decision, RequestHash: hash}
		if _, err = tx.ExecContext(ctx, `INSERT INTO temperature_samples(id,probe_id,sample_key,sampled_at,value_milli_celsius,decision,request_hash) VALUES(?,?,?,?,?,?,?)`, id, probe.ID, command.SampleKey, at.Format(time.RFC3339Nano), command.ValueMilliCelsius, decision, hash); err != nil {
			return err
		}
		if decision != domain.SampleCalibrationExpired {
			if _, err = tx.ExecContext(ctx, `UPDATE probes SET last_valid_sample_at=?,version=version+1 WHERE id=?`, at.Format(time.RFC3339Nano), probe.ID); err != nil {
				return err
			}
		}
		if decision == domain.SampleOutOfRange {
			exceptionID, err := newID("exception")
			if err != nil {
				return err
			}
			result.ExceptionID = exceptionID
			if _, err = tx.ExecContext(ctx, `INSERT INTO cold_chain_exceptions(id,zone_id,sample_id,status,reason,opened_at) VALUES(?,?,?,?,?,?)`, exceptionID, zone.ID, id, domain.ExceptionOpen, "temperature outside configured closed interval", now.UTC().Format(time.RFC3339Nano)); err != nil {
				return err
			}
			rows, err := tx.QueryContext(ctx, `SELECT b.id FROM batches b JOIN storage_locations l ON l.id=b.location_id WHERE l.zone_id=? AND b.status IN (?,?,?) ORDER BY b.id`, zone.ID, domain.BatchReceived, domain.BatchStored, domain.BatchPicking)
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
			for _, batchID := range ids {
				if err = freezeBatchTx(ctx, tx, batchID, exceptionID, now); err != nil {
					return err
				}
				result.Frozen = append(result.Frozen, batchID)
			}
		}
		_, err = appendEvent(ctx, tx, "temperature.sampled", "sample", id, command.Actor, result, now)
		return err
	})
	return result, publicStorageError(err)
}

func (r *Repository) ScanExpiry(ctx context.Context, now time.Time) (domain.ExpiryScanResult, error) {
	result := domain.ExpiryScanResult{AsOfUTC: utcDateStore(now)}
	err := (&SQLite{db: r.db}).WriteTx(ctx, TxOptions{Attempts: 4, Backoff: 5 * time.Millisecond}, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id,expiry_date,status FROM batches WHERE status<>? ORDER BY id`, domain.BatchReleased)
		if err != nil {
			return err
		}
		defer rows.Close()
		type candidate struct {
			id, expiry string
			status     domain.BatchStatus
		}
		var values []candidate
		for rows.Next() {
			var c candidate
			if err = rows.Scan(&c.id, &c.expiry, &c.status); err != nil {
				return err
			}
			values = append(values, c)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		for _, c := range values {
			expiry, err := time.Parse(time.RFC3339, c.expiry)
			if err != nil {
				return err
			}
			days := int(utcDateStore(expiry).Sub(result.AsOfUTC) / (24 * time.Hour))
			for _, threshold := range []int{90, 30, 7} {
				if days <= threshold {
					alertID, _ := newID("alert")
					res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO expiry_alerts(id,batch_id,threshold_days,observed_date,event_seq) VALUES(?,?,?,?,0)`, alertID, c.id, threshold, result.AsOfUTC.Format(time.RFC3339))
					if err != nil {
						return err
					}
					changed, _ := res.RowsAffected()
					if changed == 1 {
						result.Alerts = append(result.Alerts, domain.ExpiryAlert{ID: alertID, BatchID: c.id, ThresholdDays: threshold, ObservedDate: result.AsOfUTC})
					}
				}
			}
			if days <= 0 && c.status != domain.BatchFrozen {
				if err = freezeBatchTx(ctx, tx, c.id, "", now); err != nil {
					return err
				}
				result.Frozen = append(result.Frozen, c.id)
			}
		}
		if len(result.Alerts) == 0 && len(result.Frozen) == 0 {
			return nil
		}
		seq, err := appendEvent(ctx, tx, "expiry.scanned", "maintenance", "expiry", "system", result, now)
		if err != nil {
			return err
		}
		for i := range result.Alerts {
			result.Alerts[i].EventSeq = seq
			_, err = tx.ExecContext(ctx, `UPDATE expiry_alerts SET event_seq=? WHERE id=?`, seq, result.Alerts[i].ID)
			if err != nil {
				return err
			}
		}
		return nil
	})
	return result, publicStorageError(err)
}

func freezeBatchTx(ctx context.Context, tx *sql.Tx, batchID, exceptionID string, now time.Time) error {
	b, err := batchTx(ctx, tx, batchID)
	if err != nil {
		return err
	}
	if b.Status == domain.BatchFrozen {
		if exceptionID != "" {
			_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO exception_batches(exception_id,batch_id) VALUES(?,?)`, exceptionID, batchID)
		}
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT dispatch_id FROM pick_locks WHERE batch_id=?`, batchID)
	if err != nil {
		return err
	}
	var dispatches []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		dispatches = append(dispatches, id)
	}
	rows.Close()
	for _, id := range dispatches {
		if _, err = tx.ExecContext(ctx, `DELETE FROM pick_locks WHERE dispatch_id=?`, id); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE batches SET status=?,status_before_freeze=?,version=version+1,updated_at=? WHERE id=?`, domain.BatchFrozen, b.Status, now.UTC().Format(time.RFC3339Nano), batchID)
	if err != nil {
		return err
	}
	if exceptionID != "" {
		_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO exception_batches(exception_id,batch_id) VALUES(?,?)`, exceptionID, batchID)
	}
	return err
}

func cancelDispatchTx(ctx context.Context, tx *sql.Tx, dispatchID string, now time.Time, reason string) error {
	rows, err := tx.QueryContext(ctx, `SELECT batch_id,quantity FROM dispatch_lines WHERE dispatch_id=?`, dispatchID)
	if err != nil {
		return err
	}
	type line struct {
		id string
		q  int64
	}
	var lines []line
	for rows.Next() {
		var l line
		if err = rows.Scan(&l.id, &l.q); err != nil {
			rows.Close()
			return err
		}
		lines = append(lines, l)
	}
	rows.Close()
	for _, l := range lines {
		_, err = tx.ExecContext(ctx, `UPDATE batches SET reserved_quantity=MAX(0,reserved_quantity-?),status=CASE WHEN status=? THEN ? ELSE status END,version=version+1,updated_at=? WHERE id=?`, l.q, domain.BatchPicking, domain.BatchStored, now.UTC().Format(time.RFC3339Nano), l.id)
		if err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM pick_locks WHERE dispatch_id=?`, dispatchID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE dispatches SET status=?,version=version+1,response_json=? WHERE id=? AND status=?`, domain.DispatchCancelled, []byte(`{"reason":"`+reason+`"}`), dispatchID, domain.DispatchPreparing)
	return err
}
