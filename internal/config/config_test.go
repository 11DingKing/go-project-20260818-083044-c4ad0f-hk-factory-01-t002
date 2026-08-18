package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfig_Default(t *testing.T) {
	cfg := Default()

	if cfg.HTTP.Port != 46043 {
		t.Fatalf("expected default port 46043, got %d", cfg.HTTP.Port)
	}
	if cfg.Storage.DataDir == "" {
		t.Fatal("default data dir should not be empty")
	}
	if cfg.Logging.Level != "info" {
		t.Fatalf("expected default level info, got %s", cfg.Logging.Level)
	}
}

func TestConfig_Load(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	content := `
http:
  port: 8080
  read_timeout: 15s
  write_timeout: 15s
  idle_timeout: 60s
  shutdown_timeout: 10s
storage:
  data_dir: /tmp/test-data
  wal_sync: true
  snapshot_interval_seconds: 120
  compaction_interval_seconds: 600
  max_wal_entries: 10000
ingest:
  delivery_dir: /tmp/test-dropzone
  scan_interval_seconds: 5
  quarantine_dir: /tmp/test-quarantine
billing:
  batch_window: monthly
  dispute_timeout_seconds: 43200
subscription:
  max_clients: 50
  buffer_size: 128
logging:
  level: debug
  format: console
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.HTTP.Port != 8080 {
		t.Fatalf("expected port 8080, got %d", cfg.HTTP.Port)
	}
	if cfg.Storage.DataDir != "/tmp/test-data" {
		t.Fatalf("expected data dir /tmp/test-data, got %s", cfg.Storage.DataDir)
	}
	if cfg.Logging.Level != "debug" {
		t.Fatalf("expected level debug, got %s", cfg.Logging.Level)
	}
}

func TestConfig_EnvOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	os.WriteFile(path, []byte("http:\n  port: 46043\n"), 0o644)

	os.Setenv("PORTOPS_HTTP_PORT", "9999")
	os.Setenv("PORTOPS_DATA_DIR", "/tmp/env-override")
	defer os.Unsetenv("PORTOPS_HTTP_PORT")
	defer os.Unsetenv("PORTOPS_DATA_DIR")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.HTTP.Port != 9999 {
		t.Fatalf("expected port 9999 from env, got %d", cfg.HTTP.Port)
	}
	if cfg.Storage.DataDir != "/tmp/env-override" {
		t.Fatalf("expected data dir from env, got %s", cfg.Storage.DataDir)
	}
}

func TestConfig_Validate(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(*Config)
		wantErr bool
	}{
		{
			name:    "valid config",
			modify:  func(c *Config) {},
			wantErr: false,
		},
		{
			name:    "invalid port",
			modify:  func(c *Config) { c.HTTP.Port = 0 },
			wantErr: true,
		},
		{
			name:    "empty data dir",
			modify:  func(c *Config) { c.Storage.DataDir = "" },
			wantErr: true,
		},
		{
			name:    "negative snapshot interval",
			modify:  func(c *Config) { c.Storage.SnapshotIntervalSeconds = -1 },
			wantErr: true,
		},
		{
			name:    "empty delivery dir",
			modify:  func(c *Config) { c.Ingest.DeliveryDir = "" },
			wantErr: true,
		},
		{
			name:    "invalid log level",
			modify:  func(c *Config) { c.Logging.Level = "trace" },
			wantErr: true,
		},
		{
			name:    "invalid batch window",
			modify:  func(c *Config) { c.Billing.BatchWindow = "weekly" },
			wantErr: true,
		},
		{
			name:    "zero max clients",
			modify:  func(c *Config) { c.Subscription.MaxClients = 0 },
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Default()
			tt.modify(cfg)
			err := Validate(cfg)
			if tt.wantErr && err == nil {
				t.Errorf("expected error but got nil")
			}
			if !tt.wantErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestConfig_InvalidPath(t *testing.T) {
	_, err := Load("/nonexistent/path/config.yaml")
	if err == nil {
		t.Fatal("expected error for nonexistent config path")
	}
}

func TestConfig_InvalidYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	os.WriteFile(path, []byte("invalid: [yaml: content"), 0o644)

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid YAML")
	}
}
