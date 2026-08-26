package service

import (
	"context"
	"crypto/ed25519"
	"time"

	"pharma-cold-chain-custody/internal/audit"
	"pharma-cold-chain-custody/internal/domain"
)

// Clock makes expiry, lock and evidence decisions deterministic in tests and recovery.
type Clock interface{ Now() time.Time }

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now().UTC() }

// Queries is the stable read boundary implemented by SQLite repositories.
type Queries interface {
	Batch(context.Context, string) (domain.Batch, error)
	Location(context.Context, string) (domain.StorageLocation, error)
	AuditAfter(context.Context, int64, int) ([]audit.Event, error)
}

type ExtendedQueries interface {
	Exception(context.Context, string) (domain.ColdChainException, error)
	Dispatch(context.Context, string) (domain.DispatchView, error)
}

// Mutations is implemented by the SQLite transaction repository. Each method is
// one documented consistency boundary, never a collection of partial writes.
type Mutations interface {
	AdmitBatch(context.Context, domain.BatchAdmission, time.Time) (domain.AdmissionResult, error)
	MoveBatch(context.Context, domain.BatchMove, time.Time) (domain.Batch, error)
	SubmitSample(context.Context, domain.SampleSubmission, time.Time) (domain.SampleResult, error)
	ScanExpiry(context.Context, time.Time) (domain.ExpiryScanResult, error)
	CreateDispatch(context.Context, domain.DispatchCreate, time.Time) (domain.DispatchView, error)
	UpdateDispatch(context.Context, domain.DispatchMutation, time.Time) (domain.DispatchView, error)
	CancelDispatch(context.Context, domain.DispatchMutation, time.Time) (domain.DispatchView, error)
	ReviewDispatch(context.Context, domain.ReviewCommand, ed25519.PublicKey, time.Time) (domain.DispatchView, error)
	SealDispatch(context.Context, domain.SealCommand, time.Time) (domain.DispatchView, error)
	ReleaseDispatch(context.Context, domain.ReleaseCommand, time.Time) (domain.DispatchView, error)
	AddRetainedSample(context.Context, domain.RetainedSampleCommand, time.Time) (domain.ColdChainException, error)
	AddTransfer(context.Context, domain.TransferCommand, time.Time) (domain.ColdChainException, error)
	ResolveException(context.Context, domain.ResolveCommand, ed25519.PublicKey, time.Time) (domain.ColdChainException, error)
}
