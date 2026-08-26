package httpapi

import (
	"net/http"
	"time"

	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/service"
)

type probeHandlers struct{ app *service.Application }

func (h probeHandlers) sample(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SampleKey string    `json:"sample_key"`
		SampledAt time.Time `json:"sampled_at"`
		Value     int64     `json:"value_milli_celsius"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.app.SubmitSample(r.Context(), domain.SampleSubmission{ProbeID: r.PathValue("id"), SampleKey: body.SampleKey, SampledAt: body.SampledAt, ValueMilliCelsius: body.Value, Actor: actor(r)})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (h probeHandlers) scanExpiry(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > 0 {
		var body map[string]any
		if err := decodeJSON(w, r, &body); err != nil {
			writeError(w, r, err)
			return
		}
	}
	result, err := h.app.ScanExpiry(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
