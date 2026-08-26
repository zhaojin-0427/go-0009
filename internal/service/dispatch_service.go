package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"

	"pharma-cold-chain-custody/internal/audit"
	"pharma-cold-chain-custody/internal/domain"
)

// DispatchService normalizes dispatch lines for global idempotency and lock acquisition.
type DispatchService struct{}

func NewDispatchService() *DispatchService { return &DispatchService{} }

// RequestHash validates and hashes batch-sorted dispatch input.
func (s *DispatchService) RequestHash(lines []domain.DispatchLine) (string, []domain.DispatchLine, error) {
	if len(lines) == 0 {
		return "", nil, domain.NewError(domain.CodeInvalid, "dispatch requires at least one line")
	}
	normalized := append([]domain.DispatchLine(nil), lines...)
	sort.Slice(normalized, func(i, j int) bool { return normalized[i].BatchID < normalized[j].BatchID })
	for i, line := range normalized {
		if line.BatchID == "" || line.BatchVersion <= 0 || line.Quantity <= 0 || line.EvidenceCutoffSeq < 0 {
			return "", nil, domain.NewError(domain.CodeInvalid, "dispatch line is invalid")
		}
		if i > 0 && normalized[i-1].BatchID == line.BatchID {
			return "", nil, domain.NewError(domain.CodeInvalid, "dispatch contains a duplicate batch")
		}
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return "", nil, err
	}
	canonical, err := audit.CanonicalJSON(raw)
	if err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), normalized, nil
}
