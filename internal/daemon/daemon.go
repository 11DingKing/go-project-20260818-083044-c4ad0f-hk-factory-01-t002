package daemon

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"portops/internal/clock"
	"portops/internal/config"
	"portops/internal/logging"
	"portops/internal/storage"
)

// Daemon orchestrates background tasks: delivery scanning, snapshotting,
// compaction, and dispute timeout monitoring.
type Daemon struct {
	cfg         *config.Config
	engine      *storage.Engine
	scanner     Scanner
	snapshotter Snapshotter
	compactor   Compactor
	timeoutChk  TimeoutChecker
	clock       clock.Clock
	logger      *logging.Logger
	mu          sync.Mutex
	running     bool
	stopCh      chan struct{}
	wg          sync.WaitGroup
	tasks       []*Task
}

// Scanner is the interface for delivery directory scanning.
type Scanner interface {
	ScanDeliveryDir() (int, error)
}

// Snapshotter takes a storage snapshot.
type Snapshotter interface {
	Snapshot() (*storage.SnapshotMeta, error)
}

// Compactor compacts the storage engine.
type Compactor interface {
	Compact(now time.Time) (*storage.CompactionResult, error)
}

// TimeoutChecker checks for timed-out disputes.
type TimeoutChecker interface {
	CheckDisputeTimeout(timeoutSeconds int) ([]string, error)
}

// New creates a new daemon.
func New(cfg *config.Config, engine *storage.Engine, clk clock.Clock, logger *logging.Logger) *Daemon {
	return &Daemon{
		cfg:    cfg,
		engine: engine,
		clock:  clk,
		logger: logger,
		stopCh: make(chan struct{}),
	}
}

// SetScanner injects the delivery scanner.
func (d *Daemon) SetScanner(s Scanner) { d.scanner = s }

// SetSnapshotter injects the snapshotter (defaults to engine).
func (d *Daemon) SetSnapshotter(s Snapshotter) { d.snapshotter = s }

// SetCompactor injects the compactor (defaults to engine).
func (d *Daemon) SetCompactor(c Compactor) { d.compactor = c }

// SetTimeoutChecker injects the dispute timeout checker.
func (d *Daemon) SetTimeoutChecker(tc TimeoutChecker) { d.timeoutChk = tc }

// Start launches all background tasks.
func (d *Daemon) Start(ctx context.Context) error {
	d.mu.Lock()
	if d.running {
		d.mu.Unlock()
		return fmt.Errorf("daemon already running")
	}
	d.running = true
	d.mu.Unlock()

	// Create checkpoint for crash recovery
	d.writeCheckpoint("starting")

	// Task 1: Delivery directory scanner
	if d.scanner != nil {
		d.tasks = append(d.tasks, NewTask("delivery-scanner",
			time.Duration(d.cfg.Ingest.ScanIntervalSeconds)*time.Second,
			d.scanDeliveryDir))
	}

	// Task 2: Periodic snapshot
	d.snapshotter = d.engine // default
	d.tasks = append(d.tasks, NewTask("snapshot",
		time.Duration(d.cfg.Storage.SnapshotIntervalSeconds)*time.Second,
		d.takeSnapshot))

	// Task 3: Periodic compaction
	d.compactor = d.engine // default
	d.tasks = append(d.tasks, NewTask("compaction",
		time.Duration(d.cfg.Storage.CompactionIntervalSeconds)*time.Second,
		d.runCompaction))

	// Task 4: Dispute timeout checker
	if d.timeoutChk != nil {
		d.tasks = append(d.tasks, NewTask("dispute-timeout",
			60*time.Second, // check every minute
			d.checkDisputeTimeout))
	}

	// Start all tasks
	for _, task := range d.tasks {
		d.wg.Add(1)
		go d.runTask(ctx, task)
	}

	d.logger.Info().Int("tasks", len(d.tasks)).Msg("daemon started")
	return nil
}

