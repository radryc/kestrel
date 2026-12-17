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
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"

	"github.com/radryc/kestrel/internal/config"
)

type fakeProvider struct {
	srv        *httptest.Server
	signer     jose.Signer
	nonce      string
	tokenReply func() (map[string]any, int)
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{
		Key: &key.PublicKey, KeyID: "test-key", Algorithm: "RS256", Use: "sig",
	}}}
	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "test-key"}},
		(&jose.SignerOptions{}).WithType("JWT"),
	)
	if err != nil {
		t.Fatal(err)
	}
	fp := &fakeProvider{signer: signer}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeTestJSON(w, map[string]any{
			"issuer":                                fp.srv.URL,
			"authorization_endpoint":                fp.srv.URL + "/authorize",
			"token_endpoint":                        fp.srv.URL + "/token",
			"jwks_uri":                              fp.srv.URL + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) { writeTestJSON(w, jwks) })
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		reply, status := fp.tokenReply()
		if status == 0 {
			status = http.StatusOK
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(reply)
	})
	fp.srv = httptest.NewServer(mux)
	t.Cleanup(fp.srv.Close)
	fp.tokenReply = func() (map[string]any, int) {
		return map[string]any{
			"access_token": "access",
			"token_type":   "Bearer",
			"id_token":     fp.sign(map[string]any{}),
		}, http.StatusOK
	}
	return fp
}

func (f *fakeProvider) sign(overrides map[string]any) string {
	claims := map[string]any{
		"iss":                f.srv.URL,
		"aud":                "kestrel",
		"sub":                "akadmin",
		"email":              "admin@example.com",
		"preferred_username": "akadmin",
		"nonce":              f.nonce,
		"iat":                time.Now().Unix(),
		"exp":                time.Now().Add(time.Hour).Unix(),
	}
	for key, value := range overrides {
		claims[key] = value
	}
	payload, _ := json.Marshal(claims)
	jws, err := f.signer.Sign(payload)
	if err != nil {
		panic(err)
	}
	raw, _ := jws.CompactSerialize()
	return raw
}

func (f *fakeProvider) config() config.Config {
	return config.Config{
		AuthMode:         "oidc",
		OIDCIssuer:       f.srv.URL,
		OIDCClientID:     "kestrel",
		OIDCClientSecret: "secret",
		OIDCRedirectURL:  "http://localhost:8083/auth/callback",
		OIDCAuthURL:      f.srv.URL + "/authorize",
		OIDCTokenURL:     f.srv.URL + "/token",
		OIDCScopes:       "openid email profile",
		SessionTTL:       time.Hour,
	}
}

func (f *fakeProvider) auth(t *testing.T) *oidcAuth {
	t.Helper()
	a, err := newOIDC(context.Background(), f.config(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("new oidc: %v", err)
	}
	return a
}

func (f *fakeProvider) login(t *testing.T, a *oidcAuth) (state, nonce string, cookie *http.Cookie) {
	t.Helper()
	rec := httptest.NewRecorder()
	a.Login(rec, httptest.NewRequest(http.MethodGet, "/auth/login?return_to=%2F", nil))
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == oidcStateCookie {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("login did not set state binding cookie")
	}
	f.nonce = loc.Query().Get("nonce")
	return loc.Query().Get("state"), f.nonce, cookie
}

func callbackRequest(state, code string, cookies ...*http.Cookie) *http.Request {
	target := "/auth/callback?state=" + url.QueryEscape(state)
	if code != "" {
		target += "&code=" + url.QueryEscape(code)
	}
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for _, cookie := range cookies {
		if cookie != nil {
			req.AddCookie(cookie)
		}
	}
	return req
}

func TestOIDCLogoutAndBearer(t *testing.T) {
	fp := newFakeProvider(t)
	a := fp.auth(t)
	state, _, stateCookie := fp.login(t, a)

	rec := httptest.NewRecorder()
	a.Callback(rec, callbackRequest(state, "good", stateCookie))
	if rec.Code != http.StatusFound {
		t.Fatalf("callback = %d: %s", rec.Code, rec.Body)
	}
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("no session cookie")
	}

	protected := a.Middleware(principalHandler())
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
	req.AddCookie(cookie)
	protected.ServeHTTP(rec, req)
	if rec.Body.String() != "admin@example.com" {
		t.Fatalf("session principal = %q", rec.Body.String())
	}

	// Logout clears the session; the old cookie no longer authenticates.
	rec = httptest.NewRecorder()
	a.Logout(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("logout = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("after logout = %d", rec.Code)
	}

	// Bearer ID token works without a session.
	raw := fp.sign(map[string]any{})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	protected.ServeHTTP(rec, req)
	if rec.Body.String() != "admin@example.com" {
		t.Fatalf("bearer principal = %q", rec.Body.String())
	}

	// Invalid bearer token is rejected.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
	req.Header.Set("Authorization", "Bearer garbage")
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad bearer = %d", rec.Code)
	}

	if p, err := a.verifyToken(context.Background(), raw); err != nil || p != "admin@example.com" {
		t.Fatalf("verifyToken = %q, %v", p, err)
	}
	if _, err := a.verifyToken(context.Background(), "garbage"); err == nil {
		t.Fatal("bad token should fail")
	}
}

