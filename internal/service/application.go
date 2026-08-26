package service

import (
	"context"
	"crypto/ed25519"
	"sync/atomic"

	"pharma-cold-chain-custody/internal/audit"
	"pharma-cold-chain-custody/internal/domain"
)

// Application is the runnable composition root for all named business components.
type Application struct {
	queries     Queries
	mutations   Mutations
	clock       Clock
	reviewKey   ed25519.PublicKey
	disposeKey  ed25519.PublicKey
	ready       atomic.Bool
	Batches     *BatchService
	Temperature *TemperatureService
	Expiry      *ExpiryService
	Dispatches  *DispatchService
	Reviews     *ReviewService
	Seals       *SealService
	Exceptions  *ExceptionService
}

func NewApplication(queries Queries, clock Clock) *Application {
	dispatches := NewDispatchService()
	mutations, _ := queries.(Mutations)
	return &Application{
		queries: queries, mutations: mutations, clock: clock, Batches: NewBatchService(), Temperature: NewTemperatureService(),
		Expiry: NewExpiryService(clock), Dispatches: dispatches, Reviews: NewReviewService(dispatches),
		Seals: NewSealService(), Exceptions: NewExceptionService(),
	}
}

func (a *Application) SetSigningKeys(review, disposition ed25519.PublicKey) {
	a.reviewKey = append(ed25519.PublicKey(nil), review...)
	a.disposeKey = append(ed25519.PublicKey(nil), disposition...)
}

func (a *Application) SetReady(ready bool) { a.ready.Store(ready) }
func (a *Application) Ready() bool         { return a.ready.Load() }

func (a *Application) Batch(ctx context.Context, id string) (domain.Batch, error) {
	return a.queries.Batch(ctx, id)
}

func (a *Application) Location(ctx context.Context, id string) (domain.StorageLocation, error) {
	return a.queries.Location(ctx, id)
}

func (a *Application) AuditAfter(ctx context.Context, after int64, limit int) ([]audit.Event, error) {
	return a.queries.AuditAfter(ctx, after, limit)
}

func (a *Application) writable() error {
	if !a.Ready() || a.mutations == nil {
		return domain.NewError(domain.CodeDBUnavailable, "write service is not ready")
	}
	return nil
}

func executeWrite[T any](a *Application, operation func(Mutations) (T, error)) (T, error) {
	var zero T
	if err := a.writable(); err != nil {
		return zero, err
	}
	return operation(a.mutations)
}

func (a *Application) Exception(ctx context.Context, id string) (domain.ColdChainException, error) {
	queries, ok := a.queries.(ExtendedQueries)
	if !ok {
		return domain.ColdChainException{}, domain.NewError(domain.CodeDBUnavailable, "exception query is unavailable")
	}
	return queries.Exception(ctx, id)
}

func (a *Application) Dispatch(ctx context.Context, id string) (domain.DispatchView, error) {
	queries, ok := a.queries.(ExtendedQueries)
	if !ok {
		return domain.DispatchView{}, domain.NewError(domain.CodeDBUnavailable, "dispatch query is unavailable")
	}
	return queries.Dispatch(ctx, id)
}

func (a *Application) AdmitBatch(ctx context.Context, command domain.BatchAdmission) (domain.AdmissionResult, error) {
	return executeWrite(a, func(m Mutations) (domain.AdmissionResult, error) { return m.AdmitBatch(ctx, command, a.clock.Now()) })
}
func (a *Application) MoveBatch(ctx context.Context, command domain.BatchMove) (domain.Batch, error) {
	return executeWrite(a, func(m Mutations) (domain.Batch, error) { return m.MoveBatch(ctx, command, a.clock.Now()) })
}
func (a *Application) SubmitSample(ctx context.Context, command domain.SampleSubmission) (domain.SampleResult, error) {
	return executeWrite(a, func(m Mutations) (domain.SampleResult, error) { return m.SubmitSample(ctx, command, a.clock.Now()) })
}
func (a *Application) ScanExpiry(ctx context.Context) (domain.ExpiryScanResult, error) {
	return executeWrite(a, func(m Mutations) (domain.ExpiryScanResult, error) { return m.ScanExpiry(ctx, a.clock.Now()) })
}
func (a *Application) CreateDispatch(ctx context.Context, command domain.DispatchCreate) (domain.DispatchView, error) {
	return executeWrite(a, func(m Mutations) (domain.DispatchView, error) { return m.CreateDispatch(context.Background(), command, a.clock.Now()) })
}
func (a *Application) UpdateDispatch(ctx context.Context, command domain.DispatchMutation) (domain.DispatchView, error) {
	return executeWrite(a, func(m Mutations) (domain.DispatchView, error) { return m.UpdateDispatch(ctx, command, a.clock.Now()) })
}
func (a *Application) CancelDispatch(ctx context.Context, command domain.DispatchMutation) (domain.DispatchView, error) {
	return executeWrite(a, func(m Mutations) (domain.DispatchView, error) { return m.CancelDispatch(ctx, command, a.clock.Now()) })
}
func (a *Application) ReviewDispatch(ctx context.Context, command domain.ReviewCommand) (domain.DispatchView, error) {
	return executeWrite(a, func(m Mutations) (domain.DispatchView, error) {
		return m.ReviewDispatch(ctx, command, a.reviewKey, a.clock.Now())
	})
}
func (a *Application) SealDispatch(ctx context.Context, command domain.SealCommand) (domain.DispatchView, error) {
	return executeWrite(a, func(m Mutations) (domain.DispatchView, error) { return m.SealDispatch(ctx, command, a.clock.Now()) })
}
func (a *Application) ReleaseDispatch(ctx context.Context, command domain.ReleaseCommand) (domain.DispatchView, error) {
	return executeWrite(a, func(m Mutations) (domain.DispatchView, error) { return m.ReleaseDispatch(ctx, command, a.clock.Now()) })
}
func (a *Application) AddRetainedSample(ctx context.Context, command domain.RetainedSampleCommand) (domain.ColdChainException, error) {
	return executeWrite(a, func(m Mutations) (domain.ColdChainException, error) {
		return m.AddRetainedSample(ctx, command, a.clock.Now())
	})
}
func (a *Application) AddTransfer(ctx context.Context, command domain.TransferCommand) (domain.ColdChainException, error) {
	return executeWrite(a, func(m Mutations) (domain.ColdChainException, error) {
		return m.AddTransfer(ctx, command, a.clock.Now())
	})
}
func (a *Application) ResolveException(ctx context.Context, command domain.ResolveCommand) (domain.ColdChainException, error) {
	return executeWrite(a, func(m Mutations) (domain.ColdChainException, error) {
		return m.ResolveException(ctx, command, a.disposeKey, a.clock.Now())
	})
}
