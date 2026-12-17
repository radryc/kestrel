// Package tlsconfig implements the shared STRATA_TLS_* and STRATA_TLS_PQC
// contract for Kestrel using the Go standard library (zero external module
// dependencies).
package tlsconfig

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Mode controls whether Kestrel serves plaintext, TLS, or mTLS.
type Mode string

const (
	ModeOff      Mode = "off"
	ModeOptional Mode = "optional"
	ModeRequired Mode = "required"
)

// Default paths used by the local PKI installer and Kubernetes mounts.
const (
	DefaultDir      = "/var/run/secrets/strata-tls"
	DefaultCertFile = DefaultDir + "/tls.crt"
	DefaultKeyFile  = DefaultDir + "/tls.key"
	DefaultCAFile   = DefaultDir + "/ca.crt"
)

// EnvConfig is the validated STRATA_TLS_* environment contract.
type EnvConfig struct {
	Mode              Mode
	CertFile          string
	KeyFile           string
	CAFile            string
	ServerName        string
	RequireClientCert bool
	AllowedSPIFFEIDs  []string
	ExpectedSPIFFEIDs []string
	PQC               string
}

// Load reads and validates STRATA_TLS_* from the process environment.
func Load() (EnvConfig, error) {
	cfg := EnvConfig{
		Mode:       Mode(strings.ToLower(strings.TrimSpace(os.Getenv("STRATA_TLS_MODE")))),
		CertFile:   envOrDefault("STRATA_TLS_CERT_FILE", DefaultCertFile),
		KeyFile:    envOrDefault("STRATA_TLS_KEY_FILE", DefaultKeyFile),
		CAFile:     envOrDefault("STRATA_TLS_CA_FILE", DefaultCAFile),
		ServerName: strings.TrimSpace(os.Getenv("STRATA_TLS_SERVER_NAME")),
	}
	if cfg.Mode == "" {
		cfg.Mode = ModeOff
	}
	switch cfg.Mode {
	case ModeOff, ModeOptional, ModeRequired:
	default:
		return EnvConfig{}, fmt.Errorf("tlsconfig: invalid STRATA_TLS_MODE %q (want off, optional or required)", cfg.Mode)
	}

	pqc := strings.ToLower(strings.TrimSpace(os.Getenv("STRATA_TLS_PQC")))
	if pqc == "" {
		pqc = "preferred"
	}
	switch pqc {
	case "off", "preferred", "required":
	default:
		return EnvConfig{}, fmt.Errorf("tlsconfig: invalid STRATA_TLS_PQC %q (want off, preferred or required)", pqc)
	}
	cfg.PQC = pqc

	requireClient := envOrDefault("STRATA_TLS_REQUIRE_CLIENT_CERT", "true")
	val, err := strconv.ParseBool(requireClient)
	if err != nil {
		return EnvConfig{}, fmt.Errorf("tlsconfig: invalid STRATA_TLS_REQUIRE_CLIENT_CERT: %w", err)
	}
	cfg.RequireClientCert = val
	cfg.AllowedSPIFFEIDs = splitList(os.Getenv("STRATA_TLS_ALLOWED_SPIFFE_IDS"))
	cfg.ExpectedSPIFFEIDs = splitList(os.Getenv("STRATA_TLS_EXPECTED_SPIFFE_IDS"))
	return cfg, nil
}

// ApplyPQC raises cfg to TLS 1.3 and sets hybrid ML-KEM key-exchange curve
// preferences according to policy ("off", "preferred", "required").
func ApplyPQC(cfg *tls.Config, policy string) (*tls.Config, error) {
	if cfg == nil {
		return nil, nil
	}
	policy = strings.ToLower(strings.TrimSpace(policy))
	if policy == "" || policy == "off" {
		return cfg, nil
	}
	cfg.MinVersion = tls.VersionTLS13
	switch policy {
	case "required":
		cfg.CurvePreferences = []tls.CurveID{
			tls.X25519MLKEM768,
			tls.SecP256r1MLKEM768,
			tls.SecP384r1MLKEM1024,
		}
	case "preferred":
		cfg.CurvePreferences = []tls.CurveID{
			tls.X25519MLKEM768,
			tls.SecP256r1MLKEM768,
			tls.SecP384r1MLKEM1024,
			tls.X25519,
			tls.CurveP256,
		}
	default:
		return nil, fmt.Errorf("tlsconfig: invalid STRATA_TLS_PQC %q (want off, preferred or required)", policy)
	}
	return cfg, nil
}

