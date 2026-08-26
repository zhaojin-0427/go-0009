package publictests

import (
	"reflect"
	"testing"
	"time"

	"pharma-cold-chain-custody/internal/service"
)

func TestExpiryUsesUTCCalendarDaysAndThresholds(t *testing.T) {
	now := time.Date(2026, 1, 1, 23, 30, 0, 0, time.FixedZone("plus-eight", 8*60*60))
	batch := validBatch()
	batch.ExpiryDate = time.Date(2026, 1, 31, 10, 0, 0, 0, time.UTC)
	assessment := service.NewExpiryService(fixedClock{now}).Assess(batch)
	if assessment.RemainingDays != 30 || !reflect.DeepEqual(assessment.Thresholds, []int{90, 30}) {
		t.Fatalf("unexpected assessment: %+v", assessment)
	}
}

func TestExpiryDateFreezesBatch(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	batch := validBatch()
	batch.ExpiryDate = now
	assessment := service.NewExpiryService(fixedClock{now}).Assess(batch)
	if !assessment.Freeze || assessment.RemainingDays != 0 {
		t.Fatalf("expected expiry freeze: %+v", assessment)
	}
}
