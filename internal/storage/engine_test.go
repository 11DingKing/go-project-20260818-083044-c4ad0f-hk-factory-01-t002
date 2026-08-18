package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func tempDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("portops-test-%d-%d", time.Now().UnixNano(), os.Getpid()))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func openTestEngine(t *testing.T, syncMode bool) *Engine {
	t.Helper()
	dir := tempDir(t)
	e, err := Open(dir, syncMode, nil)
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

func TestEngine_PutAndGet(t *testing.T) {
	e := openTestEngine(t, false)

	indices := map[string]string{"ship": "MSC-Oscar", "status": "active"}
	err := e.Put("arrivals", "arr-001", []byte(`{"ship":"MSC-Oscar"}`), indices)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}

	val, err := e.Get("arrivals", "arr-001")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if string(val) != `{"ship":"MSC-Oscar"}` {
		t.Fatalf("unexpected value: %s", string(val))
	}
}

func TestEngine_GetNotFound(t *testing.T) {
	e := openTestEngine(t, false)

	// Create collection by putting a record first
	_ = e.Put("arrivals", "placeholder", []byte("data"), nil)
	_ = e.Delete("arrivals", "placeholder")

	_, err := e.Get("arrivals", "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent key")
	}

	var notFound *ErrKeyNotFound
	if !errorsAs(err, &notFound) {
		t.Fatalf("expected ErrKeyNotFound, got %T: %v", err, err)
	}
}

func TestEngine_Delete(t *testing.T) {
	e := openTestEngine(t, false)

	indices := map[string]string{"ship": "test"}
	_ = e.Put("arrivals", "arr-del", []byte(`{"ship":"test"}`), indices)

	err := e.Delete("arrivals", "arr-del")
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, err = e.Get("arrivals", "arr-del")
	if err == nil {
		t.Fatal("expected error after delete")
	}
}

func TestEngine_QueryBySecondaryIndex(t *testing.T) {
	e := openTestEngine(t, false)

	for i := 0; i < 5; i++ {
		key := fmt.Sprintf("bill-%03d", i)
		indices := map[string]string{
			"ship_op": "operator-1",
			"status":  "pending_review",
		}
		_ = e.Put("bills", key, []byte(fmt.Sprintf(`{"id":"%s"}`, key)), indices)
	}

	// Also add bills with different operator
	for i := 5; i < 8; i++ {
		key := fmt.Sprintf("bill-%03d", i)
		indices := map[string]string{
			"ship_op": "operator-2",
			"status":  "pending_review",
		}
		_ = e.Put("bills", key, []byte(fmt.Sprintf(`{"id":"%s"}`, key)), indices)
	}

	result, err := e.Query("bills", QueryOpts{
		IndexName:  "ship_op",
		IndexValue: "operator-1",
		Limit:      10,
	})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(result.Records) != 5 {
		t.Fatalf("expected 5 records, got %d", len(result.Records))
	}

	// Query for operator-2
	result, _ = e.Query("bills", QueryOpts{
		IndexName:  "ship_op",
		IndexValue: "operator-2",
		Limit:      10,
	})
	if len(result.Records) != 3 {
		t.Fatalf("expected 3 records for operator-2, got %d", len(result.Records))
	}
}

func TestEngine_QueryPagination(t *testing.T) {
	e := openTestEngine(t, false)

	total := 55
	for i := 0; i < total; i++ {
		key := fmt.Sprintf("item-%03d", i)
		_ = e.Put("items", key, []byte(key), nil)
	}

	// First page
	result, err := e.Query("items", QueryOpts{Limit: 10})
	if err != nil {
		t.Fatalf("Query page 1: %v", err)
	}
	if len(result.Records) != 10 {
		t.Fatalf("expected 10 records, got %d", len(result.Records))
	}
	if !result.HasMore {
		t.Fatal("expected HasMore=true")
	}

	// Second page with cursor
	result, _ = e.Query("items", QueryOpts{Limit: 10, Cursor: result.NextCursor})
	if len(result.Records) != 10 {
		t.Fatalf("expected 10 records page 2, got %d", len(result.Records))
	}

	// Last page
	lastCursor := result.NextCursor
	for result.HasMore {
		result, _ = e.Query("items", QueryOpts{Limit: 10, Cursor: result.NextCursor})
		lastCursor = result.NextCursor
	}
	_ = lastCursor

	if len(result.Records) != total%10 {
		t.Fatalf("expected %d records on last page, got %d", total%10, len(result.Records))
	}
	if result.HasMore {
		t.Fatal("expected HasMore=false on last page")
	}
}

func TestEngine_QueryPrefix(t *testing.T) {
	e := openTestEngine(t, false)

	_ = e.Put("items", "prefix-a-1", []byte("a1"), nil)
	_ = e.Put("items", "prefix-a-2", []byte("a2"), nil)
	_ = e.Put("items", "prefix-b-1", []byte("b1"), nil)

	result, _ := e.Query("items", QueryOpts{Prefix: "prefix-a-", Limit: 100})
	if len(result.Records) != 2 {
		t.Fatalf("expected 2 records with prefix-a-, got %d", len(result.Records))
	}
}

func TestEngine_Count(t *testing.T) {
	e := openTestEngine(t, false)

	for i := 0; i < 10; i++ {
		_ = e.Put("test", fmt.Sprintf("k-%d", i), []byte("v"), nil)
	}

	if e.Count("test") != 10 {
		t.Fatalf("expected count 10, got %d", e.Count("test"))
	}
}

