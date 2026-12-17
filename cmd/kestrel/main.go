package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/radryc/kestrel/internal/api"
	"github.com/radryc/kestrel/internal/auth"
	"github.com/radryc/kestrel/internal/buildinfo"
	"github.com/radryc/kestrel/internal/config"
	"github.com/radryc/kestrel/internal/ledger"
	ledgerfile "github.com/radryc/kestrel/internal/ledger/file"
	"github.com/radryc/kestrel/internal/oncall"
	"github.com/radryc/kestrel/internal/service"
	"github.com/radryc/kestrel/internal/store/sqlite"
	"github.com/radryc/kestrel/internal/tlsconfig"
	"github.com/radryc/kestrel/internal/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("kestrel stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger := newLogger(cfg.LogLevel)
	slog.SetDefault(logger)
	logger.Info("starting kestrel",
		"version", buildinfo.Version,
		"commit", buildinfo.Commit,
		"listen", cfg.Listen,
		"db", cfg.DBPath,
		"authMode", cfg.AuthMode,
		"ledger", cfg.LedgerDir,
	)

	if cfg.AuthMode == "dev" {
		logger.Warn("development auth enabled: X-Kestrel-Principal is trusted; do not expose publicly")
	}

	st, err := sqlite.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()

	var led ledger.Ledger = ledger.Nop{}
	if ledger.Enabled(cfg.LedgerDir) {
		led, err = ledgerfile.New(cfg.LedgerDir)
		if err != nil {
			return err
		}
		logger.Info("ledger mirror enabled", "root", cfg.LedgerDir, "required", cfg.LedgerRequired)
	}
	defer led.Close()

	tlsEnv, err := tlsconfig.Load()
	if err != nil {
		return err
	}
	httpClient, err := tlsEnv.HTTPClient(10 * time.Second)
	if err != nil {
		return err
	}
	serverTLS, err := tlsEnv.ServerTLSHTTP()
	if err != nil {
		return err
	}

	svc := service.New(st, led, cfg.LedgerRequired, logger)
	syncCtx, cancelSync := context.WithCancel(context.Background())
	defer cancelSync()
	if cfg.OnCallURL != "" {
		provider, err := oncall.New(cfg.OnCallURL, cfg.OnCallToken, httpClient)
		if err != nil {
			return err
		}
		svc.ConfigureOnCall(provider, cfg.OnCallLabel)
		logger.Info("on-call auto-assignment enabled",
			"url", provider.URL, "label", cfg.OnCallLabel,
			"interval", cfg.OnCallSyncInterval.String())
		if cfg.OnCallSyncInterval > 0 {
			go runOnCallSync(syncCtx, svc, cfg.OnCallSyncInterval, logger)
		}
	}
	authr, err := auth.New(context.Background(), cfg, logger)
	if err != nil {
		return err
	}
	handler := api.New(cfg, svc, logger, web.Handler(), authr).Handler()

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           handler,
		TLSConfig:         serverTLS,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if serverTLS != nil {
			logger.Info("https listening", "addr", cfg.Listen, "pqc", tlsEnv.PQC)
			if err := srv.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
			return
		}
		logger.Info("http listening", "addr", cfg.Listen)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		return err
	case sig := <-sigCh:
		logger.Info("shutting down", "signal", sig.String())
	}

	cancelSync()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}

func runOnCallSync(ctx context.Context, svc *service.Service, interval time.Duration, logger *slog.Logger) {
	syncOnce := func() {
		syncCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		res, err := svc.SyncOnCallAssignments(syncCtx, "system:oncall")
		if err != nil {
			if ctx.Err() == nil {
				logger.Warn("on-call auto-assignment sync failed", "error", err)
			}
			return
		}
		if res.Updated > 0 {
			logger.Info("on-call issues reassigned", "assignee", res.Assignee, "updated", res.Updated)
		}
	}
	syncOnce()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			syncOnce()
		}
	}
}

func newLogger(level string) *slog.Logger {
	var lvl slog.Level
	switch level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: lvl}))
}
