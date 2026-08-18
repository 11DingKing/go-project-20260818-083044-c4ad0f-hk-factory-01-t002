package journal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// SchemaVersion is the data-version marker written to every journal entry.
// It supports forward migration of the journal record layout.
const SchemaVersion = 1

// Sentinel errors for the journal layer. They are wrapped with %w so callers
// can branch on them using errors.Is across packages.
var (
	ErrAlreadyPosted   = fmt.Errorf("journal: entry already posted for bill")
	ErrAlreadyReversed = fmt.Errorf("journal: entry already reversed")
	ErrEntryNotFound   = fmt.Errorf("journal: entry not found")
	ErrUnbalanced      = fmt.Errorf("journal: entry is not balanced")
	ErrAccountMissing  = fmt.Errorf("journal: account code not in chart")
	ErrConcurrentPost  = fmt.Errorf("journal: concurrent post race detected")
)

// Store is the SQLite-backed journal persistence layer.
//
// Multi-step writes (an entry header plus N line rows) are performed inside an
// explicit transaction opened with BeginTx. If any step fails the transaction
// is rolled back, leaving no half-written entry — the entry appears in full or
// not at all. Reads use plain queries.
type Store struct {
	mu sync.Mutex
	db *sql.DB
}

// NewStore opens (or creates) the journal database at dbPath and ensures the
// schema is in place.
func NewStore(dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open journal db: %w", err)
	}
	// SQLite serialises writes; one connection avoids lock contention.
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.init(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init journal schema: %w", err)
	}
	return s, nil
}

func (s *Store) init() error {
	schema := `
CREATE TABLE IF NOT EXISTS journal_entries (
	id              TEXT PRIMARY KEY,
	entry_number    TEXT NOT NULL UNIQUE,
	bill_id         TEXT NOT NULL,
	billing_period  TEXT NOT NULL,
	ship_operator   TEXT NOT NULL,
	reversal_of     TEXT NOT NULL DEFAULT '',
	description     TEXT NOT NULL DEFAULT '',
	total_amount     TEXT NOT NULL,
	currency        TEXT NOT NULL,
	status          TEXT NOT NULL,
	posted_by       TEXT NOT NULL,
	posted_at       INTEGER NOT NULL,
	schema_version  INTEGER NOT NULL,
	created_at      TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX IF NOT EXISTS idx_journal_period   ON journal_entries(billing_period);
CREATE INDEX IF NOT EXISTS idx_journal_shipop   ON journal_entries(ship_operator);
CREATE INDEX IF NOT EXISTS idx_journal_reversal ON journal_entries(reversal_of);
-- Idempotency: at most one non-reversal posting per bill.
CREATE UNIQUE INDEX IF NOT EXISTS ux_journal_bill_posted
	ON journal_entries(bill_id) WHERE reversal_of = '';
-- At most one reversal per original entry.
CREATE UNIQUE INDEX IF NOT EXISTS ux_journal_reversal
	ON journal_entries(reversal_of) WHERE reversal_of != '';

CREATE TABLE IF NOT EXISTS journal_lines (
	id           TEXT PRIMARY KEY,
	entry_id     TEXT NOT NULL,
	account_code TEXT NOT NULL,
	description  TEXT NOT NULL DEFAULT '',
	debit        TEXT NOT NULL,
	credit       TEXT NOT NULL,
	line_no      INTEGER NOT NULL,
	FOREIGN KEY (entry_id) REFERENCES journal_entries(id)
);
CREATE INDEX IF NOT EXISTS idx_lines_entry   ON journal_lines(entry_id);
CREATE INDEX IF NOT EXISTS idx_lines_account ON journal_lines(account_code);
`
	_, err := s.db.Exec(schema)
	if err != nil {
		return fmt.Errorf("exec schema: %w", err)
	}
	return nil
}