func TestEngine_Collections(t *testing.T) {
	e := openTestEngine(t, false)

	_ = e.Put("col1", "k1", []byte("v1"), nil)
	_ = e.Put("col2", "k2", []byte("v2"), nil)
	_ = e.Put("col3", "k3", []byte("v3"), nil)

	cols := e.Collections()
	if len(cols) != 3 {
		t.Fatalf("expected 3 collections, got %d", len(cols))
	}
}

func TestEngine_PutWithTTL(t *testing.T) {
	e := openTestEngine(t, false)

	pastExpiry := time.Now().Add(-1 * time.Hour).Unix()
	err := e.PutWithTTL("test", "ttl-key", []byte("data"), nil, pastExpiry)
	if err != nil {
		t.Fatalf("PutWithTTL: %v", err)
	}

	// Record exists in storage before compaction
	_, err = e.Get("test", "ttl-key")
	if err != nil {
		t.Fatalf("expected to get record before compaction: %v", err)
	}

	// Run compaction to remove expired
	_, err = e.Compact(time.Now())
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}

	// Record should be removed
	_, err = e.Get("test", "ttl-key")
	if err == nil {
		t.Fatal("expected error for expired record after compaction")
	}
}

func TestEngine_SequenceIncreases(t *testing.T) {
	e := openTestEngine(t, false)

	seq1 := e.Seq()
	_ = e.Put("test", "k1", []byte("v1"), nil)
	seq2 := e.Seq()
	_ = e.Put("test", "k2", []byte("v2"), nil)
	seq3 := e.Seq()

	if seq2 <= seq1 {
		t.Fatalf("seq did not increase: %d → %d", seq1, seq2)
	}
	if seq3 <= seq2 {
		t.Fatalf("seq did not increase: %d → %d", seq2, seq3)
	}
}

func TestEngine_ConcurrentPut(t *testing.T) {
	e := openTestEngine(t, false)

	var wg sync.WaitGroup
	errCh := make(chan error, 20)

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			key := fmt.Sprintf("conc-%d", n)
			err := e.Put("concurrent", key, []byte(fmt.Sprintf("val-%d", n)), nil)
			if err != nil {
				errCh <- err
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent put error: %v", err)
		}
	}

	if e.Count("concurrent") != 20 {
		t.Fatalf("expected 20 records, got %d", e.Count("concurrent"))
	}
}

func TestEngine_ExportAll(t *testing.T) {
	e := openTestEngine(t, false)

	_ = e.Put("test", "k1", []byte("v1"), map[string]string{"idx": "a"})
	_ = e.Put("test", "k2", []byte("v2"), map[string]string{"idx": "b"})

	data, err := e.ExportAll()
	if err != nil {
		t.Fatalf("ExportAll: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("export data is empty")
	}
}

func TestEngine_GetRecord(t *testing.T) {
	e := openTestEngine(t, false)

	indices := map[string]string{"ship": "test"}
	_ = e.Put("arrivals", "arr-1", []byte(`{"name":"test"}`), indices)

	rec, err := e.GetRecord("arrivals", "arr-1")
	if err != nil {
		t.Fatalf("GetRecord: %v", err)
	}
	if rec.Key != "arr-1" {
		t.Fatalf("unexpected key: %s", rec.Key)
	}
	if rec.Indices["ship"] != "test" {
		t.Fatalf("unexpected index value: %s", rec.Indices["ship"])
	}
}

func TestEngine_UpdateRecord(t *testing.T) {
	e := openTestEngine(t, false)

	_ = e.Put("test", "k1", []byte("v1"), map[string]string{"status": "draft"})
	_ = e.Put("test", "k1", []byte("v2"), map[string]string{"status": "active"})

	val, _ := e.Get("test", "k1")
	if string(val) != "v2" {
		t.Fatalf("expected v2, got %s", string(val))
	}

	// Old index should be cleaned up
	result, _ := e.Query("test", QueryOpts{
		IndexName: "status", IndexValue: "draft", Limit: 10,
	})
	if len(result.Records) != 0 {
		t.Fatalf("expected 0 records with old index, got %d", len(result.Records))
	}

	// New index should work
	result, _ = e.Query("test", QueryOpts{
		IndexName: "status", IndexValue: "active", Limit: 10,
	})
	if len(result.Records) != 1 {
		t.Fatalf("expected 1 record with new index, got %d", len(result.Records))
	}
}

func TestEngine_Stats(t *testing.T) {
	e := openTestEngine(t, false)

	for i := 0; i < 5; i++ {
		_ = e.Put("col1", fmt.Sprintf("k%d", i), []byte("v"), nil)
	}
	for i := 0; i < 3; i++ {
		_ = e.Put("col2", fmt.Sprintf("k%d", i), []byte("v"), nil)
	}

	stats := e.Stats()
	if stats.TotalRecords != 8 {
		t.Fatalf("expected 8 total records, got %d", stats.TotalRecords)
	}
	if stats.Collections["col1"] != 5 {
		t.Fatalf("expected 5 in col1, got %d", stats.Collections["col1"])
	}
}

// errorsAs is a helper for testing.
func errorsAs(err error, target any) bool {
	if err == nil {
		return false
	}
	// Simple type assertion for our test types
	switch t := target.(type) {
	case **ErrKeyNotFound:
		if e, ok := err.(*ErrKeyNotFound); ok {
			*t = e
			return true
		}
	case **ErrCollectionNotFound:
		if e, ok := err.(*ErrCollectionNotFound); ok {
			*t = e
			return true
		}
	}
	return false
}
