package config

import "testing"

func TestLoadDefaultsAndValidation(t *testing.T) {
	t.Setenv("KESTREL_LISTEN", "")
	t.Setenv("KESTREL_DB", "")
	t.Setenv("KESTREL_LEDGER_DIR", "")
	t.Setenv("KESTREL_AUTH_MODE", "")
	t.Setenv("KESTREL_TOKEN", "")
	t.Setenv("KESTREL_LOG_LEVEL", "")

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
