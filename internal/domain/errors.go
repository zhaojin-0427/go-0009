package domain

import "fmt"

// ErrorCode is a stable machine-readable failure identifier used at every boundary.
type ErrorCode string

const (
	CodeInvalid               ErrorCode = "INVALID_REQUEST"
	CodeNotFound              ErrorCode = "NOT_FOUND"
	CodeStaleBatchVersion     ErrorCode = "STALE_BATCH_VERSION"
	CodeCapacityExceeded      ErrorCode = "CAPACITY_EXCEEDED"
	CodeZoneMismatch          ErrorCode = "ZONE_MISMATCH"
	CodeInvalidTransition     ErrorCode = "INVALID_BATCH_TRANSITION"
	CodeSampleKeyReused       ErrorCode = "SAMPLE_KEY_REUSED"
	CodeIdempotencyMismatch   ErrorCode = "IDEMPOTENCY_MISMATCH"
	CodeLockConflict          ErrorCode = "PICK_LOCK_CONFLICT"
	CodeImmutableAfterReview  ErrorCode = "IMMUTABLE_AFTER_REVIEW"
	CodeQualityEvidenceNeeded ErrorCode = "QUALITY_EVIDENCE_REQUIRED"
	CodeSignatureInvalid      ErrorCode = "SIGNATURE_INVALID"
	CodeSealConflict          ErrorCode = "SEAL_CONFLICT"
	CodeContentsMismatch      ErrorCode = "CONTENTS_MISMATCH"
	CodeAuditChainInvalid     ErrorCode = "AUDIT_CHAIN_INVALID"
	CodeDBUnavailable         ErrorCode = "DB_UNAVAILABLE"
)

// Error carries a public code without leaking storage implementation details.
type Error struct {
	Code           ErrorCode
	Message        string
	CurrentVersion int64
	Details        map[string]any
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Message) }

// NewError creates a domain failure suitable for translation by the HTTP boundary.
func NewError(code ErrorCode, message string) *Error {
	return &Error{Code: code, Message: message}
}
