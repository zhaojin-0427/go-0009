package domain

// BatchStatus is the persisted cold-chain batch state.
type BatchStatus string

const (
	BatchReceived BatchStatus = "RECEIVED"
	BatchStored   BatchStatus = "STORED"
	BatchPicking  BatchStatus = "PICKING"
	BatchReviewed BatchStatus = "REVIEWED"
	BatchSealed   BatchStatus = "SEALED"
	BatchReleased BatchStatus = "RELEASED"
	BatchFrozen   BatchStatus = "FROZEN"
)

// CanTransition enforces the documented forward-only state machine and freeze entry points.
func CanTransition(from, to BatchStatus) bool {
	if to == BatchFrozen {
		return from == BatchReceived || from == BatchStored || from == BatchPicking
	}
	return (from == BatchReceived && to == BatchStored) ||
		(from == BatchStored && to == BatchPicking) ||
		(from == BatchPicking && to == BatchReviewed) ||
		(from == BatchReviewed && to == BatchSealed) ||
		(from == BatchSealed && to == BatchReleased) ||
		(from == BatchFrozen && to == BatchStored)
}
