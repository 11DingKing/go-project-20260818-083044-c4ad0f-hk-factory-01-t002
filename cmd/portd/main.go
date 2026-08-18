package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"time"

	"portops/internal/app"
	"portops/internal/clock"
	"portops/internal/config"
	"portops/internal/daemon"
	"portops/internal/httpapi"
	"portops/internal/logging"
)

func main() {
	configPath := flag.String("config", "config/config.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(1)
	}

	logger := logging.New(cfg.Logging.Level, cfg.Logging.Format)
	clk := clock.Real()

	logger.Info().Str("data_dir", cfg.Storage.DataDir).
		Int("port", cfg.HTTP.Port).Msg("starting port operations daemon")

	container, err := app.Wire(cfg, clk, logger)
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to wire services")
	}
	defer container.Close()

	// Start daemon background tasks
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := container.Daemon.Start(ctx); err != nil {
		logger.Fatal().Err(err).Msg("failed to start daemon")
	}

	// Start HTTP server
	server := httpapi.NewServer(cfg, container.HTTPDeps(), logger)

	// Graceful shutdown
	go func() {
		sig := daemon.WaitForSignal(logger)
		_ = sig
		logger.Info().Msg("initiating graceful shutdown")

		shutdownCtx, shutdownCancel := context.WithTimeout(
			context.Background(), cfg.HTTP.ShutdownTimeout,
		)
		defer shutdownCancel()

		container.Daemon.Stop()
		_ = server.Shutdown(shutdownCtx)
		cancel()
	}()

	logger.Info().Int("port", cfg.HTTP.Port).Msg("HTTP server listening")
	if err := server.Start(); err != nil {
		logger.Error().Err(err).Msg("HTTP server error")
	}

	// Wait for background tasks to finish
	container.Daemon.Stop()
	logger.Info().Msg("daemon stopped")
}

// Ensure unused imports are referenced
var _ = time.Second
