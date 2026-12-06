package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/radryc/kestrel/internal/config"
)

const sessionCookie = "kestrel_session"

type oidcAuth struct {
	oauth      *oauth2.Config
	verifier   *oidc.IDTokenVerifier
	sessions   *sessionStore
	states     *stateStore
	allowed    map[string]struct{}
	log        *slog.Logger
	cookieName string
	secure     bool
	ttl        time.Duration
}

type oidcClaims struct {
	Subject           string   `json:"sub"`
	Email             string   `json:"email"`
	EmailVerified     bool     `json:"email_verified"`
	PreferredUsername string   `json:"preferred_username"`
	Name              string   `json:"name"`
	Groups            []string `json:"groups"`
}

func newOIDC(ctx context.Context, cfg config.Config, log *slog.Logger) (*oidcAuth, error) {
	provider, err := oidc.NewProvider(ctx, cfg.OIDCIssuer)
	if err != nil {
		return nil, fmt.Errorf("oidc discovery %s: %w", cfg.OIDCIssuer, err)
	}

	endpoint := provider.Endpoint()
	if cfg.OIDCAuthURL != "" {
		endpoint.AuthURL = cfg.OIDCAuthURL
	}
	if cfg.OIDCTokenURL != "" {
		endpoint.TokenURL = cfg.OIDCTokenURL
	}

	scopes := strings.Fields(cfg.OIDCScopes)
	if len(scopes) == 0 {
		scopes = []string{oidc.ScopeOpenID, "email", "profile"}
	}
	if !contains(scopes, oidc.ScopeOpenID) {
		scopes = append([]string{oidc.ScopeOpenID}, scopes...)
	}

	allowed := make(map[string]struct{}, len(cfg.OIDCAllowEmails))
	for _, email := range cfg.OIDCAllowEmails {
		allowed[strings.ToLower(strings.TrimSpace(email))] = struct{}{}
	}

	return &oidcAuth{
		oauth: &oauth2.Config{
			ClientID:     cfg.OIDCClientID,
			ClientSecret: cfg.OIDCClientSecret,
			RedirectURL:  cfg.OIDCRedirectURL,
			Endpoint:     endpoint,
			Scopes:       scopes,
		},
		verifier:   provider.Verifier(&oidc.Config{ClientID: cfg.OIDCClientID}),
		sessions:   newSessionStore(),
		states:     newStateStore(),
		allowed:    allowed,
		log:        log,
		cookieName: sessionCookie,
		secure:     cfg.CookieSecure,
		ttl:        cfg.SessionTTL,
	}, nil
}

func (a *oidcAuth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bypassPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		if header := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(header, "Bearer ") {
			raw := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
			principal, err := a.verifyToken(r.Context(), raw)
			if err != nil {
				unauthorized(w, "invalid or expired bearer token")
				return
			}
			next.ServeHTTP(w, withPrincipal(r, principal))
			return
		}

		if cookie, err := r.Cookie(a.cookieName); err == nil {
			if principal, ok := a.sessions.get(cookie.Value); ok {
				next.ServeHTTP(w, withPrincipal(r, principal))
				return
			}
		}

		if r.Method == http.MethodGet && (strings.Contains(r.Header.Get("Accept"), "text/html") || r.URL.Path == "/") {
			target := "/auth/login?return_to=" + url.QueryEscape(r.URL.RequestURI())
			http.Redirect(w, r, target, http.StatusFound)
			return
		}

		unauthorized(w, "sign-in required")
	})
}

func (a *oidcAuth) Login(w http.ResponseWriter, r *http.Request) {
	state := randToken(16)
	nonce := randToken(16)
	a.states.put(state, loginState{
		Nonce:    nonce,
		ReturnTo: sanitizeReturnTo(r.URL.Query().Get("return_to")),
		Expires:  time.Now().Add(10 * time.Minute),
	})
	http.Redirect(w, r, a.oauth.AuthCodeURL(state, oidc.Nonce(nonce)), http.StatusFound)
}

