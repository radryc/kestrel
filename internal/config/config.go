package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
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
	// APIToken authenticates machine clients (for example Doctor Sentinel)
	// even when browser auth uses OIDC. It is accepted as a bearer token in
	// every auth mode and never replaces the interactive login flow.
	APIToken string
	// AdminPrincipals lists browser/dev principals allowed to bypass object
	// authorization (for example trusted operators or automation). Static
	// API tokens are always treated as machine/admin callers.
	AdminPrincipals []string
	PublicURL       string
	LogLevel        string

	// On-call auto-assignment (optional). OnCallURL points at an FCB/Doctor
	// status endpoint; issues labelled OnCallLabel are assigned to the current
	// on-caller on create and reassigned when the shift changes.
	OnCallURL          string
	OnCallToken        string
	OnCallLabel        string
	OnCallSyncInterval time.Duration

	// OIDC browser login (auth mode "oidc").
	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret string
	OIDCRedirectURL  string
	OIDCAuthURL      string // public authorize URL (browser)
	OIDCTokenURL     string // in-cluster token URL
	OIDCScopes       string
	OIDCAllowEmails  []string
	SessionTTL       time.Duration
	CookieSecure     bool
}

// Load reads configuration from the environment, applying standalone defaults.
func Load() (Config, error) {
	publicURL := strings.TrimRight(os.Getenv("KESTREL_PUBLIC_URL"), "/")
	cfg := Config{
		Listen:             env("KESTREL_LISTEN", ":8080"),
		DBPath:             env("KESTREL_DB", "./kestrel.db"),
		LedgerDir:          strings.TrimSpace(os.Getenv("KESTREL_LEDGER_DIR")),
		LedgerRequired:     envBool("KESTREL_LEDGER_REQUIRED", false),
		AuthMode:           strings.ToLower(env("KESTREL_AUTH_MODE", "dev")),
		Token:              os.Getenv("KESTREL_TOKEN"),
		APIToken:           strings.TrimSpace(os.Getenv("KESTREL_API_TOKEN")),
		AdminPrincipals:    splitCSV(env("KESTREL_ADMIN_PRINCIPALS", "api")),
		PublicURL:          publicURL,
		LogLevel:           strings.ToLower(env("KESTREL_LOG_LEVEL", "info")),
		OnCallURL:          strings.TrimSpace(os.Getenv("KESTREL_ONCALL_URL")),
		OnCallToken:        strings.TrimSpace(os.Getenv("KESTREL_ONCALL_TOKEN")),
		OnCallLabel:        env("KESTREL_ONCALL_LABEL", "oncall"),
		OnCallSyncInterval: envDuration("KESTREL_ONCALL_SYNC_INTERVAL", time.Minute),
		OIDCIssuer:         strings.TrimSpace(os.Getenv("KESTREL_OIDC_ISSUER")),
		OIDCClientID:       strings.TrimSpace(os.Getenv("KESTREL_OIDC_CLIENT_ID")),
		OIDCClientSecret:   strings.TrimSpace(os.Getenv("KESTREL_OIDC_CLIENT_SECRET")),
		OIDCRedirectURL:    strings.TrimSpace(os.Getenv("KESTREL_OIDC_REDIRECT_URL")),
		OIDCAuthURL:        strings.TrimSpace(os.Getenv("KESTREL_OIDC_AUTH_URL")),
		OIDCTokenURL:       strings.TrimSpace(os.Getenv("KESTREL_OIDC_TOKEN_URL")),
		OIDCScopes:         env("KESTREL_OIDC_SCOPES", "openid email profile"),
		OIDCAllowEmails:    splitCSV(os.Getenv("KESTREL_OIDC_ALLOWED_EMAILS")),
		SessionTTL:         envDuration("KESTREL_SESSION_TTL", 12*time.Hour),
		CookieSecure:       envBool("KESTREL_COOKIE_SECURE", strings.HasPrefix(publicURL, "https://")),
	}

	switch cfg.AuthMode {
	case "dev", "token", "oidc":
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

	if cfg.AuthMode == "oidc" {
		for name, value := range map[string]string{
			"KESTREL_OIDC_ISSUER":        cfg.OIDCIssuer,
			"KESTREL_OIDC_CLIENT_ID":     cfg.OIDCClientID,
			"KESTREL_OIDC_CLIENT_SECRET": cfg.OIDCClientSecret,
			"KESTREL_OIDC_REDIRECT_URL":  cfg.OIDCRedirectURL,
		} {
			if strings.TrimSpace(value) == "" {
				return Config{}, fmt.Errorf("config: %s is required when KESTREL_AUTH_MODE=oidc", name)
			}
		}
	}

	if cfg.SessionTTL <= 0 {
		return Config{}, fmt.Errorf("config: KESTREL_SESSION_TTL must be positive")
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

func envDuration(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		return fallback
	}
	return v
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
