package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Engine is the self-built storage engine.
// It combines an in-memory index with a write-ahead log for durability,
// periodic snapshots for fast recovery, and compaction for space reclamation.
type Engine struct {
	mu          sync.RWMutex
	dataDir     string
	wal         *WAL
	collections map[string]*Collection
	seq         uint64
	clock       Clock
	closed      bool
	snapshotMu  sync.Mutex
}

// Open creates or opens an engine at the given data directory.
// On open, it recovers from the latest snapshot + WAL replay.
func Open(dataDir string, syncMode bool, clock Clock) (*Engine, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	walPath := filepath.Join(dataDir, "wal.log")
	wal, err := OpenWAL(walPath, syncMode)
	if err != nil {
		return nil, fmt.Errorf("open wal: %w", err)
	}

	e := &Engine{
		dataDir:     dataDir,
		wal:         wal,
		collections: make(map[string]*Collection),
		clock:       clock,
	}

	// Recover from snapshot + WAL
	result, collections, err := Recover(dataDir, clock)
	if err != nil {
		wal.Close()
		return nil, fmt.Errorf("recover: %w", err)
	}
	e.collections = collections
	if result.SnapshotLoaded {
		e.seq = result.SnapshotSeq
	}
	if wal.Seq() > e.seq {
		e.seq = wal.Seq()
	}

	return e, nil
}

// Put stores a key-value pair in a collection with optional secondary indices.
func (e *Engine) Put(collection, key string, value []byte, indices map[string]string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return fmt.Errorf("engine closed")
	}

	entry := WALEntry{
		Op:         OpPut,
		Collection: collection,
		Key:        key,
		Value:      value,
		Indices:    indices,
		SchemaVer:  1,
		Timestamp:  time.Now().Unix(),
	}
	if err := e.wal.Append(entry); err != nil {
		return fmt.Errorf("wal append: %w", err)
	}

	col := e.collections[collection]
	if col == nil {
		col = newCollection(collection)
		e.collections[collection] = col
	}
	rec := &Record{
		Collection: collection,
		Key:        key,
		Value:      value,
		Indices:    indices,
		SchemaVer:  1,
		CreatedAt:  time.Now().Unix(),
		UpdatedAt:  int64(e.wal.Seq()),
	}
	col.put(rec)
	e.seq = e.wal.Seq()
	return nil
}

// PutWithTTL stores a key-value pair that expires at the given time.
func (e *Engine) PutWithTTL(collection, key string, value []byte, indices map[string]string, expiresAt int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return fmt.Errorf("engine closed")
	}

	entry := WALEntry{
		Op:         OpPut,
		Collection: collection,
		Key:        key,
		Value:      value,
		Indices:    indices,
		SchemaVer:  1,
		ExpiresAt:  expiresAt,
		Timestamp:  time.Now().Unix(),
	}
	if err := e.wal.Append(entry); err != nil {
		return fmt.Errorf("wal append: %w", err)
	}

	col := e.collections[collection]
	if col == nil {
		col = newCollection(collection)
		e.collections[collection] = col
	}
	rec := &Record{
		Collection: collection,
		Key:        key,
		Value:      value,
		Indices:    indices,
		SchemaVer:  1,
		CreatedAt:  time.Now().Unix(),
		UpdatedAt:  int64(e.wal.Seq()),
		ExpiresAt:  expiresAt,
	}
	col.put(rec)
	e.seq = e.wal.Seq()
	return nil
}

// Get retrieves a value by collection and key.
func (e *Engine) Get(collection, key string) ([]byte, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	col := e.collections[collection]
	if col == nil {
		return nil, &ErrCollectionNotFound{Name: collection}
	}
	rec, ok := col.get(key)
	if !ok {
		return nil, &ErrKeyNotFound{Collection: collection, Key: key}
	}
	return rec.Value, nil
}

// GetRecord retrieves the full record (including indices) by key.
func (e *Engine) GetRecord(collection, key string) (*Record, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	col := e.collections[collection]
	if col == nil {
		return nil, &ErrCollectionNotFound{Name: collection}
	}
	rec, ok := col.get(key)
	if !ok {
		return nil, &ErrKeyNotFound{Collection: collection, Key: key}
	}
	return rec, nil
}

// Delete removes a key from a collection.
func (e *Engine) Delete(collection, key string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return fmt.Errorf("engine closed")
	}

	entry := WALEntry{
		Op:         OpDelete,
		Collection: collection,
		Key:        key,
		Timestamp:  time.Now().Unix(),
	}
	if err := e.wal.Append(entry); err != nil {
		return fmt.Errorf("wal append: %w", err)
	}

	col := e.collections[collection]
	if col != nil {
		col.delete(key)
	}
	e.seq = e.wal.Seq()
	return nil
}

