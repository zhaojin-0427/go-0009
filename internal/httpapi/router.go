package httpapi

import (
	"net/http"

	"pharma-cold-chain-custody/internal/service"
)

// NewRouter exposes the foundation's health and stable read endpoints.
func NewRouter(app *service.Application) http.Handler {
	mux := http.NewServeMux()
	batch := batchHandlers{app: app}
	probe := probeHandlers{app: app}
	dispatch := dispatchHandlers{app: app}
	exception := exceptionHandlers{app: app}
	audit := auditHandlers{app: app}
	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "live"})
	})
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		if !app.Ready() {
			writeError(w, r, domainUnavailable())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("GET /v1/batches/{id}", batch.getBatch)
	mux.HandleFunc("POST /v1/batches", batch.create)
	mux.HandleFunc("PATCH /v1/batches/{id}/location", batch.move)
	mux.HandleFunc("GET /v1/locations/{id}", batch.getLocation)
	mux.HandleFunc("POST /v1/probes/{id}/samples", probe.sample)
	mux.HandleFunc("POST /v1/maintenance/expiry-scan", probe.scanExpiry)
	mux.HandleFunc("POST /v1/dispatches", dispatch.create)
	mux.HandleFunc("GET /v1/dispatches/{id}", dispatch.get)
	mux.HandleFunc("PATCH /v1/dispatches/{id}/lines", dispatch.update)
	mux.HandleFunc("POST /v1/dispatches/{id}/cancel", dispatch.cancel)
	mux.HandleFunc("POST /v1/dispatches/{id}/review", dispatch.review)
	mux.HandleFunc("POST /v1/dispatches/{id}/seal", dispatch.seal)
	mux.HandleFunc("POST /v1/dispatches/{id}/release", dispatch.release)
	mux.HandleFunc("GET /v1/exceptions/{id}", exception.get)
	mux.HandleFunc("POST /v1/exceptions/{id}/retained-samples", exception.retain)
	mux.HandleFunc("POST /v1/exceptions/{id}/transfers", exception.transfer)
	mux.HandleFunc("POST /v1/exceptions/{id}/resolve", exception.resolve)
	mux.HandleFunc("GET /v1/audit", audit.list)
	return withBoundary(mux)
}

func domainUnavailable() error {
	return &serviceUnavailableError{}
}

type serviceUnavailableError struct{}

func (*serviceUnavailableError) Error() string { return "service is not ready" }