func TestOIDCCallbackErrorPaths(t *testing.T) {
	fp := newFakeProvider(t)
	a := fp.auth(t)

	rec := httptest.NewRecorder()
	a.Callback(rec, httptest.NewRequest(http.MethodGet, "/auth/callback?error=access_denied", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("error query = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	a.Callback(rec, httptest.NewRequest(http.MethodGet, "/auth/callback?state=nope&code=x", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad state = %d", rec.Code)
	}

	state, _, stateCookie := fp.login(t, a)
	rec = httptest.NewRecorder()
	a.Callback(rec, callbackRequest(state, "", stateCookie))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing code = %d", rec.Code)
	}

	// Exchange failure.
	state, _, stateCookie = fp.login(t, a)
	fp.tokenReply = func() (map[string]any, int) { return map[string]any{"error": "boom"}, http.StatusBadGateway }
	rec = httptest.NewRecorder()
	a.Callback(rec, callbackRequest(state, "bad", stateCookie))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("exchange failure = %d", rec.Code)
	}

	// Missing id_token.
	state, _, stateCookie = fp.login(t, a)
	fp.tokenReply = func() (map[string]any, int) { return map[string]any{"access_token": "x"}, http.StatusOK }
	rec = httptest.NewRecorder()
	a.Callback(rec, callbackRequest(state, "x", stateCookie))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("missing id token = %d", rec.Code)
	}

	// Invalid id_token.
	state, _, stateCookie = fp.login(t, a)
	fp.tokenReply = func() (map[string]any, int) {
		return map[string]any{"access_token": "x", "token_type": "Bearer", "id_token": "garbage"}, http.StatusOK
	}
	rec = httptest.NewRecorder()
	a.Callback(rec, callbackRequest(state, "x", stateCookie))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad id token = %d", rec.Code)
	}

	// Nonce mismatch.
	state, _, stateCookie = fp.login(t, a)
	fp.tokenReply = func() (map[string]any, int) {
		return map[string]any{"access_token": "x", "token_type": "Bearer", "id_token": fp.sign(map[string]any{"nonce": "wrong"})}, http.StatusOK
	}
	rec = httptest.NewRecorder()
	a.Callback(rec, callbackRequest(state, "x", stateCookie))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("nonce mismatch = %d", rec.Code)
	}

	// Identity not allowed.
	state, _, stateCookie = fp.login(t, a)
	a.allowed = map[string]struct{}{"other@example.com": {}}
	fp.tokenReply = func() (map[string]any, int) {
		return map[string]any{"access_token": "x", "token_type": "Bearer", "id_token": fp.sign(map[string]any{})}, http.StatusOK
	}
	rec = httptest.NewRecorder()
	a.Callback(rec, callbackRequest(state, "x", stateCookie))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("not allowed = %d", rec.Code)
	}
}

func TestOIDCCallbackRequiresStateBindingCookie(t *testing.T) {
	fp := newFakeProvider(t)
	a := fp.auth(t)
	state, _, stateCookie := fp.login(t, a)
	if stateCookie.Path != "/auth" || !stateCookie.HttpOnly || stateCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("state cookie attributes = %+v", stateCookie)
	}
	if stateCookie.MaxAge <= 0 || stateCookie.MaxAge > 600 {
		t.Fatalf("state cookie max age = %d", stateCookie.MaxAge)
	}

	// A callback without the browser binding cookie is rejected.
	rec := httptest.NewRecorder()
	a.Callback(rec, callbackRequest(state, "good"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing binding cookie = %d: %s", rec.Code, rec.Body)
	}
	if hasCookie(rec.Result().Cookies(), sessionCookie) {
		t.Fatal("session cookie set without binding cookie")
	}

	// A callback with a different binding cookie is rejected.
	wrong := &http.Cookie{Name: oidcStateCookie, Value: "wrong"}
	rec = httptest.NewRecorder()
	a.Callback(rec, callbackRequest(state, "good", wrong))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong binding cookie = %d: %s", rec.Code, rec.Body)
	}
	if hasCookie(rec.Result().Cookies(), sessionCookie) {
		t.Fatal("session cookie set with wrong binding cookie")
	}

	// The matching binding cookie succeeds and the binding cookie is cleared.
	rec = httptest.NewRecorder()
	a.Callback(rec, callbackRequest(state, "good", stateCookie))
	if rec.Code != http.StatusFound {
		t.Fatalf("matching binding cookie = %d: %s", rec.Code, rec.Body)
	}
	cookies := rec.Result().Cookies()
	if !hasCookie(cookies, sessionCookie) {
		t.Fatal("matching binding cookie did not establish session")
	}
	var cleared *http.Cookie
	for _, c := range cookies {
		if c.Name == oidcStateCookie {
			cleared = c
		}
	}
	if cleared == nil || cleared.MaxAge >= 0 || cleared.Path != "/auth" {
		t.Fatalf("state cookie not cleared: %+v", cleared)
	}
}

