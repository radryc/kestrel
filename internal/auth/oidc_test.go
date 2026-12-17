package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"

	"github.com/radryc/kestrel/internal/config"
)

func TestOIDCLoginCallbackAndSession(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{
		Key:       &key.PublicKey,
		KeyID:     "test-key",
		Algorithm: "RS256",
		Use:       "sig",
	}}}
	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "test-key"}},
		(&jose.SignerOptions{}).WithType("JWT"),
	)
	if err != nil {
		t.Fatal(err)
	}

	var srv *httptest.Server
	var tokenNonce string
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeTestJSON(w, map[string]any{
			"issuer":                                srv.URL,
			"authorization_endpoint":                srv.URL + "/authorize",
			"token_endpoint":                        srv.URL + "/token",
			"jwks_uri":                              srv.URL + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) { writeTestJSON(w, jwks) })
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		claims := map[string]any{
			"iss":                srv.URL,
			"aud":                "kestrel",
			"sub":                "akadmin",
			"email":              "admin@example.com",
			"email_verified":     true,
			"preferred_username": "akadmin",
			"nonce":              tokenNonce,
			"iat":                time.Now().Unix(),
			"exp":                time.Now().Add(time.Hour).Unix(),
		}
		payload, _ := json.Marshal(claims)
		jws, err := signer.Sign(payload)
		if err != nil {
			t.Errorf("sign: %v", err)
			return
		}
		raw, _ := jws.CompactSerialize()
		writeTestJSON(w, map[string]any{
			"access_token": "access",
			"token_type":   "Bearer",
			"expires_in":   3600,
			"id_token":     raw,
		})
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := newOIDC(context.Background(), config.Config{
		AuthMode:         "oidc",
		OIDCIssuer:       srv.URL,
		OIDCClientID:     "kestrel",
		OIDCClientSecret: "secret",
		OIDCRedirectURL:  "http://localhost:8083/auth/callback",
		OIDCAuthURL:      srv.URL + "/authorize",
		OIDCTokenURL:     srv.URL + "/token",
		OIDCScopes:       "openid email profile",
		SessionTTL:       time.Hour,
	}, log)
	if err != nil {
		t.Fatalf("new oidc: %v", err)
	}

	// Login redirects to the authorize endpoint with state and nonce.
	rec := httptest.NewRecorder()
	a.Login(rec, httptest.NewRequest(http.MethodGet, "/auth/login?return_to=%2Fboard", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("login status = %d", rec.Code)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	state := loc.Query().Get("state")
	tokenNonce = loc.Query().Get("nonce")
	if state == "" || tokenNonce == "" {
		t.Fatalf("missing state/nonce: %s", loc)
	}
	if !strings.HasPrefix(loc.Path, "/authorize") {
		t.Fatalf("authorize path = %q", loc.Path)
	}
	var stateCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == oidcStateCookie {
			stateCookie = c
		}
	}
	if stateCookie == nil || stateCookie.Value != state {
		t.Fatalf("state binding cookie = %+v", stateCookie)
	}

	// Callback exchanges the code and establishes a session.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/auth/callback?code=good&state="+url.QueryEscape(state), nil)
	req.AddCookie(stateCookie)
	a.Callback(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("callback status = %d: %s", rec.Code, rec.Body)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("no session cookie")
	}
	var session *http.Cookie
	for _, c := range cookies {
		if c.Name == sessionCookie {
			session = c
		}
	}
	if session == nil {
		t.Fatalf("cookies = %+v", cookies)
	}

	// The session authenticates a protected handler.
	protected := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(From(r.Context()).ID))
	}))
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.AddCookie(session)
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "admin@example.com" {
		t.Fatalf("protected = %d %q", rec.Code, rec.Body.String())
	}

	// Browser requests without a session are redirected to login.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept", "text/html")
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/auth/login") {
		t.Fatalf("redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// API requests without a session get JSON 401.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Header.Set("Accept", "application/json")
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("api unauthorized = %d", rec.Code)
	}
}

func TestOIDCRejectsForeignIdentityWhenAllowlisted(t *testing.T) {
	// The allowlist is checked against claims before a session is created.
	a := &oidcAuth{allowed: map[string]struct{}{"admin@example.com": {}}}
	if !a.isAllowed(oidcClaims{Email: "Admin@Example.com"}, "admin@example.com") {
		t.Fatal("expected allowlisted email")
	}
	if a.isAllowed(oidcClaims{Email: "someone@example.com"}, "someone@example.com") {
		t.Fatal("expected foreign email to be rejected")
	}
}

func writeTestJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
