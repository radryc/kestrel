package auth

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/radryc/kestrel/internal/config"
)

func TestNewSelectsMode(t *testing.T) {
	log := slog.Default()
	if a, err := New(context.Background(), config.Config{AuthMode: "dev"}, log); err != nil {
		t.Fatalf("dev: %v", err)
	} else if _, ok := a.(devAuth); !ok {
		t.Fatalf("dev type = %T", a)
	}
	if a, err := New(context.Background(), config.Config{AuthMode: "token", Token: "secret"}, log); err != nil {
		t.Fatalf("token: %v", err)
	} else if _, ok := a.(*tokenAuth); !ok {
		t.Fatalf("token type = %T", a)
	}
	if _, err := New(context.Background(), config.Config{AuthMode: "magic"}, log); err == nil {
		t.Fatal("unknown mode should fail")
	} else if !strings.Contains(err.Error(), "magic") {
		t.Fatalf("error = %v", err)
	}
}

func principalHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(From(r.Context()).ID))
	})
}

func TestDevMiddleware(t *testing.T) {
	h := devAuth{}.Middleware(principalHandler())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Header.Set("X-Kestrel-Principal", "alice")
	h.ServeHTTP(rec, req)
	if rec.Body.String() != "alice" {
		t.Fatalf("principal = %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil))
	if rec.Body.String() != "dev" {
		t.Fatalf("fallback = %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Body.String() != "" {
		t.Fatalf("bypass should not set principal: %q", rec.Body.String())
	}
}

func TestDevLoginRoutes(t *testing.T) {
	a := devAuth{}
	for _, fn := range []func(http.ResponseWriter, *http.Request){a.Login, a.Callback, a.Logout} {
		rec := httptest.NewRecorder()
		fn(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
			t.Fatalf("redirect = %d %q", rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestTokenMiddleware(t *testing.T) {
	a := &tokenAuth{token: "secret"}
	h := a.Middleware(principalHandler())

	cases := []struct {
		name      string
		header    string
		principal string
		want      int
		wantBody  string
	}{
		{"missing", "", "", http.StatusUnauthorized, ""},
		{"wrong", "Bearer nope", "", http.StatusUnauthorized, ""},
		{"valid-default", "Bearer secret", "", http.StatusOK, "api"},
		{"valid-principal", "Bearer secret", "bob", http.StatusOK, "bob"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
		if tc.header != "" {
			req.Header.Set("Authorization", tc.header)
		}
		if tc.principal != "" {
			req.Header.Set("X-Kestrel-Principal", tc.principal)
		}
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s status = %d, want %d", tc.name, rec.Code, tc.want)
		}
		if tc.wantBody != "" && rec.Body.String() != tc.wantBody {
			t.Errorf("%s principal = %q, want %q", tc.name, rec.Body.String(), tc.wantBody)
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz = %d", rec.Code)
	}
}

func TestAPITokenMiddlewareWorksAlongsideBrowserAuth(t *testing.T) {
	a, err := New(context.Background(), config.Config{AuthMode: "dev", APIToken: "machine-secret"}, slog.Default())
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	h := a.Middleware(principalHandler())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Header.Set("Authorization", "Bearer machine-secret")
	req.Header.Set("X-Kestrel-Principal", "doctor")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "doctor" {
		t.Fatalf("machine principal = %d %q", rec.Code, rec.Body.String())
	}

	// A non-matching bearer token falls through to the interactive
	// authenticator, so OIDC ID tokens keep working unchanged.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Header.Set("Authorization", "Bearer not-the-api-token")
	req.Header.Set("X-Kestrel-Principal", "alice")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "alice" {
		t.Fatalf("fallback principal = %d %q", rec.Code, rec.Body.String())
	}

	// Bypassed paths keep their public behaviour even with a token.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("Authorization", "Bearer machine-secret")
	h.ServeHTTP(rec, req)
	if rec.Body.String() != "" {
		t.Fatalf("bypass should not set principal: %q", rec.Body.String())
	}
}

func TestAPITokenDelegatesLoginRoutes(t *testing.T) {
	a, err := New(context.Background(), config.Config{AuthMode: "dev", APIToken: "machine-secret"}, slog.Default())
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	for _, fn := range []func(http.ResponseWriter, *http.Request){a.Login, a.Callback, a.Logout} {
		rec := httptest.NewRecorder()
		fn(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
			t.Fatalf("delegated redirect = %d %q", rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestTokenLoginRoutes(t *testing.T) {
	a := &tokenAuth{token: "secret"}
	rec := httptest.NewRecorder()
	a.Login(rec, httptest.NewRequest(http.MethodGet, "/auth/login", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("login = %d", rec.Code)
	}
	for _, fn := range []func(http.ResponseWriter, *http.Request){a.Callback, a.Logout} {
		rec := httptest.NewRecorder()
		fn(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("route = %d", rec.Code)
		}
	}
}

func TestHelpers(t *testing.T) {
	ctx := WithPrincipal(context.Background(), "alice")
	if got := From(ctx).ID; got != "alice" {
		t.Fatalf("principal = %q", got)
	}
	if got := From(context.Background()).ID; got != "" {
		t.Fatalf("empty principal = %q", got)
	}
	if !bypassPath("/healthz") || bypassPath("/api/v1/projects") {
		t.Fatal("bypassPath mismatch")
	}
	long := strings.Repeat("x", 200)
	if got := clean(long); len(got) != 128 {
		t.Fatalf("clean length = %d", len(got))
	}
	if err := errUnsupported("magic"); !strings.Contains(err.Error(), "magic") {
		t.Fatalf("error = %v", err)
	}
}