func hasCookie(cookies []*http.Cookie, name string) bool {
	for _, c := range cookies {
		if c.Name == name {
			return true
		}
	}
	return false
}

func TestOIDCProviderConstructionAndHelpers(t *testing.T) {
	fp := newFakeProvider(t)
	a := fp.auth(t)
	if a.oauth.Endpoint.AuthURL != fp.srv.URL+"/authorize" || a.oauth.Endpoint.TokenURL != fp.srv.URL+"/token" {
		t.Fatalf("endpoint = %+v", a.oauth.Endpoint)
	}
	if !contains(a.oauth.Scopes, "openid") {
		t.Fatalf("scopes = %v", a.oauth.Scopes)
	}

	cfg := fp.config()
	cfg.OIDCScopes = "email profile"
	a, err := newOIDC(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if !contains(a.oauth.Scopes, "openid") {
		t.Fatalf("openid not added: %v", a.oauth.Scopes)
	}

	// Discovery failure.
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	cfg.OIDCIssuer = closed.URL
	if _, err := newOIDC(context.Background(), cfg, slog.Default()); err == nil {
		t.Fatal("closed issuer should fail")
	}

	if got := principalFromClaims(oidcClaims{Email: " Admin@Example.com "}); got != "admin@example.com" {
		t.Fatalf("email principal = %q", got)
	}
	if got := principalFromClaims(oidcClaims{PreferredUsername: "akadmin"}); got != "akadmin" {
		t.Fatalf("preferred principal = %q", got)
	}
	if got := principalFromClaims(oidcClaims{Subject: "sub-1"}); got != "sub-1" {
		t.Fatalf("subject principal = %q", got)
	}
	if got := principalFromClaims(oidcClaims{}); got != "" {
		t.Fatalf("empty principal = %q", got)
	}
	for raw, want := range map[string]string{
		"":                         "/",
		"/":                        "/",
		"/board?x=1":               "/board?x=1",
		"/board?x=1#section":       "/board?x=1#section",
		"//evil.example":           "/",
		"///evil.example":          "/",
		`/\evil.example/pwn`:       "/",
		`\\evil.example`:           "/",
		"https://evil.example":     "/",
		"http://evil.example/pwn":  "/",
		"javascript:alert(1)":      "/",
		`/%5cevil.example/pwn`:     "/",
		`/%5Cevil.example/pwn`:     "/",
		`/%2f%2fevil.example/pwn`:  "/",
		`/%2Fevil.example/pwn`:     "/",
		`/%5c%5cevil.example/pwn`:  "/",
		"%2F%5Cevil.example%2Fpwn": "/",
		"/%0d%0aLocation:%20https://evil.example": "/",
		"/board%0a":                        "/",
		"/board\n":                         "/",
		"/board\r\nLocation: https://evil": "/",
	} {
		if got := sanitizeReturnTo(raw); got != want {
			t.Errorf("sanitizeReturnTo(%q) = %q, want %q", raw, got, want)
		}
	}
	if !contains([]string{"a", "b"}, "a") || contains([]string{"a"}, "c") {
		t.Fatal("contains mismatch")
	}
	if len(randToken(8)) != 16 {
		t.Fatal("randToken length")
	}
}

func TestOIDCStores(t *testing.T) {
	sessions := newSessionStore()
	id, err := sessions.create("alice", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := sessions.get(id); !ok || got != "alice" {
		t.Fatalf("get = %q, %v", got, ok)
	}
	sessions.delete(id)
	if _, ok := sessions.get(id); ok {
		t.Fatal("deleted session should be gone")
	}
	expired, err := sessions.create("bob", -time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sessions.get(expired); ok {
		t.Fatal("expired session should be gone")
	}

	states := newStateStore()
	states.put("s1", loginState{Nonce: "n", ReturnTo: "/", Expires: time.Now().Add(time.Minute)})
	if got, ok := states.take("s1"); !ok || got.Nonce != "n" {
		t.Fatalf("take = %+v, %v", got, ok)
	}
	if _, ok := states.take("s1"); ok {
		t.Fatal("state should be single-use")
	}
	states.put("expired", loginState{Expires: time.Now().Add(-time.Minute)})
	if _, ok := states.take("expired"); ok {
		t.Fatal("expired state should be gone")
	}
}
