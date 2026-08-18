package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestRecovery_RestartAndRecover verifies that data persists across
// engine restart. This tests the crash recovery path: snapshot + WAL replay.
func TestRecovery_RestartAndRecover(t *testing.T) {
	dir := tempDir(t)

	// Phase 1: Write data and close engine
	e1, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}

	for i := 0; i < 10; i++ {
		key := fmt.Sprintf("arrival-%03d", i)
		indices := map[string]string{
			"ship":   fmt.Sprintf("ship-%d", i%3),
			"status": "registered",
		}
		_ = e1.Put("arrivals", key, []byte(fmt.Sprintf(`{"id":"%s"}`, key)), indices)
	}

	// Take a snapshot
	_, err = e1.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	// Write more data after snapshot (will be in WAL)
	for i := 10; i < 15; i++ {
		key := fmt.Sprintf("arrival-%03d", i)
		_ = e1.Put("arrivals", key, []byte(fmt.Sprintf(`{"id":"%s"}`, key)), nil)
	}

	e1.Close()

	// Phase 2: Reopen and verify all data is recovered
	e2, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("reopen engine: %v", err)
	}
	defer e2.Close()

	// Check all 15 records are present
	if e2.Count("arrivals") != 15 {
		t.Fatalf("expected 15 records after recovery, got %d", e2.Count("arrivals"))
	}

	// Check specific records
	for i := 0; i < 15; i++ {
		key := fmt.Sprintf("arrival-%03d", i)
		_, err := e2.Get("arrivals", key)
		if err != nil {
			t.Fatalf("record %s not recovered: %v", key, err)
		}
	}

	// Verify secondary indices survived recovery
	result, err := e2.Query("arrivals", QueryOpts{
		IndexName:  "ship",
		IndexValue: "ship-0",
		Limit:      100,
	})
	if err != nil {
		t.Fatalf("query index after recovery: %v", err)
	}
	expected := 4 // indices 0, 3, 6, 9 have ship-0
	if len(result.Records) != expected {
		t.Fatalf("expected %d records with ship-0, got %d", expected, len(result.Records))
	}
}

// TestRecovery_PersistAcrossSnapshot verifies that snapshot + WAL truncation
// preserves all data.
func TestRecovery_PersistAcrossSnapshot(t *testing.T) {
	dir := tempDir(t)

	e, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	// Write initial data
	for i := 0; i < 20; i++ {
		_ = e.Put("data", fmt.Sprintf("k%d", i), []byte(fmt.Sprintf("v%d", i)), nil)
	}

	// Take snapshot (truncates WAL)
	_, _ = e.Snapshot()

	// Write more data
	for i := 20; i < 30; i++ {
		_ = e.Put("data", fmt.Sprintf("k%d", i), []byte(fmt.Sprintf("v%d", i)), nil)
	}

	// Take another snapshot
	_, _ = e.Snapshot()

	e.Close()

	// Reopen and verify
	e2, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer e2.Close()

	if e2.Count("data") != 30 {
		t.Fatalf("expected 30 records, got %d", e2.Count("data"))
	}

	// Verify random record
	val, err := e2.Get("data", "k25")
	if err != nil {
		t.Fatalf("get k25: %v", err)
	}
	if string(val) != "v25" {
		t.Fatalf("expected v25, got %s", string(val))
	}
}

// TestRecovery_ReplayAfterCrash simulates a crash by closing without snapshot
// and verifying WAL replay recovers the data.
func TestRecovery_ReplayAfterCrash(t *testing.T) {
	dir := tempDir(t)

	e, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	_ = e.Put("bills", "bill-1", []byte(`{"amount":"100.00"}`),
		map[string]string{"status": "draft"})

	// Take snapshot to have a recovery base
	_, _ = e.Snapshot()

	// Write more without snapshot (simulating crash before next snapshot)
	_ = e.Put("bills", "bill-2", []byte(`{"amount":"200.00"}`),
		map[string]string{"status": "pending_review"})
	_ = e.Put("bills", "bill-3", []byte(`{"amount":"300.00"}`),
		map[string]string{"status": "confirmed"})

	// Don't close gracefully — just reopen (simulating crash)
	// In practice, the WAL data is already synced to disk
	e.wal.Close()
	e.Close()

	// Reopen — recovery should replay WAL entries
	e2, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("reopen after crash: %v", err)
	}
	defer e2.Close()

	// All 3 bills should be recovered
	if e2.Count("bills") != 3 {
		t.Fatalf("expected 3 bills after crash recovery, got %d", e2.Count("bills"))
	}

	// Verify the post-snapshot bill exists
	val, err := e2.Get("bills", "bill-3")
	if err != nil {
		t.Fatalf("bill-3 not recovered: %v", err)
	}
	if string(val) != `{"amount":"300.00"}` {
		t.Fatalf("unexpected value: %s", string(val))
	}
}

// TestRecovery_DeleteSurvivesRestart verifies that deletes persist.
func TestRecovery_DeleteSurvivesRestart(t *testing.T) {
	dir := tempDir(t)

	e, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	_ = e.Put("items", "k1", []byte("v1"), nil)
	_ = e.Put("items", "k2", []byte("v2"), nil)
	_ = e.Delete("items", "k1")

	_, _ = e.Snapshot()
	e.Close()

	e2, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer e2.Close()

	if e2.Count("items") != 1 {
		t.Fatalf("expected 1 item (k2), got %d", e2.Count("items"))
	}

	_, err = e2.Get("items", "k1")
	if err == nil {
		t.Fatal("k1 should have been deleted")
	}
}

