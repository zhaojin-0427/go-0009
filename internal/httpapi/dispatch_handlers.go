package httpapi

import (
	"net/http"
	"time"

	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/service"
)

type dispatchHandlers struct{ app *service.Application }

func (h dispatchHandlers) get(w http.ResponseWriter, r *http.Request) {
	value, err := h.app.Dispatch(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}
func (h dispatchHandlers) create(w http.ResponseWriter, r *http.Request) {
	var command domain.DispatchCreate
	if err := decodeJSON(w, r, &command); err != nil {
		writeError(w, r, err)
		return
	}
	command.IdempotencyKey = r.Header.Get("Idempotency-Key")
	command.Actor = actor(r)
	value, err := h.app.CreateDispatch(r.Context(), command)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, value)
}
func (h dispatchHandlers) update(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OwnerToken string                `json:"owner_token"`
		Lines      []domain.DispatchLine `json:"lines"`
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
	value, err := h.app.UpdateDispatch(r.Context(), domain.DispatchMutation{DispatchID: r.PathValue("id"), OwnerToken: body.OwnerToken, ExpectedVersion: version, Lines: body.Lines, Actor: actor(r)})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}
func (h dispatchHandlers) cancel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OwnerToken string `json:"owner_token"`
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
	value, err := h.app.CancelDispatch(r.Context(), domain.DispatchMutation{DispatchID: r.PathValue("id"), OwnerToken: body.OwnerToken, ExpectedVersion: version, Actor: actor(r)})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}
func (h dispatchHandlers) review(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OwnerToken string    `json:"owner_token"`
		ReviewerID string    `json:"reviewer_id"`
		ReviewedAt time.Time `json:"reviewed_at"`
		Signature  []byte    `json:"signature"`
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
	value, err := h.app.ReviewDispatch(r.Context(), domain.ReviewCommand{DispatchID: r.PathValue("id"), OwnerToken: body.OwnerToken, ReviewerID: body.ReviewerID, ReviewedAt: body.ReviewedAt, Signature: body.Signature, ExpectedVersion: version, Actor: actor(r)})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}
func (h dispatchHandlers) seal(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SealNumber   string `json:"seal_number"`
		ContentsHash string `json:"contents_hash,omitempty"`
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
	value, err := h.app.SealDispatch(r.Context(), domain.SealCommand{DispatchID: r.PathValue("id"), SealNumber: body.SealNumber, ContentsHash: body.ContentsHash, ExpectedVersion: version, Actor: actor(r)})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}
func (h dispatchHandlers) release(w http.ResponseWriter, r *http.Request) {
	version, err := expectedVersion(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	value, err := h.app.ReleaseDispatch(r.Context(), domain.ReleaseCommand{DispatchID: r.PathValue("id"), ExpectedVersion: version, Actor: actor(r)})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}
