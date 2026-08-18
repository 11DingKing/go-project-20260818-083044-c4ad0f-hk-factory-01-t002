package storage

import (
	"fmt"
	"sync"
	"testing"
)

// TestBatch_Commit verifies that a batch transaction commits all operations atomically.
func TestBatch_Commit(t *testing.T) {
	e := openTestEngine(t, true)

	batch := e.NewBatch()
	batch.Put("arrivals", "arr-1", []byte(`{"ship":"A"}`), map[string]string{"ship": "A"})
	batch.Put("arrivals", "arr-2", []byte(`{"ship":"B"}`), map[string]string{"ship": "B"})
	batch.Put("bills", "bill-1", []byte(`{"amount":"100"}`), map[string]string{"status": "draft"})
	batch.Delete("arrivals", "old-key")

	err := batch.Commit()
	if err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Verify all puts applied
	if e.Count("arrivals") != 2 {
		t.Fatalf("expected 2 arrivals, got %d", e.Count("arrivals"))
	}
	if e.Count("bills") != 1 {
		t.Fatalf("expected 1 bill, got %d", e.Count("bills"))
	}

	// Verify delete applied (old-key was never created, so delete is no-op)
	val, _ := e.Get("arrivals", "arr-1")
	if string(val) != `{"ship":"A"}` {
		t.Fatalf("unexpected value: %s", string(val))
	}
}

// TestBatch_Rollback verifies that rollback discards all operations.
func TestBatch_Rollback(t *testing.T) {
	e := openTestEngine(t, true)

	// Pre-populate
	_ = e.Put("data", "existing", []byte("v1"), nil)

	batch := e.NewBatch()
	batch.Put("data", "new1", []byte("v2"), nil)
	batch.Put("data", "new2", []byte("v3"), nil)
	batch.Delete("data", "existing")

	// Rollback — nothing should change
	batch.Rollback()

	// Verify nothing was written
	if e.Count("data") != 1 {
		t.Fatalf("expected 1 record after rollback, got %d", e.Count("data"))
	}

	// Verify existing record is still there
	val, err := e.Get("data", "existing")
	if err != nil {
		t.Fatalf("existing record should still exist: %v", err)
	}
	if string(val) != "v1" {
		t.Fatalf("unexpected value: %s", string(val))
	}

	// Verify new records were NOT created
	_, err = e.Get("data", "new1")
	if err == nil {
		t.Fatal("new1 should not exist after rollback")
	}
}

// TestBatch_TransactionSurvivesRestart verifies that a committed batch
// survives a restart.
func TestBatch_TransactionSurvivesRestart(t *testing.T) {
	dir := tempDir(t)

	e, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	batch := e.NewBatch()
	for i := 0; i < 10; i++ {
		batch.Put("items", fmt.Sprintf("item-%d", i), []byte(fmt.Sprintf("val-%d", i)),
			map[string]string{"batch": "tx1"})
	}
	if err := batch.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	e.Close()

	// Reopen
	e2, err := Open(dir, true, nil)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer e2.Close()

	if e2.Count("items") != 10 {
		t.Fatalf("expected 10 items after restart, got %d", e2.Count("items"))
	}

	// Verify index survived
	result, _ := e2.Query("items", QueryOpts{
		IndexName: "batch", IndexValue: "tx1", Limit: 100,
	})
	if len(result.Records) != 10 {
		t.Fatalf("expected 10 records in index, got %d", len(result.Records))
	}
}

// TestBatch_EmptyCommit verifies that an empty batch commits without error.
func TestBatch_EmptyCommit(t *testing.T) {
	e := openTestEngine(t, false)

	batch := e.NewBatch()
	err := batch.Commit()
	if err != nil {
		t.Fatalf("empty commit should not error: %v", err)
	}
}

