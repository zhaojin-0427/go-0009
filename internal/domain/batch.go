package domain

import "time"

// Batch is the stable batch aggregate persisted by the custody service.
type Batch struct {
	ID                 string      `json:"id"`
	DrugCode           string      `json:"drug_code"`
	LotNumber          string      `json:"lot_number"`
	ExpiryDate         time.Time   `json:"expiry_date"`
	Quantity           int64       `json:"quantity"`
	ReservedQuantity   int64       `json:"reserved_quantity"`
	UnitCapacity       int64       `json:"unit_capacity"`
	LocationID         string      `json:"location_id"`
	Status             BatchStatus `json:"status"`
	StatusBeforeFreeze BatchStatus `json:"status_before_freeze,omitempty"`
	Version            int64       `json:"version"`
	CreatedAt          time.Time   `json:"created_at"`
	UpdatedAt          time.Time   `json:"updated_at"`
}

// Validate checks invariants that do not require repository state.
func (b Batch) Validate() error {
	if b.ID == "" || b.DrugCode == "" || b.LotNumber == "" || b.LocationID == "" {
		return NewError(CodeInvalid, "batch identity, drug, lot and location are required")
	}
	if b.Quantity <= 0 || b.UnitCapacity <= 0 || b.ReservedQuantity < 0 || b.ReservedQuantity > b.Quantity {
		return NewError(CodeInvalid, "batch quantities and unit capacity are invalid")
	}
	if b.ExpiryDate.IsZero() {
		return NewError(CodeInvalid, "expiry date is required")
	}
	return nil
}

// OccupiedUnits returns the physical capacity consumed by the active quantity.
func (b Batch) OccupiedUnits() int64 { return b.Quantity * b.UnitCapacity }

// Transition changes state only when the expected optimistic version is current.
func (b *Batch) Transition(expected int64, next BatchStatus, at time.Time) error {
	if expected != b.Version {
		err := NewError(CodeStaleBatchVersion, "batch version is stale")
		err.CurrentVersion = b.Version
		return err
	}
	if !CanTransition(b.Status, next) {
		return NewError(CodeInvalidTransition, "batch state transition is not allowed")
	}
	if next == BatchFrozen {
		b.StatusBeforeFreeze = b.Status
	}
	b.Status = next
	if next == BatchStored && b.StatusBeforeFreeze != "" {
		b.StatusBeforeFreeze = ""
	}
	b.Version++
	b.UpdatedAt = at.UTC()
	return nil
}
