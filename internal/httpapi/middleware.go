package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"

	"pharma-cold-chain-custody/internal/domain"
)

type requestIDKey struct{}

var requestSequence atomic.Uint64

func withBoundary(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if id == "" || len(id) > 128 {
			id = fmt.Sprintf("req-%016x", requestSequence.Add(1))
		}
		w.Header().Set("X-Request-ID", id)
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
	})
}

func requestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return domain.NewError(domain.CodeInvalid, "request body must be one valid JSON object")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return domain.NewError(domain.CodeInvalid, "request body contains trailing data")
	}
	return nil
}

func expectedVersion(r *http.Request) (int64, error) {
	raw := strings.Trim(strings.TrimSpace(r.Header.Get("If-Match")), `"`)
	value, err := strconv.ParseInt(raw, 10, 64)
	if raw == "" || err != nil || value <= 0 {
		return 0, domain.NewError(domain.CodeInvalid, "If-Match must contain a positive version")
	}
	return value, nil
}

func actor(r *http.Request) string {
	value := strings.TrimSpace(r.Header.Get("X-Actor"))
	if value == "" {
		return "api"
	}
	return value
}
