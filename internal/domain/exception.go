package domain

import "time"

type ExceptionStatus string

const (
	ExceptionOpen     ExceptionStatus = "OPEN"
	ExceptionResolved ExceptionStatus = "RESOLVED"
)

type ColdChainException struct {
	ID              string            `json:"id"`
	ZoneID          string            `json:"zone_id"`
	SampleID        string            `json:"sample_id,omitempty"`
	Status          ExceptionStatus   `json:"status"`
	Reason          string            `json:"reason"`
	OpenedAt        time.Time         `json:"opened_at"`
	ResolvedAt      time.Time         `json:"resolved_at,omitempty"`
	Disposition     string            `json:"disposition,omitempty"`
	Signature       []byte            `json:"signature,omitempty"`
	BatchIDs        []string          `json:"batch_ids"`
	RetainedSamples []RetainedSample  `json:"retained_samples"`
	Transfers       []CustodyTransfer `json:"transfers"`
}

type RetainedSample struct {
	ID              string    `json:"id"`
	ExceptionID     string    `json:"exception_id"`
	BatchID         string    `json:"batch_id"`
	SampleCode      string    `json:"sample_code"`
	Quantity        int64     `json:"quantity"`
	StorageLocation string    `json:"storage_location"`
	Custodian       string    `json:"custodian"`
	CollectedAt     time.Time `json:"collected_at"`
}

type CustodyTransfer struct {
	ID            string    `json:"id"`
	ExceptionID   string    `json:"exception_id"`
	From          string    `json:"from"`
	To            string    `json:"to"`
	TransferredAt time.Time `json:"transferred_at"`
}

// HasResolutionEvidence checks evidence required before atomic close and unfreeze.
func (e ColdChainException) HasResolutionEvidence() bool {
	if e.Disposition == "" || len(e.Signature) == 0 || len(e.RetainedSamples) == 0 || len(e.Transfers) == 0 {
		return false
	}
	for _, sample := range e.RetainedSamples {
		if sample.Quantity <= 0 || sample.SampleCode == "" || sample.StorageLocation == "" || sample.Custodian == "" {
			return false
		}
	}
	for _, transfer := range e.Transfers {
		if transfer.From == "" || transfer.To == "" || transfer.TransferredAt.IsZero() {
			return false
		}
	}
	return true
}
