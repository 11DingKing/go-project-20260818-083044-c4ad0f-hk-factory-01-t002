package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config holds all service configuration.
type Config struct {
	HTTP         HTTPConfig         `yaml:"http"`
	Storage      StorageConfig      `yaml:"storage"`
	Ingest       IngestConfig       `yaml:"ingest"`
	Billing      BillingConfig      `yaml:"billing"`
	Subscription SubscriptionConfig `yaml:"subscription"`
	Logging      LoggingConfig      `yaml:"logging"`
}

type HTTPConfig struct {
	Port            int           `yaml:"port"`
	ReadTimeout     time.Duration `yaml:"read_timeout"`
	WriteTimeout    time.Duration `yaml:"write_timeout"`
	IdleTimeout     time.Duration `yaml:"idle_timeout"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout"`
}

type StorageConfig struct {
	DataDir                   string `yaml:"data_dir"`
	WALSync                   bool   `yaml:"wal_sync"`
	SnapshotIntervalSeconds   int    `yaml:"snapshot_interval_seconds"`
	CompactionIntervalSeconds int    `yaml:"compaction_interval_seconds"`
	MaxWALEntries             int    `yaml:"max_wal_entries"`
}

type IngestConfig struct {
	DeliveryDir         string `yaml:"delivery_dir"`
	ScanIntervalSeconds int    `yaml:"scan_interval_seconds"`
	QuarantineDir       string `yaml:"quarantine_dir"`
}

type BillingConfig struct {
	BatchWindow           string `yaml:"batch_window"`
	DisputeTimeoutSeconds int    `yaml:"dispute_timeout_seconds"`
}

type SubscriptionConfig struct {
	MaxClients int `yaml:"max_clients"`
	BufferSize int `yaml:"buffer_size"`
}

type LoggingConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

// Default returns a config with sane defaults.
func Default() *Config {
	return &Config{
		HTTP: HTTPConfig{
			Port:            46043,
			ReadTimeout:     30 * time.Second,
			WriteTimeout:    30 * time.Second,
			IdleTimeout:     120 * time.Second,
			ShutdownTimeout: 15 * time.Second,
		},
		Storage: StorageConfig{
			DataDir:                   "./data",
			WALSync:                   true,
			SnapshotIntervalSeconds:   300,
			CompactionIntervalSeconds: 3600,
			MaxWALEntries:             50000,
		},
		Ingest: IngestConfig{
			DeliveryDir:         "./data/dropzone",
			ScanIntervalSeconds: 10,
			QuarantineDir:       "./data/quarantine",
		},
		Billing: BillingConfig{
			BatchWindow:           "monthly",
			DisputeTimeoutSeconds: 86400,
		},
		Subscription: SubscriptionConfig{
			MaxClients: 100,
			BufferSize: 256,
		},
		Logging: LoggingConfig{
			Level:  "info",
			Format: "json",
		},
	}
}

// Load reads a YAML config file and applies environment overrides.
func Load(path string) (*Config, error) {
	cfg := Default()
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read config %s: %w", path, err)
		}
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("parse config: %w", err)
		}
	}
	applyEnvOverrides(cfg)
	if err := Validate(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func applyEnvOverrides(cfg *Config) {
	if v := os.Getenv("PORTOPS_HTTP_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			cfg.HTTP.Port = p
		}
	}
	if v := os.Getenv("PORTOPS_DATA_DIR"); v != "" {
		cfg.Storage.DataDir = v
	}
	if v := os.Getenv("PORTOPS_DELIVERY_DIR"); v != "" {
		cfg.Ingest.DeliveryDir = v
	}
	if v := os.Getenv("PORTOPS_QUARANTINE_DIR"); v != "" {
		cfg.Ingest.QuarantineDir = v
	}
	if v := os.Getenv("PORTOPS_LOG_LEVEL"); v != "" {
		cfg.Logging.Level = v
	}
	if v := os.Getenv("PORTOPS_WAL_SYNC"); v != "" {
		cfg.Storage.WALSync = strings.EqualFold(v, "true")
	}
	if v := os.Getenv("PORTOPS_SNAPSHOT_INTERVAL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Storage.SnapshotIntervalSeconds = n
		}
	}
	if v := os.Getenv("PORTOPS_SCAN_INTERVAL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Ingest.ScanIntervalSeconds = n
		}
	}
}
