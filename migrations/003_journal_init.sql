-- Double-entry accounting journal schema (SQLite).
-- Multi-step writes (entry header + N lines) are committed inside an explicit
-- transaction opened with BeginTx in internal/journal/store.go, so an entry is
-- fully visible or not at all (no torn records).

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
