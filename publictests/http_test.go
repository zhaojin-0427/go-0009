package publictests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pharma-cold-chain-custody/internal/httpapi"
	"pharma-cold-chain-custody/internal/service"
)

func TestHealthReadinessTracksApplicationState(t *testing.T) {
	app := service.NewApplication(fakeQueries{}, fixedClock{})
	router := httpapi.NewRouter(app)
	request := httptest.NewRequest(http.MethodGet, "/health/ready", nil)
	request.Header.Set("X-Request-ID", "public-test")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"request_id":"public-test"`) {
		t.Fatalf("unready response: %d %s", response.Code, response.Body.String())
	}
	app.SetReady(true)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("ready response: %d %s", response.Code, response.Body.String())
	}
}

func TestHTTPAdmissionPersistsAndCanBeRead(t *testing.T) {
	database := openTestStore(t)
	app := service.NewApplication(database.Repository(), fixedClock{time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	app.SetReady(true)
	router := httpapi.NewRouter(app)
	body := `{"drug_code":"RX-H","lot_number":"H","expiry_date":"2027-01-01T00:00:00Z","quantity":2,"unit_capacity":3,"location_id":"cold-A","zone_id":"cold-2-8"}`
	request := httptest.NewRequest(http.MethodPost, "/v1/batches", strings.NewReader(body))
	request.Header.Set("Idempotency-Key", "http-admit")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", response.Code, response.Body.String())
	}
	var payload struct {
		Batch struct {
			ID string `json:"id"`
		} `json:"batch"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil || payload.Batch.ID == "" {
		t.Fatalf("payload=%+v err=%v", payload, err)
	}
	if _, err := database.Repository().Batch(context.Background(), payload.Batch.ID); err != nil {
		t.Fatal(err)
	}
}

func TestAuditQueryValidatesSequence(t *testing.T) {
	app := service.NewApplication(fakeQueries{}, fixedClock{})
	response := httptest.NewRecorder()
	httpapi.NewRouter(app).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/audit?after_seq=-1", nil))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("response: %d %s", response.Code, response.Body.String())
	}
}
