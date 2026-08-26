package publictests

import (
	"context"
	"testing"
	"time"

	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/service"
)

func TestTemperatureBoundariesAreAccepted(t *testing.T) {
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	probe := domain.Probe{ID: "p", ZoneID: "z", CalibratedFrom: at.Add(-time.Hour), CalibratedUntil: at.Add(time.Hour)}
	zone := domain.TemperatureZone{ID: "z", MinMilliCelsius: 2000, MaxMilliCelsius: 8000}
	for _, value := range []int64{2000, 8000} {
		decision, err := service.NewTemperatureService().Decide(probe, zone, at, value)
		if err != nil || decision != domain.SampleAccepted {
			t.Fatalf("boundary %d: decision=%s err=%v", value, decision, err)
		}
	}
}

func TestPersistentOutOfRangeSampleFreezesBatch(t *testing.T) {
	db := openTestStore(t)
	repo := db.Repository()
	now := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	admitted, err := repo.AdmitBatch(context.Background(), domain.BatchAdmission{IdempotencyKey: "temp-batch", DrugCode: "RX-T", LotNumber: "T", ExpiryDate: now.AddDate(1, 0, 0), Quantity: 2, UnitCapacity: 1, LocationID: "cold-A", ZoneID: "cold-2-8"}, now)
	if err != nil {
		t.Fatal(err)
	}
	result, err := repo.SubmitSample(context.Background(), domain.SampleSubmission{ProbeID: "probe-1", SampleKey: "too-warm", SampledAt: now, ValueMilliCelsius: 8001}, now)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := repo.Batch(context.Background(), admitted.Batch.ID)
	if err != nil || result.ExceptionID == "" || batch.Status != domain.BatchFrozen {
		t.Fatalf("result=%+v batch=%+v err=%v", result, batch, err)
	}
	exception, err := repo.Exception(context.Background(), result.ExceptionID)
	if err != nil || len(exception.BatchIDs) != 1 {
		t.Fatalf("exception=%+v err=%v", exception, err)
	}
}

func TestOutOfRangeAndExpiredCalibrationDiffer(t *testing.T) {
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	zone := domain.TemperatureZone{ID: "z", MinMilliCelsius: 2000, MaxMilliCelsius: 8000}
	probe := domain.Probe{ZoneID: "z", CalibratedFrom: at.Add(-time.Hour), CalibratedUntil: at.Add(time.Hour)}
	decision, err := service.NewTemperatureService().Decide(probe, zone, at, 1999)
	if err != nil || decision != domain.SampleOutOfRange {
		t.Fatalf("out-of-range decision=%s err=%v", decision, err)
	}
	probe.CalibratedUntil = at.Add(-time.Second)
	decision, err = service.NewTemperatureService().Decide(probe, zone, at, 9000)
	if err != nil || decision != domain.SampleCalibrationExpired {
		t.Fatalf("expired decision=%s err=%v", decision, err)
	}
}

func TestTemperatureRejectsNonMonotonicSample(t *testing.T) {
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	probe := domain.Probe{ZoneID: "z", CalibratedFrom: at.Add(-time.Hour), CalibratedUntil: at.Add(time.Hour), LastValidSampleAt: at}
	zone := domain.TemperatureZone{ID: "z", MinMilliCelsius: 0, MaxMilliCelsius: 10000}
	if _, err := service.NewTemperatureService().Decide(probe, zone, at.Add(-time.Nanosecond), 5000); err == nil {
		t.Fatal("expected non-monotonic sample to fail")
	}
}
