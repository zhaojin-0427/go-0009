package service

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"pharma-cold-chain-custody/internal/audit"
	"pharma-cold-chain-custody/internal/domain"
)

type reviewPayload struct {
	DispatchID string                `json:"dispatch_id"`
	Version    int64                 `json:"version"`
	Lines      []domain.DispatchLine `json:"lines"`
	ReviewerID string                `json:"reviewer_id"`
	ReviewedAt string                `json:"reviewed_at"`
}

// ReviewService verifies the documented Ed25519 canonical review signature.
type ReviewService struct{ dispatches *DispatchService }

func NewReviewService(dispatches *DispatchService) *ReviewService {
	return &ReviewService{dispatches: dispatches}
}

func (s *ReviewService) Payload(dispatchID string, version int64, lines []domain.DispatchLine, reviewer string, at time.Time) ([]byte, string, error) {
	if dispatchID == "" || version <= 0 || reviewer == "" || at.IsZero() {
		return nil, "", domain.NewError(domain.CodeInvalid, "review identity, version and timestamp are required")
	}
	_, normalized, err := s.dispatches.RequestHash(lines)
	if err != nil {
		return nil, "", err
	}
	raw, err := json.Marshal(reviewPayload{dispatchID, version, normalized, reviewer, at.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return nil, "", err
	}
	canonical, err := audit.CanonicalJSON(raw)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(canonical)
	return canonical, hex.EncodeToString(sum[:]), nil
}

func (s *ReviewService) Verify(publicKey ed25519.PublicKey, payload, signature []byte) error {
	if len(publicKey) != ed25519.PublicKeySize || !ed25519.Verify(publicKey, payload, signature) {
		return domain.NewError(domain.CodeSignatureInvalid, "review signature is invalid")
	}
	return nil
}
