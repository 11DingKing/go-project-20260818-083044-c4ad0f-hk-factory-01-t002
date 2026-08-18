package config

import "fmt"

// Validate checks that all required fields have acceptable values.
func Validate(cfg *Config) error {
	if cfg.HTTP.Port <= 0 || cfg.HTTP.Port > 65535 {
		return fmt.Errorf("http.port must be between 1 and 65535, got %d", cfg.HTTP.Port)
	}
	if cfg.HTTP.ReadTimeout <= 0 {
		return fmt.Errorf("http.read_timeout must be positive")
	}
	if cfg.HTTP.WriteTimeout <= 0 {
		return fmt.Errorf("http.write_timeout must be positive")
	}
	if cfg.HTTP.ShutdownTimeout <= 0 {
		return fmt.Errorf("http.shutdown_timeout must be positive")
	}
	if cfg.Storage.DataDir == "" {
		return fmt.Errorf("storage.data_dir must not be empty")
	}
	if cfg.Storage.SnapshotIntervalSeconds <= 0 {
		return fmt.Errorf("storage.snapshot_interval_seconds must be positive")
	}
	if cfg.Storage.CompactionIntervalSeconds <= 0 {
		return fmt.Errorf("storage.compaction_interval_seconds must be positive")
	}
	if cfg.Storage.MaxWALEntries <= 0 {
		return fmt.Errorf("storage.max_wal_entries must be positive")
	}
	if cfg.Ingest.DeliveryDir == "" {
		return fmt.Errorf("ingest.delivery_dir must not be empty")
	}
	if cfg.Ingest.ScanIntervalSeconds <= 0 {
		return fmt.Errorf("ingest.scan_interval_seconds must be positive")
	}
	if cfg.Ingest.QuarantineDir == "" {
		return fmt.Errorf("ingest.quarantine_dir must not be empty")
	}
	if cfg.Billing.DisputeTimeoutSeconds <= 0 {
		return fmt.Errorf("billing.dispute_timeout_seconds must be positive")
	}
	if cfg.Subscription.MaxClients <= 0 {
		return fmt.Errorf("subscription.max_clients must be positive")
	}
	if cfg.Subscription.BufferSize <= 0 {
		return fmt.Errorf("subscription.buffer_size must be positive")
	}
	switch cfg.Logging.Level {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("logging.level must be one of debug/info/warn/error")
	}
	switch cfg.Logging.Format {
	case "json", "console":
	default:
		return fmt.Errorf("logging.format must be json or console")
	}
	switch cfg.Billing.BatchWindow {
	case "monthly", "quarterly":
	default:
		return fmt.Errorf("billing.batch_window must be monthly or quarterly")
	}
	return nil
}
