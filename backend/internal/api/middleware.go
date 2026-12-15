package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/streamforge/backend/internal/auth"
)

type ctxKey string

const claimsCtxKey ctxKey = "auth_claims"

func authMiddleware(authSvc *auth.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := r.Header.Get("Authorization")
			token := ""
			if strings.HasPrefix(raw, "Bearer ") {
				token = strings.TrimSpace(strings.TrimPrefix(raw, "Bearer "))
			} else if qTok := strings.TrimSpace(r.URL.Query().Get("token")); qTok != "" {
				// Allow token query parameter on file download endpoints (e.g., direct browser download).
				token = qTok
			}
			if token == "" {
				writeError(w, http.StatusUnauthorized, "unauthorized", "missing bearer token")
				return
			}

			claims, err := authSvc.ParseToken(token)
			if err != nil {
				writeError(w, http.StatusUnauthorized, "invalid_token", "invalid or expired token")
				return
			}

			ctx := context.WithValue(r.Context(), claimsCtxKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func claimsFromContext(ctx context.Context) *auth.Claims {
	c, _ := ctx.Value(claimsCtxKey).(*auth.Claims)
	return c
}

func requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims := claimsFromContext(r.Context())
		if claims == nil || claims.Role != "admin" {
			writeError(w, http.StatusForbidden, "forbidden", "admin role required")
			return
		}
		next.ServeHTTP(w, r)
	})
}
