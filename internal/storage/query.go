package storage

import "fmt"

// QueryOpts specifies how to query a collection.
type QueryOpts struct {
	IndexName  string // secondary index name; empty = scan primary
	IndexValue string // exact match on index value
	Prefix     string // prefix match on primary key
	OrderBy    string // index to sort by
	Descending bool
	Limit      int
	Cursor     string // opaque pagination cursor
}

// QueryResult holds the result of a collection query.
type QueryResult struct {
	Records    []*Record
	NextCursor string
	HasMore    bool
	Total      int
}

// ErrCollectionNotFound is returned when querying a non-existent collection.
type ErrCollectionNotFound struct {
	Name string
}

func (e *ErrCollectionNotFound) Error() string {
	return fmt.Sprintf("collection not found: %s", e.Name)
}

// ErrKeyNotFound is returned when a primary key lookup fails.
type ErrKeyNotFound struct {
	Collection string
	Key        string
}

func (e *ErrKeyNotFound) Error() string {
	return fmt.Sprintf("key not found: %s/%s", e.Collection, e.Key)
}

// ErrBadBlock is returned when a WAL entry or snapshot record fails CRC.
type ErrBadBlock struct {
	Offset int64
	Cause  error
}

func (e *ErrBadBlock) Error() string {
	return fmt.Sprintf("bad block at offset %d: %v", e.Offset, e.Cause)
}

func (e *ErrBadBlock) Unwrap() error { return e.Cause }
