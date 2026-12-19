package api

import (
	"net/http"
	"time"
)

func readinessSummary(databaseOK, redisConfigured, redisOK bool) (string, int) {
	if databaseOK && redisConfigured && redisOK {
		return "ready", http.StatusOK
	}
	return "not_ready", http.StatusServiceUnavailable
}

func (s *Server) handleReadiness(w http.ResponseWriter, r *http.Request) {
	databaseOK := s.pool.Ping(r.Context()) == nil
	redisConfigured := s.redisClient != nil
	redisOK := redisConfigured && s.redisClient.Ping(r.Context()).Err() == nil
	status, statusCode := readinessSummary(databaseOK, redisConfigured, redisOK)

	writeJSON(w, statusCode, map[string]any{
		"status": status,
		"dependencies": map[string]string{
			"database": dependencyStatus(databaseOK),
			"redis":    redisDependencyStatus(redisConfigured, redisOK),
		},
		"time": time.Now().UTC(),
	})
}

func dependencyStatus(healthy bool) string {
	if healthy {
		return "ok"
	}
	return "unavailable"
}

func redisDependencyStatus(configured, healthy bool) string {
	if !configured {
		return "not_configured"
	}
	return dependencyStatus(healthy)
}
