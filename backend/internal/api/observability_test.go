package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestRequestLoggerUsesRoutePatternsAndOmitsURLSecrets(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return requestLoggerWithLogger(logger, next)
	})
	router.Get("/api/v1/layouts/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	const layoutID = "layout-secret-value"
	const querySecret = "provider-password-should-not-be-logged"
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/layouts/"+layoutID+"?token="+querySecret, nil)
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}
	output := logs.String()
	for _, secret := range []string{layoutID, querySecret} {
		if strings.Contains(output, secret) {
			t.Fatalf("access log contains URL value %q: %s", secret, output)
		}
	}
	for _, expected := range []string{`"route":"/api/v1/layouts/{id}"`, `"method":"GET"`, `"status":204`} {
		if !strings.Contains(output, expected) {
			t.Fatalf("access log missing %q: %s", expected, output)
		}
	}
}

func TestRequestRoutePatternFallsBackForUnmatchedRequests(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/missing", nil)
	if got := requestRoutePattern(request); got != "unmatched" {
		t.Fatalf("route = %q, want %q", got, "unmatched")
	}
}