func (a *oidcAuth) Callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if msg := strings.TrimSpace(q.Get("error")); msg != "" {
		a.log.Warn("oidc callback error", "error", msg, "description", q.Get("error_description"))
		http.Error(w, "sign-in failed: "+msg, http.StatusBadRequest)
		return
	}

	state, ok := a.states.take(q.Get("state"))
	if !ok {
		http.Error(w, "sign-in failed: invalid or expired state", http.StatusBadRequest)
		return
	}
	code := strings.TrimSpace(q.Get("code"))
	if code == "" {
		http.Error(w, "sign-in failed: missing code", http.StatusBadRequest)
		return
	}

	token, err := a.oauth.Exchange(r.Context(), code)
	if err != nil {
		a.log.Warn("oidc code exchange failed", "error", err)
		http.Error(w, "sign-in failed: token exchange", http.StatusBadGateway)
		return
	}
	rawIDToken, _ := token.Extra("id_token").(string)
	if strings.TrimSpace(rawIDToken) == "" {
		http.Error(w, "sign-in failed: missing id_token", http.StatusBadGateway)
		return
	}

	idToken, err := a.verifier.Verify(r.Context(), rawIDToken)
	if err != nil {
		a.log.Warn("oidc id_token verification failed", "error", err)
		http.Error(w, "sign-in failed: invalid id_token", http.StatusUnauthorized)
		return
	}
	if idToken.Nonce != state.Nonce {
		http.Error(w, "sign-in failed: nonce mismatch", http.StatusUnauthorized)
		return
	}

	var claims oidcClaims
	if err := idToken.Claims(&claims); err != nil {
		http.Error(w, "sign-in failed: claims", http.StatusBadGateway)
		return
	}
	principal := principalFromClaims(claims)
	if principal == "" {
		http.Error(w, "sign-in failed: no identity in token", http.StatusUnauthorized)
		return
	}
	if !a.isAllowed(claims, principal) {
		a.log.Warn("oidc identity not allowed", "principal", principal, "email", claims.Email)
		http.Error(w, "sign-in failed: identity is not allowed", http.StatusForbidden)
		return
	}

	sid, err := a.sessions.create(principal, a.ttl)
	if err != nil {
		http.Error(w, "sign-in failed: session", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     a.cookieName,
		Value:    sid,
		Path:     "/",
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(a.ttl.Seconds()),
	})
	a.log.Info("user signed in", "principal", principal)
	http.Redirect(w, r, state.ReturnTo, http.StatusFound)
}

func (a *oidcAuth) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(a.cookieName); err == nil {
		a.sessions.delete(cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     a.cookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	http.Redirect(w, r, "/", http.StatusFound)
}

func (a *oidcAuth) verifyToken(ctx context.Context, raw string) (string, error) {
	idToken, err := a.verifier.Verify(ctx, raw)
	if err != nil {
		return "", err
	}
	var claims oidcClaims
	if err := idToken.Claims(&claims); err != nil {
		return "", err
	}
	principal := principalFromClaims(claims)
	if principal == "" {
		return "", errors.New("no identity in token")
	}
	if !a.isAllowed(claims, principal) {
		return "", errors.New("identity is not allowed")
	}
	return principal, nil
}

func (a *oidcAuth) isAllowed(claims oidcClaims, principal string) bool {
	if len(a.allowed) == 0 {
		return true
	}
	for _, candidate := range []string{claims.Email, claims.PreferredUsername, claims.Subject, principal} {
		if _, ok := a.allowed[strings.ToLower(strings.TrimSpace(candidate))]; ok {
			return true
		}
	}
	return false
}

func principalFromClaims(claims oidcClaims) string {
	switch {
	case strings.TrimSpace(claims.Email) != "":
		return strings.ToLower(strings.TrimSpace(claims.Email))
	case strings.TrimSpace(claims.PreferredUsername) != "":
		return strings.TrimSpace(claims.PreferredUsername)
	default:
		return strings.TrimSpace(claims.Subject)
	}
}

func withPrincipal(r *http.Request, id string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), ctxKey{}, Principal{ID: id}))
}

func sanitizeReturnTo(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "/"
	}
	return raw
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func randToken(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

// --- sessions ---

type sessionEntry struct {
	principal string
	expires   time.Time
}

type sessionStore struct {
	mu sync.Mutex
	m  map[string]sessionEntry
}

func newSessionStore() *sessionStore { return &sessionStore{m: make(map[string]sessionEntry)} }

func (s *sessionStore) create(principal string, ttl time.Duration) (string, error) {
	id := randToken(32)
	if id == "" {
		return "", errors.New("cannot generate session id")
	}
	s.mu.Lock()
	s.m[id] = sessionEntry{principal: principal, expires: time.Now().Add(ttl)}
	s.mu.Unlock()
	return id, nil
}

func (s *sessionStore) get(id string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.m[id]
	if !ok {
		return "", false
	}
	if time.Now().After(entry.expires) {
		delete(s.m, id)
		return "", false
	}
	return entry.principal, true
}

func (s *sessionStore) delete(id string) {
	s.mu.Lock()
	delete(s.m, id)
	s.mu.Unlock()
}

// --- login state ---

type loginState struct {
	Nonce    string
	ReturnTo string
	Expires  time.Time
}

type stateStore struct {
	mu sync.Mutex
	m  map[string]loginState
}

func newStateStore() *stateStore { return &stateStore{m: make(map[string]loginState)} }

func (s *stateStore) put(state string, value loginState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for key, existing := range s.m {
		if now.After(existing.Expires) {
			delete(s.m, key)
		}
	}
	s.m[state] = value
}

func (s *stateStore) take(state string) (loginState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.m[state]
	if !ok {
		return loginState{}, false
	}
	delete(s.m, state)
	if time.Now().After(value.Expires) {
		return loginState{}, false
	}
	return value, true
}
