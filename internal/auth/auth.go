// Package auth resolves the calling principal. v1 supports a development
// header mode and a static bearer token. OIDC is the next adapter.
package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/radryc/kestrel/internal/config"
)

type ctxKey struct{}

// Principal is the authenticated identity used for attribution and inbox
// queries.
type Principal struct {
	ID string
}

// From returns the principal stored by Middleware.
func From(ctx context.Context) Principal {
	p, _ := ctx.Value(ctxKey{}).(Principal)
	return p
}

// WithPrincipal is used by tests.
func WithPrincipal(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKey{}, Principal{ID: id})
}

// Middleware authenticates every request except /healthz.
func Middleware(cfg config.Config, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}

		switch cfg.AuthMode {
		case "dev":
			id := clean(r.Header.Get("X-Kestrel-Principal"))
			if id == "" {
				id = "dev"
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, Principal{ID: id})))
		case "token":
			header := strings.TrimSpace(r.Header.Get("Authorization"))
			token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
			if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(cfg.Token)) != 1 {
				unauthorized(w, "invalid or missing bearer token")
				return
			}
			id := clean(r.Header.Get("X-Kestrel-Principal"))
			if id == "" {
				id = "api"
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, Principal{ID: id})))
		default:
			unauthorized(w, "unsupported auth mode")
		}
	})
}

func clean(id string) string {
	id = strings.TrimSpace(id)
	if len(id) > 128 {
		id = id[:128]
	}
	return id
}

func unauthorized(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"code": "unauthorized", "message": message},
	})
}
