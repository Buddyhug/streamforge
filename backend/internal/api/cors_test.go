package api

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestConfiguredCORSOriginsDefaultsToLocalDevelopment(t *testing.T) {
	got := configuredCORSOrigins("")
	want := []string{"http://localhost:3000", "http://127.0.0.1:3000"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected default origins: got %v want %v", got, want)
	}
}

func TestConfiguredCORSOriginsValidatesAndNormalizesConfiguredValues(t *testing.T) {
	got := configuredCORSOrigins(" https://studio.example.com/ , ftp://bad.example, https://studio.example.com/path, * ")
	want := []string{"https://studio.example.com", "*"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected configured origins: got %v want %v", got, want)
	}

	got = configuredCORSOrigins("ftp://bad.example,not-an-origin")
	want = []string{"http://localhost:3000", "http://127.0.0.1:3000"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected safe fallback for invalid origins: got %v want %v", got, want)
	}
}

func TestCORSPolicyAllowsConfiguredPreflightOnly(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://studio.example.com")
	router := (&Server{}).Router()

	allowed := httptest.NewRecorder()
	allowedReq := httptest.NewRequest(http.MethodOptions, "/api/v1/auth/login", nil)
	allowedReq.Header.Set("Origin", "https://studio.example.com")
	allowedReq.Header.Set("Access-Control-Request-Method", http.MethodPost)
	router.ServeHTTP(allowed, allowedReq)
	if allowed.Code != http.StatusOK || allowed.Header().Get("Access-Control-Allow-Origin") != "https://studio.example.com" {
		t.Fatalf("expected configured origin preflight to be allowed, got %d headers=%v", allowed.Code, allowed.Header())
	}

	blocked := httptest.NewRecorder()
	blockedReq := httptest.NewRequest(http.MethodOptions, "/api/v1/auth/login", nil)
	blockedReq.Header.Set("Origin", "https://evil.example.com")
	blockedReq.Header.Set("Access-Control-Request-Method", http.MethodPost)
	router.ServeHTTP(blocked, blockedReq)
	if blocked.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("expected unconfigured origin to have no CORS permission, got %q", blocked.Header().Get("Access-Control-Allow-Origin"))
	}
}
