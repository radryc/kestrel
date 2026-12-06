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
	"github.com/radryc/kestrel/internal/service"
	"github.com/radryc/kestrel/internal/store/sqlite"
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

	svc := service.New(st, led, cfg.LedgerRequired, logger)
	authr, err := auth.New(context.Background(), cfg, logger)
	if err != nil {
		return err
	}
	handler := api.New(cfg, svc, logger, web.Handler(), authr).Handler()

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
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

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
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
