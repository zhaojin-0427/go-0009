package httpapi

import (
	"net/http"
	"time"

	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/service"
)

type exceptionHandlers struct{ app *service.Application }

func (h exceptionHandlers) get(w http.ResponseWriter, r *http.Request) {
	value, err := h.app.Exception(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}
func (h exceptionHandlers) retain(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BatchID         string    `json:"batch_id"`
		SampleCode      string    `json:"sample_code"`
		Quantity        int64     `json:"quantity"`
		StorageLocation string    `json:"storage_location"`
		Custodian       string    `json:"custodian"`
		CollectedAt     time.Time `json:"collected_at"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := h.app.AddRetainedSample(r.Context(), domain.RetainedSampleCommand{ExceptionID: r.PathValue("id"), BatchID: body.BatchID, SampleCode: body.SampleCode, Quantity: body.Quantity, StorageLocation: body.StorageLocation, Custodian: body.Custodian, CollectedAt: body.CollectedAt, Actor: actor(r)})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, value)
}
func (h exceptionHandlers) transfer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From          string    `json:"from"`
		To            string    `json:"to"`
		TransferredAt time.Time `json:"transferred_at"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := h.app.AddTransfer(r.Context(), domain.TransferCommand{ExceptionID: r.PathValue("id"), From: body.From, To: body.To, TransferredAt: body.TransferredAt, Actor: actor(r)})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, value)
}
func (h exceptionHandlers) resolve(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Disposition string `json:"disposition"`
		Signature   []byte `json:"signature"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := h.app.ResolveException(r.Context(), domain.ResolveCommand{ExceptionID: r.PathValue("id"), Disposition: body.Disposition, Signature: body.Signature, Actor: actor(r)})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}
