package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"

	"pharma-cold-chain-custody/internal/audit"
	"pharma-cold-chain-custody/internal/domain"
)

// SealService calculates the immutable contents digest checked again at release.
type SealService struct{}

func NewSealService() *SealService { return &SealService{} }

func (s *SealService) ContentsHash(lines []domain.DispatchLine) (string, error) {
	normalized := append([]domain.DispatchLine(nil), lines...)
	sort.Slice(normalized, func(i, j int) bool { return normalized[i].BatchID < normalized[j].BatchID })
	raw, err := json.Marshal(normalized)
	if err != nil {
		return "", err
	}
	canonical, err := audit.CanonicalJSON(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func (s *SealService) ValidateRelease(box domain.TransportBox, currentContentsHash, reviewHash string) error {
	if box.SealNumber == "" || box.ContentsHash != currentContentsHash || box.ReviewHash != reviewHash {
		return domain.NewError(domain.CodeQualityEvidenceNeeded, "sealed contents or review digest does not match")
	}
	return nil
}