// ServerTLSHTTP builds a *tls.Config for Kestrel's HTTP listener. Returns nil
// when TLS is off or when optional mode is active without mounted certificates.
func (c EnvConfig) ServerTLSHTTP() (*tls.Config, error) {
	if c.Mode == ModeOff {
		return nil, nil
	}
	if c.Mode == ModeOptional && strings.TrimSpace(os.Getenv("STRATA_TLS_CERT_FILE")) == "" {
		if !fileExists(c.CertFile) || !fileExists(c.KeyFile) {
			return nil, nil
		}
	}
	if c.CertFile == "" || c.KeyFile == "" {
		return nil, fmt.Errorf("tlsconfig: STRATA_TLS_MODE=%s requires STRATA_TLS_CERT_FILE and STRATA_TLS_KEY_FILE", c.Mode)
	}
	reloader, err := newCertReloader(c.CertFile, c.KeyFile)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: reloader.GetCertificate,
	}
	caFile := c.CAFile
	reqClient := c.RequireClientCert
	if c.Mode == ModeOptional && caFile != "" && !fileExists(caFile) {
		caFile = ""
		reqClient = false
	}
	if caFile != "" {
		pool, err := loadCAPool(caFile)
		if err != nil {
			return nil, err
		}
		cfg.ClientCAs = pool
	}
	if reqClient {
		if caFile == "" {
			return nil, errors.New("tlsconfig: STRATA_TLS_CA_FILE is required when STRATA_TLS_REQUIRE_CLIENT_CERT=true")
		}
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	} else if caFile != "" {
		cfg.ClientAuth = tls.VerifyClientCertIfGiven
	}
	if len(c.AllowedSPIFFEIDs) > 0 {
		cfg.VerifyPeerCertificate = VerifyPeerSPIFFE(c.AllowedSPIFFEIDs)
	}
	return ApplyPQC(cfg, c.PQC)
}

// ClientTLS builds a *tls.Config for outbound HTTP calls from Kestrel. Returns
// nil when STRATA_TLS_MODE is off.
func (c EnvConfig) ClientTLS() (*tls.Config, error) {
	if c.Mode == ModeOff {
		return nil, nil
	}
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: c.ServerName,
	}
	certFile, keyFile := c.CertFile, c.KeyFile
	if strings.TrimSpace(os.Getenv("STRATA_TLS_CERT_FILE")) == "" {
		if !fileExists(certFile) || !fileExists(keyFile) {
			certFile, keyFile = "", ""
		}
	}
	if certFile != "" || keyFile != "" {
		reloader, err := newCertReloader(certFile, keyFile)
		if err != nil {
			return nil, err
		}
		cfg.GetClientCertificate = reloader.GetClientCertificate
	}
	caFile := c.CAFile
	if strings.TrimSpace(os.Getenv("STRATA_TLS_CA_FILE")) == "" && !fileExists(caFile) {
		if c.Mode == ModeRequired {
			return nil, fmt.Errorf("tlsconfig: STRATA_TLS_CA_FILE %q is not readable in required mode", caFile)
		}
		caFile = ""
	}
	if caFile != "" {
		pool, err := loadCAPool(caFile)
		if err != nil {
			return nil, err
		}
		cfg.RootCAs = pool
	}
	if len(c.ExpectedSPIFFEIDs) > 0 {
		cfg.VerifyPeerCertificate = VerifyPeerSPIFFE(c.ExpectedSPIFFEIDs)
	}
	return ApplyPQC(cfg, c.PQC)
}

// HTTPClient builds an *http.Client wired for STRATA_TLS_* when enabled, or nil
// when STRATA_TLS_MODE is off.
func (c EnvConfig) HTTPClient(timeout time.Duration) (*http.Client, error) {
	tlsCfg, err := c.ClientTLS()
	if err != nil || tlsCfg == nil {
		return nil, err
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			TLSClientConfig:       tlsCfg,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          32,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
	}, nil
}

