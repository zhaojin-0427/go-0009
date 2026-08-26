package httpapi

import (
	"net/http"
	"strconv"

	"pharma-cold-chain-custody/internal/domain"
	"pharma-cold-chain-custody/internal/service"
)

type auditHandlers struct{ app *service.Application }

func (h auditHandlers) list(w http.ResponseWriter, r *http.Request) {
	after := int64(0)
	if raw := r.URL.Query().Get("after_seq"); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 0 {
			writeError(w, r, domain.NewError(domain.CodeInvalid, "after_seq must be a non-negative integer"))
			return
		}
		after = value
	}
	events, err := h.app.AuditAfter(r.Context(), after, 100)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}