// TestRecovery_BadBlockIsolation verifies that corrupt WAL entries
// are isolated and valid entries before corruption are recovered.
func TestRecovery_BadBlockIsolation(t *testing.T) {
	dir := tempDir(t)

	e, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	// Write valid entries
	_ = e.Put("test", "k1", []byte("v1"), nil)
	_ = e.Put("test", "k2", []byte("v2"), nil)

	e.Close()

	// Corrupt the WAL file by appending garbage
	walPath := filepath.Join(dir, "wal.log")
	f, err := os.OpenFile(walPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open wal for corruption: %v", err)
	}
	_, _ = f.Write([]byte("CORRUPT_GARBAGE_DATA_HERE"))
	f.Close()

	// Reopen — should recover valid entries and stop at corruption
	e2, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("reopen with corruption: %v", err)
	}
	defer e2.Close()

	// At least k1 and k2 should be recovered (before corruption)
	val, err := e2.Get("test", "k1")
	if err != nil {
		t.Fatalf("k1 not recovered: %v", err)
	}
	if string(val) != "v1" {
		t.Fatalf("expected v1, got %s", string(val))
	}
}

// TestRecovery_SnapshotFiles verifies snapshot files are created correctly.
func TestRecovery_SnapshotFiles(t *testing.T) {
	dir := tempDir(t)

	e, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer e.Close()

	_ = e.Put("data", "k1", []byte("v1"), nil)
	_ = e.Put("data", "k2", []byte("v2"), nil)

	meta, err := e.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	if meta.Seq == 0 {
		t.Fatal("snapshot seq should not be 0")
	}
	if meta.Path == "" {
		t.Fatal("snapshot path should not be empty")
	}

	// Verify file exists
	if _, err := os.Stat(meta.Path); err != nil {
		t.Fatalf("snapshot file not found: %v", err)
	}

	// Verify snapshot can be read
	sf, err := ReadSnapshot(meta.Path)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if len(sf.Records) != 2 {
		t.Fatalf("expected 2 records in snapshot, got %d", len(sf.Records))
	}
}

// TestRecovery_PruneSnapshots verifies old snapshots are pruned.
func TestRecovery_PruneSnapshots(t *testing.T) {
	dir := tempDir(t)

	e, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer e.Close()

	// Create multiple snapshots
	for i := 0; i < 5; i++ {
		_ = e.Put("data", fmt.Sprintf("k%d", i), []byte("v"), nil)
		_, _ = e.Snapshot()
	}

	// Prune to keep only 3
	_ = PruneSnapshots(dir, 3)

	metas, _ := ListSnapshots(dir)
	if len(metas) > 3 {
		t.Fatalf("expected at most 3 snapshots after prune, got %d", len(metas))
	}
}

// TestRecovery_CompactionRemovesExpired verifies compaction removes TTL records.
func TestRecovery_CompactionRemovesExpired(t *testing.T) {
	dir := tempDir(t)

	e, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer e.Close()

	pastExpiry := time.Now().Add(-1 * time.Hour).Unix()
	futureExpiry := time.Now().Add(1 * time.Hour).Unix()

	_ = e.PutWithTTL("test", "expired", []byte("data1"), nil, pastExpiry)
	_ = e.PutWithTTL("test", "alive", []byte("data2"), nil, futureExpiry)
	_ = e.Put("test", "permanent", []byte("data3"), nil)

	result, err := e.Compact(time.Now())
	if err != nil {
		t.Fatalf("compact: %v", err)
	}

	if result.ExpiredRecords != 1 {
		t.Fatalf("expected 1 expired record, got %d", result.ExpiredRecords)
	}

	// Verify expired is gone
	_, err = e.Get("test", "expired")
	if err == nil {
		t.Fatal("expired record should have been removed")
	}

	// Verify others survive
	_, err = e.Get("test", "alive")
	if err != nil {
		t.Fatalf("alive record should exist: %v", err)
	}
	_, err = e.Get("test", "permanent")
	if err != nil {
		t.Fatalf("permanent record should exist: %v", err)
	}
}

// TestRecovery_CheckExpiry verifies on-demand expiry check.
func TestRecovery_CheckExpiry(t *testing.T) {
	dir := tempDir(t)

	e, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer e.Close()

	pastExpiry := time.Now().Add(-1 * time.Hour).Unix()
	_ = e.PutWithTTL("test", "expired", []byte("data"), nil, pastExpiry)
	_ = e.Put("test", "alive", []byte("data"), nil)

	count := e.CheckExpiry(time.Now())
	if count != 1 {
		t.Fatalf("expected 1 expired, got %d", count)
	}

	_, err = e.Get("test", "expired")
	if err == nil {
		t.Fatal("expired record should be removed")
	}
}

// TestRecovery_IncrementalExport verifies incremental export.
func TestRecovery_IncrementalExport(t *testing.T) {
	dir := tempDir(t)

	e, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer e.Close()

	_ = e.Put("data", "k1", []byte("v1"), nil)
	_ = e.Put("data", "k2", []byte("v2"), nil)

	path, err := e.ExportIncrementalSince(0)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if path == "" {
		t.Fatal("export path should not be empty")
	}

	// Verify file exists
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("export file not found: %v", err)
	}
}