func (d *Daemon) runTask(ctx context.Context, task *Task) {
	defer d.wg.Done()
	ticker := d.clock.NewTicker(task.interval)
	defer ticker.Stop()

	d.logger.Info().Str("task", task.name).
		Str("interval", task.interval.String()).Msg("task started")

	for {
		select {
		case <-ctx.Done():
			d.logger.Info().Str("task", task.name).Msg("task stopped (context)")
			return
		case <-d.stopCh:
			d.logger.Info().Str("task", task.name).Msg("task stopped (signal)")
			return
		case <-ticker.Chan():
			if err := task.fn(); err != nil {
				d.logger.Error().Err(err).Str("task", task.name).
					Msg("task execution failed")
			}
		}
	}
}

func (d *Daemon) scanDeliveryDir() error {
	if d.scanner == nil {
		return nil
	}
	n, err := d.scanner.ScanDeliveryDir()
	if err != nil {
		return fmt.Errorf("scan delivery dir: %w", err)
	}
	if n > 0 {
		d.logger.Info().Int("files", n).Msg("delivery scan processed files")
	}
	return nil
}

func (d *Daemon) takeSnapshot() error {
	meta, err := d.snapshotter.Snapshot()
	if err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	d.writeCheckpoint(fmt.Sprintf("snapshot:%d", meta.Seq))
	d.logger.Info().Str("path", meta.Path).Int64("size", meta.Size).
		Msg("snapshot taken")
	return nil
}

func (d *Daemon) runCompaction() error {
	result, err := d.compactor.Compact(d.clock.Now())
	if err != nil {
		return fmt.Errorf("compact: %w", err)
	}
	if result.Compacted {
		d.logger.Info().Int("expired", result.ExpiredRecords).
			Dur("duration", result.Duration).Msg("compaction completed")
	}
	return nil
}

func (d *Daemon) checkDisputeTimeout() error {
	if d.timeoutChk == nil {
		return nil
	}
	timedOut, err := d.timeoutChk.CheckDisputeTimeout(d.cfg.Billing.DisputeTimeoutSeconds)
	if err != nil {
		return fmt.Errorf("check dispute timeout: %w", err)
	}
	if len(timedOut) > 0 {
		d.logger.Warn().Int("count", len(timedOut)).Msg("disputes timed out")
	}
	return nil
}

// Stop gracefully shuts down the daemon.
func (d *Daemon) Stop() {
	d.mu.Lock()
	if !d.running {
		d.mu.Unlock()
		return
	}
	d.running = false
	d.mu.Unlock()

	close(d.stopCh)
	d.wg.Wait()
	d.writeCheckpoint("stopped")
	d.logger.Info().Msg("daemon stopped")
}

// WaitForSignal blocks until a termination signal is received.
func WaitForSignal(logger *logging.Logger) os.Signal {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	sig := <-sigCh
	logger.Info().Str("signal", sig.String()).Msg("received signal")
	return sig
}

// writeCheckpoint records daemon progress for crash recovery.
func (d *Daemon) writeCheckpoint(state string) {
	checkpointPath := d.cfg.Storage.DataDir + "/.daemon-checkpoint"
	content := fmt.Sprintf("%s\n%d\n%s\n", state, d.clock.UnixNow(), time.Now().Format(time.RFC3339))
	_ = os.WriteFile(checkpointPath, []byte(content), 0o644)
}

// ReadCheckpoint reads the last checkpoint (for crash recovery).
func ReadCheckpoint(dataDir string) (string, error) {
	data, err := os.ReadFile(dataDir + "/.daemon-checkpoint")
	if err != nil {
		return "", err
	}
	// Parse first line (state)
	state := ""
	for i, b := range data {
		if b == '\n' {
			state = string(data[:i])
			break
		}
	}
	return state, nil
}

// IsRunning reports whether the daemon is running.
func (d *Daemon) IsRunning() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.running
}

// TaskCount returns the number of registered tasks.
func (d *Daemon) TaskCount() int { return len(d.tasks) }
