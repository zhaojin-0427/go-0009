package domain

import "time"

type DispatchStatus string

const (
	DispatchPreparing DispatchStatus = "PREPARING"
	DispatchReviewed  DispatchStatus = "REVIEWED"
	DispatchSealed    DispatchStatus = "SEALED"
	DispatchReleased  DispatchStatus = "RELEASED"
	DispatchCancelled DispatchStatus = "CANCELLED"
)

type Dispatch struct {
	ID                string         `json:"id"`
	IdempotencyKey    string         `json:"idempotency_key"`
	RequestHash       string         `json:"request_hash"`
	Status            DispatchStatus `json:"status"`
	Version           int64          `json:"version"`
	ReviewerID        string         `json:"reviewer_id,omitempty"`
	ReviewedAt        time.Time      `json:"reviewed_at,omitempty"`
	ReviewPayloadHash string         `json:"review_payload_hash,omitempty"`
	Signature         []byte         `json:"signature,omitempty"`
	SealedAt          time.Time      `json:"sealed_at,omitempty"`
	ResponseJSON      []byte         `json:"-"`
	Lines             []DispatchLine `json:"lines"`
}

// DispatchView includes the persistent lock and box evidence needed by clients.
type DispatchView struct {
	Dispatch Dispatch      `json:"dispatch"`
	Locks    []PickLock    `json:"locks,omitempty"`
	Box      *TransportBox `json:"box,omitempty"`
}

type DispatchLine struct {
	BatchID           string `json:"batch_id"`
	BatchVersion      int64  `json:"batch_version"`
	Quantity          int64  `json:"quantity"`
	EvidenceCutoffSeq int64  `json:"evidence_cutoff_seq"`
}

type PickLock struct {
	BatchID    string    `json:"batch_id"`
	DispatchID string    `json:"dispatch_id"`
	OwnerToken string    `json:"owner_token"`
	AcquiredAt time.Time `json:"acquired_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type TransportBox struct {
	ID           string    `json:"id"`
	DispatchID   string    `json:"dispatch_id"`
	SealNumber   string    `json:"seal_number"`
	ContentsHash string    `json:"contents_hash"`
	ReviewHash   string    `json:"review_hash"`
	SealedAt     time.Time `json:"sealed_at"`
}
