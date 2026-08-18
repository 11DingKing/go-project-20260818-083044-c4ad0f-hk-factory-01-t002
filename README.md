# Port Operations Billing Service

A production-grade Go backend for container ship port operations billing.
Handles arrival declarations, operation measurements, tariff versioning,
bill generation, reconciliation, and real-time subscription streaming.

## Build

```bash
go build ./...
```

The daemon stays resident and exposes an HTTP control/query interface on port
46043. The build compiles every package including the three `cmd/` entry points
(`portd` daemon, `portctl` CLI, `portmigrate` migration tool).

## Architecture

### Layered design (dependency direction: top → bottom)
```
cmd/              — entry points (portd, portctl, portmigrate)
internal/app      — service wiring & HTTP adapters
internal/httpapi  — HTTP routes, handlers, middleware
internal/daemon   — background task scheduler
internal/billing  — pricing, bill generation, batch, reversal
internal/ledger   — bill state machine, reconciliation
internal/ingest   — delivery scanning, out-of-order reordering
internal/tariff   — tariff version lifecycle
internal/subscr   — event broker & SSE streaming
internal/audit    — SQLite-backed audit trail
internal/journal  — SQLite double-entry ledger (explicit BeginTx transactions)
internal/settlement — settlement-cycle reconciliation state machine
internal/account  — chart of accounts & validation
internal/storage  — self-built WAL storage engine
internal/domain   — pure domain models & state machine
internal/version  — schema migration registry
internal/config   — YAML + env config
internal/clock    — injectable clock (test-friendly)
internal/idgen    — ID generation
internal/pagination — cursor-based pagination
internal/logging  — structured logging (zerolog)
```

### Self-built storage engine
- **WAL (Write-Ahead Log)**: append-only, framed with CRC32 checksums
- **Batch commit**: begin/commit markers ensure atomicity
- **Crash recovery**: snapshot + WAL replay, uncommitted txns discarded
- **In-memory index**: primary key + secondary indices per collection
- **Snapshot**: full-state dump with atomic rename
- **Compaction**: TTL expiry + snapshot + WAL truncation
- **Bad block detection**: CRC validation isolates corrupt entries

### Double-entry journal (explicit transactions)
- **SQLite ledger**: `journal_entries` + `journal_lines` tables
- **Explicit transaction boundaries**: each posting opens `db.BeginTx`, writes
  the entry header and all line rows, then `Commit` (or `Rollback` on any
  failure) — no half-written entries survive a mid-write error.
- **Idempotency**: at most one non-reversal posting per bill (partial unique
  index); reversing a bill posts a counter-entry (swap debit/credit sides).
- **Balance rule**: total debits must equal total credits; unbalanced entries
  are rejected before persistence.
- **Settlement reconciliation**: a settlement cycle sums confirmed bills and
  compares against posted journal totals; a mismatch blocks closing the cycle.

### Data model (8 persistent record types)
| Collection | Key | Business key |
|---|---|---|
| arrivals | arrival ID | ship_name/voyage_number |
| measurements | measurement ID | slip_number |
| tariffs | tariff ID | rate_type+version |
| bills | bill ID | bill_number |
| reconciliations | recon ID | bill_id |
| settlement_cycles | cycle ID | period/status |
| audit | (SQLite) | entity_type+entity_id |
| journal_entries/lines | (SQLite) | bill_id/period |

Records cross-reference via ship_name/voyage_number, bill_id, and tariff_id.

## Key business rules
- **Out-of-order**: measurements reordered by event time, not delivery time
- **Idempotency**: duplicate slip delivery produces one billing result
- **Night overtime**: cannot bill without arrival declaration
- **Tariff snapshot**: confirmed bills immune to later tariff changes
- **Disputed bills**: not receivable until adjudicated
- **Crash recovery**: unfinished work resumes; confirmed records survive

## Running

```bash
# Start service on port 46043
PORTOPS_HTTP_PORT=46043 go run ./cmd/portd -config config/config.yaml

# Or with defaults
go run ./cmd/portd
```

## API routes (36 total)
| Method | Path | Description |
|---|---|---|
| GET | /healthz | Health check |
| POST | /api/v1/arrivals | Register arrival declaration |
| GET | /api/v1/arrivals | List arrivals (paginated) |
| GET | /api/v1/arrivals/{id} | Get arrival by ID |
| POST | /api/v1/arrivals/{id}/confirm | Confirm arrival |
| POST | /api/v1/measurements | Submit measurement |
| GET | /api/v1/measurements | List measurements |
| GET | /api/v1/measurements/{id} | Get measurement |
| POST | /api/v1/measurements/{id}/amend | Amend measurement |
| POST | /api/v1/tariffs | Create tariff version |
| GET | /api/v1/tariffs | List tariffs |
| GET | /api/v1/tariffs/{id} | Get tariff |
| POST | /api/v1/tariffs/{id}/activate | Activate tariff |
| POST | /api/v1/bills/generate | Generate bill |
| GET | /api/v1/bills | List bills |
| GET | /api/v1/bills/{id} | Get bill |
| POST | /api/v1/bills/{id}/submit | Submit for review |
| POST | /api/v1/bills/{id}/confirm | Confirm bill |
| POST | /api/v1/bills/{id}/dispute | Dispute bill |
| POST | /api/v1/bills/{id}/reverse | Reverse bill |
| POST | /api/v1/billing/batch | Batch billing |
| GET | /api/v1/reconciliations | List reconciliations |
| GET | /api/v1/reconciliations/{id} | Get reconciliation |
| POST | /api/v1/reconciliations/{id}/adjudicate | Adjudicate dispute |
| GET | /api/v1/subscribe | SSE subscription |
| GET | /api/v1/audit | Query audit log |
| POST | /api/v1/journal/post | Post/replay journal entry for a bill |
| POST | /api/v1/journal/reverse | Reverse a bill's journal entry |
| GET | /api/v1/journal/entries | List journal entries (paginated) |
| GET | /api/v1/journal/entries/{id} | Get entry with lines |
| GET | /api/v1/journal/totals | Period totals (debit/credit per account) |
| POST | /api/v1/settlement/cycles | Open a settlement cycle |
| GET | /api/v1/settlement/cycles | List settlement cycles |
| GET | /api/v1/settlement/cycles/{id} | Get settlement cycle |
| POST | /api/v1/settlement/cycles/{id}/reconcile | Reconcile cycle (bills vs journal) |
| POST | /api/v1/settlement/cycles/{id}/close | Close a reconciled cycle |

## Testing
```bash
go test -timeout=300s -count=1 ./...
go test -race -timeout=420s -count=1 ./...
```

## Migration
```bash
# Check schema versions in data directory
go run ./cmd/portmigrate -check -data-dir ./data

# Migrate a specific file
go run ./cmd/portmigrate -migrate ./data/old_tariff.json
```

## Docker
```bash
./build_deepseek_docker.sh portops linux/amd64
./build_deepseek_docker.sh portops linux/arm64
```
