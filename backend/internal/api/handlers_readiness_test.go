package api

import (
	"net/http"
	"testing"
)

func TestReadinessSummary(t *testing.T) {
	tests := []struct {
		name            string
		databaseOK      bool
		redisConfigured bool
		redisOK         bool
		wantStatus      string
		wantStatusCode  int
	}{
		{name: "all dependencies ready", databaseOK: true, redisConfigured: true, redisOK: true, wantStatus: "ready", wantStatusCode: http.StatusOK},
		{name: "database unavailable", databaseOK: false, redisConfigured: true, redisOK: true, wantStatus: "not_ready", wantStatusCode: http.StatusServiceUnavailable},
		{name: "redis unavailable", databaseOK: true, redisConfigured: true, redisOK: false, wantStatus: "not_ready", wantStatusCode: http.StatusServiceUnavailable},
		{name: "redis not configured", databaseOK: true, redisConfigured: false, redisOK: false, wantStatus: "not_ready", wantStatusCode: http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, statusCode := readinessSummary(tt.databaseOK, tt.redisConfigured, tt.redisOK)
			if status != tt.wantStatus || statusCode != tt.wantStatusCode {
				t.Fatalf("readinessSummary() = (%q, %d), want (%q, %d)", status, statusCode, tt.wantStatus, tt.wantStatusCode)
			}
		})
	}
}
