package config

import (
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config holds all runtime configuration loaded from environment variables.
type Config struct {
	AppEnv              string
	Port                string
	PublicBaseURL       string
	DatabaseURL         string
	RedisURL            string
	JWTSecret           []byte
	MasterEncryptionKey []byte
	AdminUsername       string
	AdminPassword       string
	ExportsDir          string
	LogosDir            string

	// Optional Cloud Sync OAuth2 credentials & Sports Data API
	DropboxClientID     string
	DropboxClientSecret string
	DropboxRedirectURI  string
	GoogleClientID      string
	GoogleClientSecret  string
	GoogleRedirectURI   string
	TheSportsDBAPIKey   string
	EPGSyncIntervalMins int
	AEDSyncIntervalMins int

	// Optional AI EPG defaults (can also be configured live in the Web UI)
	AIProvider string
	AIModel    string
	AIBaseURL  string
	AIAPIKey   string

	// Trusted reverse-proxy networks allowed to provide X-Forwarded-For/X-Real-IP.
	TrustedProxyCIDRs []string
}

// Load reads and validates configuration from environment variables.
func Load() (*Config, error) {
	cfg := &Config{
		AppEnv:              getEnv("APP_ENV", "development"),
		Port:                getEnv("API_PORT", "8080"),
		PublicBaseURL:       strings.TrimRight(getEnv("PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		RedisURL:            getEnv("REDIS_URL", "redis://redis:6379/0"),
		AdminUsername:       getEnv("ADMIN_USERNAME", "admin"),
		AdminPassword:       os.Getenv("ADMIN_PASSWORD"),
		ExportsDir:          getEnv("EXPORTS_DIR", "/app/data/exports"),
		LogosDir:            getEnv("LOGOS_DIR", "/app/data/logos"),
		DropboxClientID:     strings.TrimSpace(os.Getenv("DROPBOX_CLIENT_ID")),
		DropboxClientSecret: strings.TrimSpace(os.Getenv("DROPBOX_CLIENT_SECRET")),
		DropboxRedirectURI:  getEnv("DROPBOX_REDIRECT_URI", "http://localhost:8080/api/v1/cloud/oauth/dropbox/callback"),
		GoogleClientID:      strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")),
		GoogleClientSecret:  strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET")),
		GoogleRedirectURI:   getEnv("GOOGLE_REDIRECT_URI", "http://localhost:8080/api/v1/cloud/oauth/google_drive/callback"),
		TheSportsDBAPIKey:   getEnv("THESPORTSDB_API_KEY", "3"),
		EPGSyncIntervalMins: getEnvInt("EPG_SYNC_INTERVAL_MINS", 720),
		AEDSyncIntervalMins: getEnvInt("AED_SYNC_INTERVAL_MINS", 180),
		AIProvider:          getEnv("AI_PROVIDER", "gemini"),
		AIModel:             getEnv("AI_MODEL", "gemini-2.5-flash"),
		AIBaseURL:           strings.TrimSpace(os.Getenv("AI_BASE_URL")),
		AIAPIKey:            firstNonEmptyEnv("AI_API_KEY", "GEMINI_API_KEY", "OPENAI_API_KEY"),
		TrustedProxyCIDRs:   getCSVEnv("TRUSTED_PROXY_CIDRS", []string{"127.0.0.1/32", "::1/128", "172.16.0.0/12"}),
	}

	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	if len(jwtSecret) < 32 {
		return nil, fmt.Errorf("JWT_SECRET must be at least 32 characters")
	}
	cfg.JWTSecret = []byte(jwtSecret)

	encKeyHex := strings.TrimSpace(os.Getenv("MASTER_ENCRYPTION_KEY"))
	encKey, err := hex.DecodeString(encKeyHex)
	if err != nil || len(encKey) != 32 {
		return nil, fmt.Errorf("MASTER_ENCRYPTION_KEY must be a 64-character hex string (32 bytes)")
	}
	cfg.MasterEncryptionKey = encKey

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return n
		}
	}
	return fallback
}

func firstNonEmptyEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func getCSVEnv(key string, fallback []string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return append([]string(nil), fallback...)
	}
	parts := strings.Split(raw, ",")
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" {
			values = append(values, value)
		}
	}
	if len(values) == 0 {
		return append([]string(nil), fallback...)
	}
	return values
}
