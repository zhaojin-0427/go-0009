package domain

import "time"

// BatchAdmission is the canonical input for idempotent cold-room admission.
type BatchAdmission struct {
	IdempotencyKey string    `json:"-"`
	DrugCode       string    `json:"drug_code"`
	LotNumber      string    `json:"lot_number"`
	ExpiryDate     time.Time `json:"expiry_date"`
	Quantity       int64     `json:"quantity"`
	UnitCapacity   int64     `json:"unit_capacity"`
	LocationID     string    `json:"location_id"`
	ZoneID         string    `json:"zone_id"`
	Actor          string    `json:"actor"`
}

type AdmissionResult struct {
	Batch    Batch           `json:"batch"`
	Location StorageLocation `json:"location"`
}

type BatchMove struct {
	BatchID, TargetLocationID, ZoneID, Actor string
	ExpectedVersion                          int64
}

type SampleSubmission struct {
	ProbeID, SampleKey, Actor string
	SampledAt                 time.Time
	ValueMilliCelsius         int64
}

type SampleResult struct {
	Sample      TemperatureSample `json:"sample"`
	ExceptionID string            `json:"exception_id,omitempty"`
	Frozen      []string          `json:"frozen_batches,omitempty"`
}

type ExpiryScanResult struct {
	Alerts  []ExpiryAlert `json:"alerts"`
	Frozen  []string      `json:"frozen_batches"`
	AsOfUTC time.Time     `json:"as_of_utc"`
}

type DispatchCreate struct {
	IdempotencyKey string         `json:"-"`
	OwnerToken     string         `json:"owner_token"`
	LockTTLSeconds int64          `json:"lock_ttl_seconds,omitempty"`
	Lines          []DispatchLine `json:"lines"`
	Actor          string         `json:"actor"`
}

type DispatchMutation struct {
	DispatchID, OwnerToken, Actor string
	ExpectedVersion               int64
	Lines                         []DispatchLine
}

type ReviewCommand struct {
	DispatchID, OwnerToken, ReviewerID, Actor string
	ExpectedVersion                           int64
	ReviewedAt                                time.Time
	Signature                                 []byte
}

type SealCommand struct {
	DispatchID, SealNumber, ContentsHash, Actor string
	ExpectedVersion                             int64
}

type ReleaseCommand struct {
	DispatchID, Actor string
	ExpectedVersion   int64
}

type RetainedSampleCommand struct {
	ExceptionID, BatchID, SampleCode, StorageLocation, Custodian, Actor string
	Quantity                                                            int64
	CollectedAt                                                         time.Time
}

type TransferCommand struct {
	ExceptionID, From, To, Actor string
	TransferredAt                time.Time
}

type ResolveCommand struct {
	ExceptionID, Disposition, Actor string
	Signature                       []byte
}
