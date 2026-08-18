package storage

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

// BatchOp is a single operation in a batch.
type BatchOp struct {
	Op         OpType
	Collection string
	Key        string
	Value      []byte
	Indices    map[string]string
	SchemaVer  int
	ExpiresAt  int64
}

// Batch accumulates multiple operations to be committed atomically.
// If Commit fails (e.g., crash before commit marker), none of the
// operations are applied to the in-memory index.
type Batch struct {
	engine *Engine
	ops    []BatchOp
	txID   string
	err    error
	closed bool
}

// NewBatch creates a new batch on the engine.
func (e *Engine) NewBatch() *Batch {
	return &Batch{
		engine: e,
		txID:   uuid.NewString(),
	}
}

// Put adds a put operation to the batch.
func (b *Batch) Put(collection, key string, value []byte, indices map[string]string) *Batch {
	if b.err != nil {
		return b
	}
	b.ops = append(b.ops, BatchOp{
		Op:         OpPut,
		Collection: collection,
		Key:        key,
		Value:      value,
		Indices:    indices,
		SchemaVer:  1,
	})
	return b
}

// PutWithExpiry adds a put operation with a TTL.
func (b *Batch) PutWithExpiry(collection, key string, value []byte, indices map[string]string, expiresAt int64) *Batch {
	if b.err != nil {
		return b
	}
	b.ops = append(b.ops, BatchOp{
		Op:         OpPut,
		Collection: collection,
		Key:        key,
		Value:      value,
		Indices:    indices,
		SchemaVer:  1,
		ExpiresAt:  expiresAt,
	})
	return b
}

// Delete adds a delete operation to the batch.
func (b *Batch) Delete(collection, key string) *Batch {
	if b.err != nil {
		return b
	}
	b.ops = append(b.ops, BatchOp{
		Op:         OpDelete,
		Collection: collection,
		Key:        key,
	})
	return b
}

// Commit writes the batch to the WAL and applies it to the in-memory index.
// If the WAL write succeeds but applying to memory fails (shouldn't happen
// in practice), the state will be recovered correctly on restart because
// the WAL is the source of truth.
func (b *Batch) Commit() error {
	if b.closed {
		return fmt.Errorf("batch already closed")
	}
	if b.err != nil {
		return b.err
	}
	b.closed = true

	if len(b.ops) == 0 {
		return nil
	}

	// Convert to WAL entries
	entries := make([]WALEntry, len(b.ops))
	for i, op := range b.ops {
		entries[i] = WALEntry{
			Op:         op.Op,
			Collection: op.Collection,
			Key:        op.Key,
			Value:      op.Value,
			Indices:    op.Indices,
			TxID:       b.txID,
			SchemaVer:  op.SchemaVer,
			ExpiresAt:  op.ExpiresAt,
			Timestamp:  time.Now().Unix(),
		}
	}

	// Write to WAL atomically (begin + entries + commit)
	if err := b.engine.wal.AppendBatch(b.txID, entries); err != nil {
		return fmt.Errorf("batch wal write: %w", err)
	}

	// Apply to in-memory index
	b.engine.mu.Lock()
	defer b.engine.mu.Unlock()

	// Update seq from WAL
	b.engine.seq = b.engine.wal.Seq()

	for _, op := range b.ops {
		col := b.engine.collections[op.Collection]
		if col == nil {
			col = newCollection(op.Collection)
			b.engine.collections[op.Collection] = col
		}
		switch op.Op {
		case OpPut:
			rec := &Record{
				Collection: op.Collection,
				Key:        op.Key,
				Value:      op.Value,
				Indices:    op.Indices,
				SchemaVer:  op.SchemaVer,
				CreatedAt:  time.Now().Unix(),
				UpdatedAt:  int64(b.engine.seq),
				ExpiresAt:  op.ExpiresAt,
			}
			col.put(rec)
		case OpDelete:
			col.delete(op.Key)
		}
	}

	return nil
}

// Rollback discards the batch without writing anything.
func (b *Batch) Rollback() {
	b.closed = true
	b.ops = nil
}

// OpCount returns the number of operations in the batch.
func (b *Batch) OpCount() int { return len(b.ops) }
