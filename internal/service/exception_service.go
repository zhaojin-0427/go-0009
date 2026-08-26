package service

import (
	"crypto/ed25519"
	"encoding/json"

	"pharma-cold-chain-custody/internal/audit"
	"pharma-cold-chain-custody/internal/domain"
)

// ExceptionService gates resolution on retained sample, transfer and signed disposition evidence.
type ExceptionService struct{}

func NewExceptionService() *ExceptionService { return &ExceptionService{} }

func (s *ExceptionService) ResolutionPayload(exception domain.ColdChainException) ([]byte, error) {
	if exception.ID == "" || exception.Disposition == "" || len(exception.RetainedSamples) == 0 || len(exception.Transfers) == 0 {
		return nil, domain.NewError(domain.CodeQualityEvidenceNeeded, "retained sample, transfer and disposition evidence are required")
	}
	for _, sample := range exception.RetainedSamples {
		if sample.Quantity <= 0 || sample.SampleCode == "" || sample.StorageLocation == "" || sample.Custodian == "" {
			return nil, domain.NewError(domain.CodeQualityEvidenceNeeded, "retained sample evidence is incomplete")
		}
	}
	for _, transfer := range exception.Transfers {
		if transfer.From == "" || transfer.To == "" || transfer.TransferredAt.IsZero() {
			return nil, domain.NewError(domain.CodeQualityEvidenceNeeded, "custody transfer evidence is incomplete")
		}
	}
	raw, err := json.Marshal(struct {
		ID          string `json:"exception_id"`
		Disposition string `json:"disposition"`
	}{exception.ID, exception.Disposition})
	if err != nil {
		return nil, err
	}
	return audit.CanonicalJSON(raw)
}

func (s *ExceptionService) VerifyResolution(publicKey ed25519.PublicKey, exception domain.ColdChainException) error {
	payload, err := s.ResolutionPayload(exception)
	if err != nil {
		return err
	}
	if len(publicKey) != ed25519.PublicKeySize || !ed25519.Verify(publicKey, payload, exception.Signature) {
		return domain.NewError(domain.CodeSignatureInvalid, "disposition signature is invalid")
	}
	return nil
}
