package httpapi

import (
	"net/http"

	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/service"
)

type batchHandlers struct{ app *service.Application }

func (h batchHandlers) getBatch(w http.ResponseWriter, r *http.Request) {
	batch, err := h.app.Batch(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

func (h batchHandlers) create(w http.ResponseWriter, r *http.Request) {
	var command domain.BatchAdmission
	if err := decodeJSON(w, r, &command); err != nil {
		writeError(w, r, err)
		return
	}
	command.IdempotencyKey = r.Header.Get("Idempotency-Key")
	command.Actor = actor(r)
	result, err := h.app.AdmitBatch(r.Context(), command)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (h batchHandlers) move(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LocationID string `json:"location_id"`
		ZoneID     string `json:"zone_id"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	version, err := expectedVersion(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.app.MoveBatch(r.Context(), domain.BatchMove{BatchID: r.PathValue("id"), TargetLocationID: body.LocationID, ZoneID: body.ZoneID, ExpectedVersion: version, Actor: actor(r)})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h batchHandlers) getLocation(w http.ResponseWriter, r *http.Request) {
	location, err := h.app.Location(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, location)
}