// TestBatch_DoubleCommit verifies that a closed batch cannot be re-committed.
func TestBatch_DoubleCommit(t *testing.T) {
	e := openTestEngine(t, false)

	batch := e.NewBatch()
	batch.Put("test", "k1", []byte("v1"), nil)

	_ = batch.Commit()
	err := batch.Commit()
	if err == nil {
		t.Fatal("expected error on double commit")
	}
}

// TestBatch_ConcurrentTransactions verifies that concurrent batches
// don't interfere with each other.
func TestBatch_ConcurrentTransactions(t *testing.T) {
	e := openTestEngine(t, true)

	var wg sync.WaitGroup
	errCh := make(chan error, 10)

	for n := 0; n < 10; n++ {
		wg.Add(1)
		go func(txNum int) {
			defer wg.Done()
			batch := e.NewBatch()
			for i := 0; i < 10; i++ {
				key := fmt.Sprintf("tx%d-item%d", txNum, i)
				batch.Put("concurrent", key, []byte(fmt.Sprintf("val-%d-%d", txNum, i)),
					map[string]string{"tx": fmt.Sprintf("tx%d", txNum)})
			}
			if err := batch.Commit(); err != nil {
				errCh <- err
			}
		}(n)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent batch error: %v", err)
		}
	}

	if e.Count("concurrent") != 100 {
		t.Fatalf("expected 100 records, got %d", e.Count("concurrent"))
	}

	// Verify each transaction's records
	for n := 0; n < 10; n++ {
		result, _ := e.Query("concurrent", QueryOpts{
			IndexName: "tx", IndexValue: fmt.Sprintf("tx%d", n), Limit: 100,
		})
		if len(result.Records) != 10 {
			t.Fatalf("expected 10 records for tx%d, got %d", n, len(result.Records))
		}
	}
}

// TestBatch_MixedOperations verifies put + delete in same batch.
func TestBatch_MixedOperations(t *testing.T) {
	e := openTestEngine(t, true)

	// Pre-populate
	_ = e.Put("data", "keep", []byte("keep-val"), nil)
	_ = e.Put("data", "delete-me", []byte("delete-val"), nil)

	batch := e.NewBatch()
	batch.Put("data", "new1", []byte("new-val"), nil)
	batch.Delete("data", "delete-me")
	batch.Put("data", "new2", []byte("new-val-2"), nil)

	if err := batch.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Verify
	if e.Count("data") != 3 {
		t.Fatalf("expected 3 records (keep + new1 + new2), got %d", e.Count("data"))
	}

	_, err := e.Get("data", "delete-me")
	if err == nil {
		t.Fatal("delete-me should have been deleted")
	}

	_, err = e.Get("data", "new1")
	if err != nil {
		t.Fatalf("new1 should exist: %v", err)
	}
}

// TestBatch_OpCount verifies the operation counter.
func TestBatch_OpCount(t *testing.T) {
	e := openTestEngine(t, false)

	batch := e.NewBatch()
	if batch.OpCount() != 0 {
		t.Fatalf("expected 0 ops, got %d", batch.OpCount())
	}

	batch.Put("test", "k1", []byte("v1"), nil)
	batch.Put("test", "k2", []byte("v2"), nil)
	batch.Delete("test", "k3")

	if batch.OpCount() != 3 {
		t.Fatalf("expected 3 ops, got %d", batch.OpCount())
	}
}

// TestBatch_PutWithExpiry verifies TTL in batch operations.
func TestBatch_PutWithExpiry(t *testing.T) {
	e := openTestEngine(t, true)

	pastExpiry := int64(1) // epoch 1 = definitely expired

	batch := e.NewBatch()
	batch.PutWithExpiry("test", "expired", []byte("data"), nil, pastExpiry)
	batch.Put("test", "permanent", []byte("data"), nil)

	_ = batch.Commit()

	// Both should exist before compaction
	if e.Count("test") != 2 {
		t.Fatalf("expected 2 records, got %d", e.Count("test"))
	}
}
