package storage

import (
	"encoding/json"
	"fmt"
	"time"
)

// OpType identifies a WAL operation.
type OpType uint8

const (
	OpPut       OpType = 1
	OpDelete    OpType = 2
	OpBegin     OpType = 3
	OpCommit    OpType = 4
	OpSnapshot  OpType = 5
	OpTTLExpire OpType = 6
)

// Record is the fundamental stored unit: a key-value pair in a collection.
type Record struct {
	Collection string            `json:"col"`
	Key        string            `json:"key"`
	Value      []byte            `json:"val"`
	Indices    map[string]string `json:"idx,omitempty"`
	SchemaVer  int               `json:"sv"`
	CreatedAt  int64             `json:"ca"`
	UpdatedAt  int64             `json:"ua"`
	ExpiresAt  int64             `json:"exp,omitempty"` // 0 = never
}

// IsExpired reports whether the record has passed its TTL.
func (r *Record) IsExpired(now time.Time) bool {
	if r.ExpiresAt == 0 {
		return false
	}
	return now.Unix() >= r.ExpiresAt
}

// EncodeRecord serialises a Record to JSON bytes.
func EncodeRecord(r *Record) ([]byte, error) {
	data, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("encode record: %w", err)
	}
	return data, nil
}

// DecodeRecord deserialises a Record from JSON bytes.
func DecodeRecord(data []byte) (*Record, error) {
	var r Record
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("decode record: %w", err)
	}
	return &r, nil
}

// WALEntry is a single write-ahead log entry.
type WALEntry struct {
	Seq        uint64            `json:"seq"`
	Op         OpType            `json:"op"`
	Collection string            `json:"col,omitempty"`
	Key        string            `json:"key,omitempty"`
	Value      []byte            `json:"val,omitempty"`
	Indices    map[string]string `json:"idx,omitempty"`
	TxID       string            `json:"txid,omitempty"`
	SchemaVer  int               `json:"sv,omitempty"`
	ExpiresAt  int64             `json:"exp,omitempty"`
	Timestamp  int64             `json:"ts"`
}