// VerifyPeerSPIFFE enforces that the verified peer leaf certificate carries at
// least one URI SAN matching allowedIDs.
func VerifyPeerSPIFFE(allowedIDs []string) func(rawCerts [][]byte, verifiedChains [][]*x509.Certificate) error {
	allowed := make(map[string]struct{}, len(allowedIDs))
	for _, id := range allowedIDs {
		if id = strings.TrimSpace(id); id != "" {
			allowed[id] = struct{}{}
		}
	}
	return func(_ [][]byte, verifiedChains [][]*x509.Certificate) error {
		if len(verifiedChains) == 0 || len(verifiedChains[0]) == 0 {
			return errors.New("tlsconfig: no verified peer certificate chain")
		}
		leaf := verifiedChains[0][0]
		for _, uri := range leaf.URIs {
			if _, ok := allowed[uri.String()]; ok {
				return nil
			}
		}
		got := make([]string, 0, len(leaf.URIs))
		for _, uri := range leaf.URIs {
			got = append(got, uri.String())
		}
		return fmt.Errorf("tlsconfig: peer certificate SPIFFE IDs %v not in allowlist", got)
	}
}

type certReloader struct {
	certFile    string
	keyFile     string
	mu          sync.RWMutex
	cert        *tls.Certificate
	certModTime time.Time
	keyModTime  time.Time
}

func newCertReloader(certFile, keyFile string) (*certReloader, error) {
	if certFile == "" || keyFile == "" {
		return nil, errors.New("tlsconfig: both CertFile and KeyFile must be provided")
	}
	r := &certReloader{certFile: certFile, keyFile: keyFile}
	if _, err := r.reload(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *certReloader) reload() (*tls.Certificate, error) {
	certInfo, err := os.Stat(r.certFile)
	if err != nil {
		return nil, fmt.Errorf("tlsconfig: stat cert %q: %w", r.certFile, err)
	}
	keyInfo, err := os.Stat(r.keyFile)
	if err != nil {
		return nil, fmt.Errorf("tlsconfig: stat key %q: %w", r.keyFile, err)
	}
	pair, err := tls.LoadX509KeyPair(r.certFile, r.keyFile)
	if err != nil {
		return nil, fmt.Errorf("tlsconfig: load keypair (%q, %q): %w", r.certFile, r.keyFile, err)
	}
	if pair.Leaf == nil && len(pair.Certificate) > 0 {
		if leaf, parseErr := x509.ParseCertificate(pair.Certificate[0]); parseErr == nil {
			pair.Leaf = leaf
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cert = &pair
	r.certModTime = certInfo.ModTime()
	r.keyModTime = keyInfo.ModTime()
	return r.cert, nil
}

func (r *certReloader) getCertificate() (*tls.Certificate, error) {
	certInfo, err := os.Stat(r.certFile)
	if err != nil {
		return nil, fmt.Errorf("tlsconfig: stat cert %q: %w", r.certFile, err)
	}
	keyInfo, err := os.Stat(r.keyFile)
	if err != nil {
		return nil, fmt.Errorf("tlsconfig: stat key %q: %w", r.keyFile, err)
	}
	r.mu.RLock()
	cached := r.cert
	unchanged := cached != nil &&
		certInfo.ModTime().Equal(r.certModTime) &&
		keyInfo.ModTime().Equal(r.keyModTime)
	r.mu.RUnlock()
	if unchanged {
		return cached, nil
	}
	return r.reload()
}

func (r *certReloader) GetCertificate(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
	return r.getCertificate()
}

func (r *certReloader) GetClientCertificate(_ *tls.CertificateRequestInfo) (*tls.Certificate, error) {
	return r.getCertificate()
}

func loadCAPool(caFile string) (*x509.CertPool, error) {
	raw, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("tlsconfig: read CA %q: %w", caFile, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(raw) {
		return nil, fmt.Errorf("tlsconfig: no certificates in CA %q", caFile)
	}
	return pool, nil
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func splitList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
