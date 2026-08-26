package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"pharma-cold-chain-custody/internal/domain"
)

type errorResponse struct {
	Code           domain.ErrorCode `json:"code"`
	Message        string           `json:"message"`
	RequestID      string           `json:"request_id"`
	CurrentVersion int64            `json:"current_version"`
	Details        map[string]any   `json:"details,omitempty"`
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusServiceUnavailable
	response := errorResponse{Code: domain.CodeDBUnavailable, Message: "service is temporarily unavailable", RequestID: requestID(r.Context())}
	var failure *domain.Error
	if errors.As(err, &failure) {
		response.Code = failure.Code
		response.Message = failure.Message
		response.CurrentVersion = failure.CurrentVersion
		response.Details = failure.Details
		switch failure.Code {
		case domain.CodeInvalid:
			status = http.StatusBadRequest
		case domain.CodeNotFound:
			status = http.StatusNotFound
		case domain.CodeStaleBatchVersion, domain.CodeSampleKeyReused, domain.CodeIdempotencyMismatch,
			domain.CodeLockConflict, domain.CodeImmutableAfterReview, domain.CodeSealConflict:
			status = http.StatusConflict
		case domain.CodeCapacityExceeded, domain.CodeZoneMismatch, domain.CodeInvalidTransition,
			domain.CodeQualityEvidenceNeeded, domain.CodeSignatureInvalid, domain.CodeContentsMismatch:
			status = http.StatusUnprocessableEntity
		}
	}
	writeJSON(w, status, response)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
