package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config is the process configuration. Every value comes from the environment
// so the same binary works standalone and as a Guardian-deployed service.
type Config struct {
	Listen         string
	DBPath         string
	LedgerDir      string
	LedgerRequired bool
	AuthMode       string
	Token          string
	PublicURL      string
	LogLevel       string
}

// Load reads configuration from the environment, applying standalone defaults.
func Load() (Config, error) {
	cfg := Config{
		Listen:         env("KESTREL_LISTEN", ":8080"),
		DBPath:         env("KESTREL_DB", "./kestrel.db"),
		LedgerDir:      strings.TrimSpace(os.Getenv("KESTREL_LEDGER_DIR")),
		LedgerRequired: envBool("KESTREL_LEDGER_REQUIRED", false),
		AuthMode:       strings.ToLower(env("KESTREL_AUTH_MODE", "dev")),
		Token:          os.Getenv("KESTREL_TOKEN"),
		PublicURL:      strings.TrimRight(os.Getenv("KESTREL_PUBLIC_URL"), "/"),
		LogLevel:       strings.ToLower(env("KESTREL_LOG_LEVEL", "info")),
	}

	switch cfg.AuthMode {
	case "dev", "token":
	case "oidc":
		return Config{}, fmt.Errorf("config: auth mode %q is not implemented yet", cfg.AuthMode)
	default:
		return Config{}, fmt.Errorf("config: unknown auth mode %q", cfg.AuthMode)
	}

	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return Config{}, fmt.Errorf("config: unknown log level %q", cfg.LogLevel)
	}

	if cfg.AuthMode == "token" && strings.TrimSpace(cfg.Token) == "" {
		return Config{}, fmt.Errorf("config: KESTREL_TOKEN is required when KESTREL_AUTH_MODE=token")
	}

	return cfg, nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback
	}
	return v
}
