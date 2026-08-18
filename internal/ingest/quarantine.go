package ingest

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"portops/internal/clock"
	"portops/internal/logging"
)

// Quarantine isolates bad/unparseable delivery files so they can be
// inspected and retried without blocking the ingest pipeline.
type Quarantine struct {
	dir    string
	clock  clock.Clock
	logger *logging.Logger
}

func NewQuarantine(dir string, clk clock.Clock, logger *logging.Logger) *Quarantine {
	return &Quarantine{dir: dir, clock: clk, logger: logger}
}

// MoveToQuarantine moves a file to the quarantine directory.
func (q *Quarantine) MoveToQuarantine(srcPath, reason string) (string, error) {
	if err := os.MkdirAll(q.dir, 0o755); err != nil {
		return "", fmt.Errorf("create quarantine dir: %w", err)
	}

	base := filepath.Base(srcPath)
	ts := q.clock.Now().Format("20060102-150405")
	dstPath := filepath.Join(q.dir, fmt.Sprintf("%s-%s", ts, base))

	// Try rename first (fast, same filesystem)
	if err := os.Rename(srcPath, dstPath); err != nil {
		// Fall back to copy + delete
		data, errRead := os.ReadFile(srcPath)
		if errRead != nil {
			return "", fmt.Errorf("read source for quarantine: %w", errRead)
		}
		if errWrite := os.WriteFile(dstPath, data, 0o644); errWrite != nil {
			return "", fmt.Errorf("write quarantine: %w", errWrite)
		}
		os.Remove(srcPath)
	}

	// Write a reason file alongside
	reasonPath := dstPath + ".reason"
	_ = os.WriteFile(reasonPath, []byte(fmt.Sprintf("quarantined at %s\nreason: %s\n",
		q.clock.Now().Format(time.RFC3339), reason)), 0o644)

	q.logger.Warn().Str("src", srcPath).Str("dst", dstPath).
		Str("reason", reason).Msg("file quarantined")
	return dstPath, nil
}

// ListQuarantined returns all files in the quarantine directory.
func (q *Quarantine) ListQuarantined() ([]string, error) {
	entries, err := os.ReadDir(q.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("list quarantine: %w", err)
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if filepath.Ext(entry.Name()) == ".reason" {
			continue
		}
		files = append(files, filepath.Join(q.dir, entry.Name()))
	}
	return files, nil
}

// RestoreFromQuarantine moves a file back to the delivery directory.
func (q *Quarantine) RestoreFromQuarantine(filename, deliveryDir string) error {
	src := filepath.Join(q.dir, filename)
	dst := filepath.Join(deliveryDir, filename)
	if err := os.Rename(src, dst); err != nil {
		return fmt.Errorf("restore from quarantine: %w", err)
	}
	// Clean up reason file
	os.Remove(src + ".reason")
	q.logger.Info().Str("file", filename).Msg("restored from quarantine")
	return nil
}

// PurgeQuarantine removes files older than the given duration.
func (q *Quarantine) PurgeQuarantine(olderThan time.Duration) (int, error) {
	files, err := q.ListQuarantined()
	if err != nil {
		return 0, err
	}
	count := 0
	now := q.clock.Now()
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) > olderThan {
			os.Remove(f)
			os.Remove(f + ".reason")
			count++
		}
	}
	return count, nil
}

// Dir returns the quarantine directory path.
func (q *Quarantine) Dir() string { return q.dir }
