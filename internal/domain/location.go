package domain

// StorageLocation tracks capacity in a single temperature zone.
type StorageLocation struct {
	ID            string `json:"id"`
	ZoneID        string `json:"zone_id"`
	CapacityUnits int64  `json:"capacity_units"`
	OccupiedUnits int64  `json:"occupied_units"`
	Version       int64  `json:"version"`
}

// Allocate applies a capacity change while preserving the database constraint in memory.
func (l *StorageLocation) Allocate(units int64) error {
	if units <= 0 {
		return NewError(CodeInvalid, "allocated units must be positive")
	}
	if l.OccupiedUnits+units > l.CapacityUnits {
		return NewError(CodeCapacityExceeded, "storage location has insufficient capacity")
	}
	l.OccupiedUnits += units
	l.Version++
	return nil
}

// Release removes occupied units without allowing negative occupancy.
func (l *StorageLocation) Release(units int64) error {
	if units <= 0 || units > l.OccupiedUnits {
		return NewError(CodeInvalid, "released units exceed occupied capacity")
	}
	l.OccupiedUnits -= units
	l.Version++
	return nil
}
