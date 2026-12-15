package config

import (
	"testing"
	"time"
)

func TestLoadDefaultsAndValidation(t *testing.T) {
	t.Setenv("KESTREL_LISTEN", "")
	t.Setenv("KESTREL_DB", "")
	t.Setenv("KESTREL_LEDGER_DIR", "")
	t.Setenv("KESTREL_AUTH_MODE", "")
	t.Setenv("KESTREL_TOKEN", "")
	t.Setenv("KESTREL_API_TOKEN", "")
	t.Setenv("KESTREL_LOG_LEVEL", "")
	t.Setenv("KESTREL_OIDC_ISSUER", "")
	t.Setenv("KESTREL_OIDC_CLIENT_ID", "")
	t.Setenv("KESTREL_OIDC_CLIENT_SECRET", "")
	t.Setenv("KESTREL_OIDC_REDIRECT_URL", "")
	t.Setenv("KESTREL_SESSION_TTL", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.Listen != ":8080" || cfg.DBPath != "./kestrel.db" || cfg.AuthMode != "dev" || cfg.LogLevel != "info" {
		t.Fatalf("defaults = %+v", cfg)
	}

	t.Setenv("KESTREL_AUTH_MODE", "token")
	if _, err := Load(); err == nil {
		t.Fatal("token mode without token should fail")
	}
	t.Setenv("KESTREL_TOKEN", "secret")
	if _, err := Load(); err != nil {
		t.Fatalf("token mode with token: %v", err)
	}

	t.Setenv("KESTREL_AUTH_MODE", "oidc")
	if _, err := Load(); err == nil {
		t.Fatal("oidc without required fields should fail")
	}
	t.Setenv("KESTREL_OIDC_ISSUER", "http://issuer.example/application/o/kestrel/")
	t.Setenv("KESTREL_OIDC_CLIENT_ID", "kestrel")
	t.Setenv("KESTREL_OIDC_CLIENT_SECRET", "secret")
	t.Setenv("KESTREL_OIDC_REDIRECT_URL", "http://localhost:8083/auth/callback")
	if _, err := Load(); err != nil {
		t.Fatalf("oidc with required fields: %v", err)
	}

	t.Setenv("KESTREL_AUTH_MODE", "magic")
	if _, err := Load(); err == nil {
		t.Fatal("unknown auth mode should fail")
	}

	t.Setenv("KESTREL_AUTH_MODE", "dev")
	t.Setenv("KESTREL_LOG_LEVEL", "loud")
	if _, err := Load(); err == nil {
		t.Fatal("unknown log level should fail")
	}
}

func TestOIDCDefaultsAndHelpers(t *testing.T) {
	t.Setenv("KESTREL_AUTH_MODE", "oidc")
	t.Setenv("KESTREL_OIDC_ISSUER", "http://issuer.example/application/o/kestrel/")
	t.Setenv("KESTREL_OIDC_CLIENT_ID", "kestrel")
	t.Setenv("KESTREL_OIDC_CLIENT_SECRET", "secret")
	t.Setenv("KESTREL_OIDC_REDIRECT_URL", "https://kestrel.example/auth/callback")
	t.Setenv("KESTREL_OIDC_SCOPES", "")
	t.Setenv("KESTREL_OIDC_ALLOWED_EMAILS", " Admin@Example.com, bob@example.com ,,")
	t.Setenv("KESTREL_PUBLIC_URL", "https://kestrel.example/")
	t.Setenv("KESTREL_COOKIE_SECURE", "")
	t.Setenv("KESTREL_SESSION_TTL", "2h")
	t.Setenv("KESTREL_LEDGER_REQUIRED", "not-a-bool")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.OIDCScopes != "openid email profile" {
		t.Fatalf("scopes = %q", cfg.OIDCScopes)
	}
	if len(cfg.OIDCAllowEmails) != 2 || cfg.OIDCAllowEmails[0] != "admin@example.com" || cfg.OIDCAllowEmails[1] != "bob@example.com" {
		t.Fatalf("allowed = %v", cfg.OIDCAllowEmails)
	}
	if cfg.PublicURL != "https://kestrel.example" {
		t.Fatalf("public url = %q", cfg.PublicURL)
	}
	if !cfg.CookieSecure {
		t.Fatal("https public url should imply secure cookie")
	}
	if cfg.SessionTTL != 2*time.Hour {
		t.Fatalf("ttl = %s", cfg.SessionTTL)
	}
	if cfg.LedgerRequired {
		t.Fatal("invalid bool should fall back to false")
	}

	t.Setenv("KESTREL_SESSION_TTL", "banana")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("invalid duration should fall back: %v", err)
	}
	if cfg.SessionTTL != 12*time.Hour {
		t.Fatalf("fallback ttl = %s", cfg.SessionTTL)
	}

	t.Setenv("KESTREL_SESSION_TTL", "-1h")
	if _, err := Load(); err == nil {
		t.Fatal("negative ttl should fail")
	}
}

func TestOnCallConfig(t *testing.T) {
	t.Setenv("KESTREL_AUTH_MODE", "dev")
	t.Setenv("KESTREL_ONCALL_URL", "")
	t.Setenv("KESTREL_ONCALL_TOKEN", "")
	t.Setenv("KESTREL_ONCALL_LABEL", "")
	t.Setenv("KESTREL_ONCALL_SYNC_INTERVAL", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.OnCallURL != "" || cfg.OnCallLabel != "oncall" || cfg.OnCallSyncInterval != time.Minute {
		t.Fatalf("on-call defaults = %+v", cfg)
	}
	t.Setenv("KESTREL_ONCALL_URL", " http://fcb.internal:8080 ")
	t.Setenv("KESTREL_ONCALL_TOKEN", " secret ")
	t.Setenv("KESTREL_ONCALL_LABEL", "pager")
	t.Setenv("KESTREL_ONCALL_SYNC_INTERVAL", "30s")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("load on-call: %v", err)
	}
	if cfg.OnCallURL != "http://fcb.internal:8080" || cfg.OnCallToken != "secret" || cfg.OnCallLabel != "pager" || cfg.OnCallSyncInterval != 30*time.Second {
		t.Fatalf("on-call config = %+v", cfg)
	}
	t.Setenv("KESTREL_ONCALL_SYNC_INTERVAL", "banana")
	cfg, err = Load()
	if err != nil || cfg.OnCallSyncInterval != time.Minute {
		t.Fatalf("invalid interval fallback = %+v, %v", cfg, err)
	}
}
