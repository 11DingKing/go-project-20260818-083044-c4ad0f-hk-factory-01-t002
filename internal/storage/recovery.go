package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// RecoveryResult summarises what happened during crash recovery.
type RecoveryResult struct {
	SnapshotLoaded   bool
	SnapshotSeq      uint64
	WALEntries       int
	AppliedEntries   int
	SkippedTxEntries int
	BadBlocks        int
	Collections      map[string]int
	Duration         time.Duration
}

// Recover loads the latest snapshot and replays the WAL.
// Uncommitted transactions (begin without commit) are discarded.
// Bad blocks (CRC failures) cause replay to stop at that point.
func Recover(dataDir string, clock Clock) (*RecoveryResult, map[string]*Collection, error) {
	start := time.Now()
	result := &RecoveryResult{
		Collections: make(map[string]int),
	}
	collections := make(map[string]*Collection)

	// 1. Load latest snapshot
	snap, err := LatestSnapshot(dataDir)
	if err != nil {
		return nil, nil, fmt.Errorf("find latest snapshot: %w", err)
	}
	if snap != nil {
		sf, err := ReadSnapshot(snap.Path)
		if err != nil {
			return nil, nil, fmt.Errorf("read snapshot: %w", err)
		}
		for _, rec := range sf.Records {
			col := collections[rec.Collection]
			if col == nil {
				col = newCollection(rec.Collection)
				collections[rec.Collection] = col
			}
			col.put(rec)
		}
		result.SnapshotLoaded = true
		result.SnapshotSeq = snap.Seq
	}

	// 2. Replay WAL
	walPath := filepath.Join(dataDir, "wal.log")
	walEntries, badOffsets, err := readWALEntries(walPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, nil, fmt.Errorf("read wal: %w", err)
	}
	result.WALEntries = len(walEntries)
	result.BadBlocks = len(badOffsets)

	// 3. Apply entries, respecting transaction boundaries
	// Track pending transactions: txID -> []WALEntry
	pending := make(map[string][]WALEntry)
	for _, entry := range walEntries {
		// Skip entries that are before or at the snapshot seq
		if snap != nil && entry.Seq <= snap.Seq {
			continue
		}
		switch entry.Op {
		case OpBegin:
			pending[entry.TxID] = []WALEntry{entry}
		case OpCommit:
			entries, ok := pending[entry.TxID]
			if !ok {
				// Commit without begin — could be a single (non-batch) entry that
				// was already applied. Skip.
				continue
			}
			// Apply all pending entries for this transaction
			for _, e := range entries {
				if e.Op == OpPut {
					applyPut(collections, &e)
					result.AppliedEntries++
				} else if e.Op == OpDelete {
					applyDelete(collections, &e)
					result.AppliedEntries++
				}
			}
			delete(pending, entry.TxID)
		case OpPut, OpDelete:
			if entry.TxID != "" {
				// Part of a batch — buffer until commit
				pending[entry.TxID] = append(pending[entry.TxID], entry)
			} else {
				// Single (non-batch) entry — apply directly
				if entry.Op == OpPut {
					applyPut(collections, &entry)
					result.AppliedEntries++
				} else if entry.Op == OpDelete {
					applyDelete(collections, &entry)
					result.AppliedEntries++
				}
			}
		case OpSnapshot:
			// Marker — no-op, snapshot already loaded
		case OpTTLExpire:
			applyDelete(collections, &entry)
			result.AppliedEntries++
		}
	}

	// 4. Discard uncommitted transactions
	for txID, entries := range pending {
		result.SkippedTxEntries += len(entries)
		_ = txID
		_ = entries
	}

	// 5. Expire TTL records
	now := time.Now()
	if clock != nil {
		now = clock.Now()
	}
	for _, col := range collections {
		for _, rec := range col.all() {
			if rec.IsExpired(now) {
				col.delete(rec.Key)
			}
		}
	}

	// 6. Count collections
	for name, col := range collections {
		result.Collections[name] = col.count()
	}
	result.Duration = time.Since(start)
	return result, collections, nil
}

func readWALEntries(path string) ([]WALEntry, []int64, error) {
	w, err := OpenWAL(path, false)
	if err != nil {
		return nil, nil, err
	}
	defer w.Close()
	return w.ReadAll()
}

func applyPut(collections map[string]*Collection, entry *WALEntry) {
	col := collections[entry.Collection]
	if col == nil {
		col = newCollection(entry.Collection)
		collections[entry.Collection] = col
	}
	rec := &Record{
		Collection: entry.Collection,
		Key:        entry.Key,
		Value:      entry.Value,
		Indices:    entry.Indices,
		SchemaVer:  entry.SchemaVer,
		CreatedAt:  entry.Timestamp,
		UpdatedAt:  int64(entry.Seq),
		ExpiresAt:  entry.ExpiresAt,
	}
	col.put(rec)
}

func applyDelete(collections map[string]*Collection, entry *WALEntry) {
	col := collections[entry.Collection]
	if col != nil {
		col.delete(entry.Key)
	}
}