// Post writes an entry and all its lines atomically inside one transaction.
// On success the entry is fully visible; on any failure nothing is written.
func (s *Store) Post(ctx context.Context, e *Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	// A deferred rollback is a no-op once Commit succeeds; if any step below
	// returns an error, the deferred Rollback discards the partial write so no
	// half-entry survives (commit/rollback path, no torn records).
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	if _, err := tx.ExecContext(ctx, insertEntrySQL,
		e.ID, e.EntryNumber, e.BillID, e.BillingPeriod, e.ShipOperatorID,
		e.ReversalOf, e.Description, e.TotalAmount, e.Currency,
		string(e.Status), e.PostedBy, e.PostedAt.Unix(), e.SchemaVersion,
	); err != nil {
		if isUniqueConstraint(err) {
			if e.IsReversal() {
				return fmt.Errorf("%w: %s", ErrAlreadyReversed, e.ReversalOf)
			}
			return fmt.Errorf("%w: %s", ErrAlreadyPosted, e.BillID)
		}
		return fmt.Errorf("insert entry: %w", err)
	}

	for i, line := range e.Lines {
		line.EntryID = e.ID
		line.LineNo = i + 1
		if _, err := tx.ExecContext(ctx, insertLineSQL,
			line.ID, line.EntryID, line.AccountCode, line.Description,
			line.Debit, line.Credit, line.LineNo,
		); err != nil {
			return fmt.Errorf("insert line %d: %w", i+1, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit entry: %w", err)
	}
	committed = true
	return nil
}

const (
	insertEntrySQL = `INSERT INTO journal_entries
		(id, entry_number, bill_id, billing_period, ship_operator, reversal_of,
		 description, total_amount, currency, status, posted_by, posted_at, schema_version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	insertLineSQL = `INSERT INTO journal_lines
		(id, entry_id, account_code, description, debit, credit, line_no)
		VALUES (?, ?, ?, ?, ?, ?, ?)`
)

// GetByID loads an entry with all its lines, ordered by line_no.
func (s *Store) GetByID(ctx context.Context, id string) (*Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row := s.db.QueryRowContext(ctx, selectEntrySQL, id)
	e, err := scanEntry(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: %s", ErrEntryNotFound, id)
		}
		return nil, fmt.Errorf("get entry: %w", err)
	}
	lines, err := s.linesFor(ctx, id)
	if err != nil {
		return nil, err
	}
	e.Lines = lines
	return e, nil
}

// GetByBillID loads the original (non-reversal) entry posted for a bill.
func (s *Store) GetByBillID(ctx context.Context, billID string) (*Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row := s.db.QueryRowContext(ctx, selectEntryByBillSQL, billID)
	e, err := scanEntry(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: bill %s", ErrEntryNotFound, billID)
		}
		return nil, fmt.Errorf("get entry by bill: %w", err)
	}
	lines, err := s.linesFor(ctx, e.ID)
	if err != nil {
		return nil, err
	}
	e.Lines = lines
	return e, nil
}

// GetReversal returns the reversal entry for an original entry, if any.
func (s *Store) GetReversal(ctx context.Context, originalID string) (*Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row := s.db.QueryRowContext(ctx, selectEntryByReversalSQL, originalID)
	e, err := scanEntry(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: reversal of %s", ErrEntryNotFound, originalID)
		}
		return nil, fmt.Errorf("get reversal: %w", err)
	}
	lines, err := s.linesFor(ctx, e.ID)
	if err != nil {
		return nil, err
	}
	e.Lines = lines
	return e, nil
}

func (s *Store) linesFor(ctx context.Context, entryID string) ([]Line, error) {
	rows, err := s.db.QueryContext(ctx, selectLinesSQL, entryID)
	if err != nil {
		return nil, fmt.Errorf("query lines: %w", err)
	}
	defer rows.Close()
	var lines []Line
	for rows.Next() {
		var l Line
		if err := rows.Scan(&l.ID, &l.EntryID, &l.AccountCode, &l.Description,
			&l.Debit, &l.Credit, &l.LineNo); err != nil {
			return nil, fmt.Errorf("scan line: %w", err)
		}
		lines = append(lines, l)
	}
	return lines, nil
}

// ListOpts filters and paginates journal entries.
type ListOpts struct {
	Period       string
	ShipOperator string
	Limit        int
	Offset       int
}

// List returns a page of entries (without lines) plus the total count.
func (s *Store) List(ctx context.Context, opts ListOpts) ([]*Entry, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	where := " WHERE 1=1"
	args := []any{}
	if opts.Period != "" {
		where += " AND billing_period = ?"
		args = append(args, opts.Period)
	}
	if opts.ShipOperator != "" {
		where += " AND ship_operator = ?"
		args = append(args, opts.ShipOperator)
	}

	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM journal_entries"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count entries: %w", err)
	}

	if opts.Limit <= 0 {
		opts.Limit = 20
	}
	if opts.Limit > 500 {
		opts.Limit = 500
	}
	q := "SELECT id, entry_number, bill_id, billing_period, ship_operator, reversal_of, " +
		"description, total_amount, currency, status, posted_by, posted_at, schema_version " +
		"FROM journal_entries" + where + " ORDER BY posted_at DESC LIMIT ? OFFSET ?"
	args = append(args, opts.Limit, opts.Offset)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list entries: %w", err)
	}
	defer rows.Close()

	var out []*Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan entry: %w", err)
		}
		out = append(out, e)
	}
	return out, total, nil
}

// PeriodTotals computes per-account debit/credit sums for a period.
// Sums are computed in Go from the stored decimal strings to preserve
// precision (no float rounding).
func (s *Store) PeriodTotals(ctx context.Context, period string) (*PeriodTotals, error) {
	return s.periodTotalsGo(ctx, period)
}

// Close releases the database handle.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Close()
}

// DB exposes the underlying handle for migration tooling only.
func (s *Store) DB() *sql.DB { return s.db }

// scanner abstracts *sql.Row and *sql.Rows for entry scanning.
type scanner interface {
	Scan(dest ...any) error
}

const selectEntrySQL = `SELECT id, entry_number, bill_id, billing_period, ship_operator,
	reversal_of, description, total_amount, currency, status, posted_by, posted_at, schema_version
	FROM journal_entries WHERE id = ?`
const selectEntryByBillSQL = `SELECT id, entry_number, bill_id, billing_period, ship_operator,
	reversal_of, description, total_amount, currency, status, posted_by, posted_at, schema_version
	FROM journal_entries WHERE bill_id = ? AND reversal_of = ''`
const selectEntryByReversalSQL = `SELECT id, entry_number, bill_id, billing_period, ship_operator,
	reversal_of, description, total_amount, currency, status, posted_by, posted_at, schema_version
	from journal_entries WHERE reversal_of = ?`
const selectLinesSQL = `SELECT id, entry_id, account_code, description, debit, credit, line_no
	from journal_lines WHERE entry_id = ? ORDER BY line_no`

func scanEntry(row scanner) (*Entry, error) {
	e := &Entry{}
	var reversalOf, status string
	var postedAt int64
	if err := row.Scan(&e.ID, &e.EntryNumber, &e.BillID, &e.BillingPeriod,
		&e.ShipOperatorID, &reversalOf, &e.Description, &e.TotalAmount, &e.Currency,
		&status, &e.PostedBy, &postedAt, &e.SchemaVersion); err != nil {
		return nil, err
	}
	e.ReversalOf = reversalOf
	e.Status = EntryStatus(status)
	e.PostedAt = time.Unix(postedAt, 0).UTC()
	return e, nil
}

func isUniqueConstraint(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return contains(msg, "UNIQUE") || contains(msg, "constraint failed")
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
