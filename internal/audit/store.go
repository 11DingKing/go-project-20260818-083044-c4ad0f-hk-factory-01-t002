package audit

import (
	"database/sql"
	"fmt"
	"sync"

	_ "modernc.org/sqlite"
)

// Store is a SQLite-backed audit log store.
type Store struct {
	mu sync.Mutex
	db *sql.DB
}

// NewStore opens or creates an audit database at the given path.
func NewStore(dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open audit db: %w", err)
	}
	db.SetMaxOpenConns(1) // SQLite serializes writes

	store := &Store{db: db}
	if err := store.init(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) init() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	schema := `
	CREATE TABLE IF NOT EXISTS audit_records (
		id TEXT PRIMARY KEY,
		actor_id TEXT NOT NULL,
		actor_role TEXT NOT NULL,
		action TEXT NOT NULL,
		entity_type TEXT NOT NULL,
		entity_id TEXT NOT NULL,
		before_state TEXT,
		after_state TEXT,
		trace_id TEXT,
		correlation_id TEXT DEFAULT '',
		timestamp INTEGER NOT NULL,
		created_at TEXT DEFAULT (datetime('now'))
	);
	CREATE INDEX IF NOT EXISTS idx_audit_actor ON audit_records(actor_id);
	CREATE INDEX IF NOT EXISTS idx_audit_entity ON audit_records(entity_type, entity_id);
	CREATE INDEX IF NOT EXISTS idx_audit_action ON audit_records(action);
	CREATE INDEX IF NOT EXISTS idx_audit_timestamp ON audit_records(timestamp);
	CREATE INDEX IF NOT EXISTS idx_audit_correlation ON audit_records(correlation_id);
	`
	_, err := s.db.Exec(schema)
	if err != nil {
		return fmt.Errorf("init audit schema: %w", err)
	}
	return nil
}

// Insert writes an audit record to the database.
func (s *Store) Insert(r *AuditRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(
		`INSERT INTO audit_records (id, actor_id, actor_role, action, entity_type, entity_id, before_state, after_state, trace_id, correlation_id, timestamp)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ActorID, r.ActorRole, r.Action, r.EntityType, r.EntityID,
		r.Before, r.After, r.TraceID, r.CorrelationID, r.Timestamp,
	)
	if err != nil {
		return fmt.Errorf("insert audit record: %w", err)
	}
	return nil
}

// QueryOpts specifies audit query filters.
type QueryOpts struct {
	ActorID    string
	EntityType string
	EntityID   string
	Action     string
	FromTime   int64
	ToTime     int64
	Limit      int
	Offset     int
}

// Query retrieves audit records matching the given filters.
func (s *Store) Query(opts QueryOpts) ([]*AuditRecord, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	where := " WHERE 1=1"
	args := []any{}
	if opts.ActorID != "" {
		where += " AND actor_id = ?"
		args = append(args, opts.ActorID)
	}
	if opts.EntityType != "" {
		where += " AND entity_type = ?"
		args = append(args, opts.EntityType)
	}
	if opts.EntityID != "" {
		where += " AND entity_id = ?"
		args = append(args, opts.EntityID)
	}
	if opts.Action != "" {
		where += " AND action = ?"
		args = append(args, opts.Action)
	}
	if opts.FromTime > 0 {
		where += " AND timestamp >= ?"
		args = append(args, opts.FromTime)
	}
	if opts.ToTime > 0 {
		where += " AND timestamp <= ?"
		args = append(args, opts.ToTime)
	}

	// Count total
	var total int
	countQuery := "SELECT COUNT(*) FROM audit_records" + where
	row := s.db.QueryRow(countQuery, args...)
	if err := row.Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count audit records: %w", err)
	}

	// Query with limit/offset
	if opts.Limit <= 0 {
		opts.Limit = 20
	}
	query := "SELECT id, actor_id, actor_role, action, entity_type, entity_id, before_state, after_state, trace_id, correlation_id, timestamp FROM audit_records" +
		where + " ORDER BY timestamp DESC LIMIT ? OFFSET ?"
	args = append(args, opts.Limit, opts.Offset)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("query audit records: %w", err)
	}
	defer rows.Close()

	var records []*AuditRecord
	for rows.Next() {
		r := &AuditRecord{}
		var before, after, traceID, corrID sql.NullString
		if err := rows.Scan(&r.ID, &r.ActorID, &r.ActorRole, &r.Action,
			&r.EntityType, &r.EntityID, &before, &after, &traceID, &corrID, &r.Timestamp); err != nil {
			continue
		}
		r.Before = before.String
		r.After = after.String
		r.TraceID = traceID.String
		r.CorrelationID = corrID.String
		records = append(records, r)
	}

	return records, total, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

// AuditRecord is the store-level audit record (maps to domain.AuditRecord).
type AuditRecord struct {
	ID            string
	ActorID       string
	ActorRole     string
	Action        string
	EntityType    string
	EntityID      string
	Before        string
	After         string
	TraceID       string
	CorrelationID string
	Timestamp     int64
}
