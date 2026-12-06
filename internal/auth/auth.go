// Package auth resolves the calling principal and implements the browser login
// flow for OIDC.
package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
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

// Authenticator authenticates requests and owns the optional login routes.
type Authenticator interface {
	Middleware(next http.Handler) http.Handler
	Login(w http.ResponseWriter, r *http.Request)
	Callback(w http.ResponseWriter, r *http.Request)
	Logout(w http.ResponseWriter, r *http.Request)
}

// New builds the configured authenticator.
func New(ctx context.Context, cfg config.Config, log *slog.Logger) (Authenticator, error) {
	if log == nil {
		log = slog.Default()
	}
	var (
		authenticator Authenticator
		err           error
	)
	switch cfg.AuthMode {
	case "dev":
		authenticator = devAuth{}
	case "token":
		authenticator = &tokenAuth{token: cfg.Token}
	case "oidc":
		authenticator, err = newOIDC(ctx, cfg, log)
	default:
		return nil, errUnsupported(cfg.AuthMode)
	}
	if err != nil {
		return nil, err
	}
	if token := strings.TrimSpace(cfg.APIToken); token != "" {
		return &apiTokenAuth{token: token, next: authenticator}, nil
	}
	return authenticator, nil
}

// --- dev ---

type devAuth struct{}

func (devAuth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bypassPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		id := clean(r.Header.Get("X-Kestrel-Principal"))
		if id == "" {
			id = "dev"
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, Principal{ID: id})))
	})
}

func (devAuth) Login(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/", http.StatusFound)
}

func (devAuth) Callback(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/", http.StatusFound)
}

func (devAuth) Logout(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/", http.StatusFound)
}

// --- static token ---

type tokenAuth struct {
	token string
}

func (a *tokenAuth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bypassPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(a.token)) != 1 {
			unauthorized(w, "invalid or missing bearer token")
			return
		}
		id := clean(r.Header.Get("X-Kestrel-Principal"))
		if id == "" {
			id = "api"
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, Principal{ID: id})))
	})
}

func (a *tokenAuth) Login(w http.ResponseWriter, r *http.Request) {
	unauthorized(w, "browser login is not enabled in token mode")
}

func (a *tokenAuth) Callback(w http.ResponseWriter, r *http.Request) {
	http.NotFound(w, r)
}

func (a *tokenAuth) Logout(w http.ResponseWriter, r *http.Request) {
	http.NotFound(w, r)
}

// --- static API token (machine clients) ---

// apiTokenAuth accepts a long-lived bearer token for service-to-service
// callers while delegating every other request to the configured interactive
// authenticator. This lets a deployment run OIDC for humans and a static token
// for agents or Doctor Sentinel at the same time.
type apiTokenAuth struct {
	token string
	next  Authenticator
}

func (a *apiTokenAuth) Middleware(next http.Handler) http.Handler {
	inner := a.next.Middleware(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bypassPath(r.URL.Path) {
			inner.ServeHTTP(w, r)
			return
		}
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		if token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(a.token)) == 1 {
			id := clean(r.Header.Get("X-Kestrel-Principal"))
			if id == "" {
				id = "api"
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, Principal{ID: id})))
			return
		}
		inner.ServeHTTP(w, r)
	})
}

func (a *apiTokenAuth) Login(w http.ResponseWriter, r *http.Request) {
	a.next.Login(w, r)
}

func (a *apiTokenAuth) Callback(w http.ResponseWriter, r *http.Request) {
	a.next.Callback(w, r)
}

func (a *apiTokenAuth) Logout(w http.ResponseWriter, r *http.Request) {
	a.next.Logout(w, r)
}

// --- shared helpers ---

func bypassPath(path string) bool {
	switch path {
	case "/healthz", "/auth/login", "/auth/callback", "/auth/logout", "/favicon.ico":
		return true
	}
	return false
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

func errUnsupported(mode string) error {
	return &unsupportedError{mode: mode}
}

type unsupportedError struct{ mode string }

func (e *unsupportedError) Error() string { return "auth: unsupported mode " + e.mode }
