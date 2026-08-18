package storage

import (
	"fmt"
	"time"
)

// CompactionResult summarises a compaction pass.
type CompactionResult struct {
	ExpiredRecords int
	Compacted      bool
	SnapshotSeq    uint64
	Duration       time.Duration
}

// Compact removes expired records, takes a fresh snapshot, and truncates the WAL.
// This reclaims space and ensures fast recovery.
func (e *Engine) Compact(now time.Time) (*CompactionResult, error) {
	start := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()

	result := &CompactionResult{}

	// 1. Collect all non-expired records
	var allRecords []*Record
	for _, col := range e.collections {
		for _, rec := range col.all() {
			if rec.IsExpired(now) {
				col.delete(rec.Key)
				result.ExpiredRecords++
			} else {
				allRecords = append(allRecords, rec)
			}
		}
	}

	// 2. Write snapshot
	meta, err := WriteSnapshot(e.dataDir, e.seq, allRecords)
	if err != nil {
		return nil, fmt.Errorf("compaction snapshot: %w", err)
	}
	result.SnapshotSeq = meta.Seq

	// 3. Truncate WAL
	if err := e.wal.Truncate(); err != nil {
		return nil, fmt.Errorf("compaction wal truncate: %w", err)
	}

	// 4. Record compaction in WAL
	_ = e.wal.Append(WALEntry{
		Op:        OpSnapshot,
		Timestamp: now.Unix(),
	})

	// 5. Prune old snapshots
	_ = PruneSnapshots(e.dataDir, 3)

	result.Compacted = true
	result.Duration = time.Since(start)
	return result, nil
}

// CheckExpiry scans for expired records and removes them without full compaction.
func (e *Engine) CheckExpiry(now time.Time) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	count := 0
	for _, col := range e.collections {
		for _, rec := range col.all() {
			if rec.IsExpired(now) {
				col.delete(rec.Key)
				count++
			}
		}
	}
	return count
}

// Stats returns summary statistics about the engine.
func (e *Engine) Stats() EngineStats {
	e.mu.RLock()
	defer e.mu.RUnlock()
	stats := EngineStats{
		Seq:         e.seq,
		Collections: make(map[string]int),
	}
	for name, col := range e.collections {
		stats.Collections[name] = col.count()
		stats.TotalRecords += col.count()
	}
	if size, err := e.wal.Size(); err == nil {
		stats.WALSize = size
	}
	return stats
}

// EngineStats holds engine-level statistics.
type EngineStats struct {
	Seq          uint64         `json:"seq"`
	TotalRecords int            `json:"total_records"`
	Collections  map[string]int `json:"collections"`
	WALSize      int64          `json:"wal_size"`
}