// Query runs a paginated query against a collection.
func (e *Engine) Query(collection string, opts QueryOpts) (*QueryResult, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	col := e.collections[collection]
	if col == nil {
		return &QueryResult{Records: nil, Total: 0}, nil
	}

	var records []*Record
	if opts.IndexName != "" && opts.IndexValue != "" {
		records = col.queryByIndex(opts.IndexName, opts.IndexValue)
	} else if opts.Prefix != "" {
		records = col.queryByPrefix(opts.Prefix)
	} else {
		records = col.sortedRecords()
	}

	// Sort by UpdatedAt (sequence) if OrderBy is set
	if opts.OrderBy == "seq" {
		sort.Slice(records, func(i, j int) bool {
			if opts.Descending {
				return records[i].UpdatedAt > records[j].UpdatedAt
			}
			return records[i].UpdatedAt < records[j].UpdatedAt
		})
	}

	total := len(records)

	// Apply cursor (offset-based)
	offset := 0
	if opts.Cursor != "" {
		if c, err := decodeQueryCursor(opts.Cursor); err == nil {
			offset = c
		}
	}

	if offset >= len(records) {
		return &QueryResult{Records: nil, Total: total, HasMore: false}, nil
	}

	end := offset + opts.Limit
	if end > len(records) {
		end = len(records)
	}
	if opts.Limit <= 0 {
		end = len(records)
	}

	page := records[offset:end]
	hasMore := end < len(records)
	nextCursor := ""
	if hasMore {
		nextCursor = encodeQueryCursor(end)
	}

	return &QueryResult{
		Records:    page,
		NextCursor: nextCursor,
		HasMore:    hasMore,
		Total:      total,
	}, nil
}

// Count returns the number of records in a collection.
func (e *Engine) Count(collection string) int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	col := e.collections[collection]
	if col == nil {
		return 0
	}
	return col.count()
}

// Snapshot writes a full snapshot and truncates the WAL.
func (e *Engine) Snapshot() (*SnapshotMeta, error) {
	e.snapshotMu.Lock()
	defer e.snapshotMu.Unlock()
	e.mu.RLock()
	var allRecords []*Record
	for _, col := range e.collections {
		allRecords = append(allRecords, col.all()...)
	}
	seq := e.seq
	e.mu.RUnlock()

	meta, err := WriteSnapshot(e.dataDir, seq, allRecords)
	if err != nil {
		return nil, fmt.Errorf("write snapshot: %w", err)
	}

	// Truncate WAL after successful snapshot
	if err := e.wal.Truncate(); err != nil {
		return nil, fmt.Errorf("truncate wal after snapshot: %w", err)
	}

	// Write snapshot marker to WAL
	_ = e.wal.Append(WALEntry{
		Op:        OpSnapshot,
		Timestamp: time.Now().Unix(),
	})

	return meta, nil
}

// ExportAll exports all records as JSON (for backup or transfer).
func (e *Engine) ExportAll() ([]byte, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var allRecords []*Record
	for _, col := range e.collections {
		allRecords = append(allRecords, col.all()...)
	}
	return json.Marshal(allRecords)
}

// ExportIncrementalSince exports records changed since the given sequence.
func (e *Engine) ExportIncrementalSince(sinceSeq uint64) (string, error) {
	e.mu.RLock()
	var allRecords []*Record
	for _, col := range e.collections {
		for _, rec := range col.all() {
			if uint64(rec.UpdatedAt) > sinceSeq {
				allRecords = append(allRecords, rec)
			}
		}
	}
	e.mu.RUnlock()
	return ExportIncremental(e.dataDir, sinceSeq, allRecords)
}

// Close flushes and closes the engine.
func (e *Engine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	return e.wal.Close()
}

// DataDir returns the data directory path.
func (e *Engine) DataDir() string { return e.dataDir }

// Seq returns the current sequence number.
func (e *Engine) Seq() uint64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.seq
}

// Collections returns the names of all collections.
func (e *Engine) Collections() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	names := make([]string, 0, len(e.collections))
	for name := range e.collections {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// CollectionCount returns the number of records in a collection.
func (e *Engine) CollectionCount(name string) int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	col := e.collections[name]
	if col == nil {
		return 0
	}
	return col.count()
}

// GetCollection returns the raw collection (for internal use).
func (e *Engine) GetCollection(name string) *Collection {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.collections[name]
}

// NewTxID generates a new transaction ID.
func NewTxID() string {
	return uuid.NewString()
}

// Cursor helpers -----------------------------------------------------------

func encodeQueryCursor(offset int) string {
	return fmt.Sprintf("o:%d", offset)
}

func decodeQueryCursor(s string) (int, error) {
	var offset int
	_, err := fmt.Sscanf(s, "o:%d", &offset)
	return offset, err
}
