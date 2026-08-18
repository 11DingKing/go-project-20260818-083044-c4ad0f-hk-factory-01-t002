# Port Operations Billing Service — deepseek build

## Overview
A Go backend service for port operations billing: arrival declarations,
measurement ingestion, tariff versioning, bill generation, reconciliation,
and subscription streaming. Built with a self-developed storage engine
(WAL + snapshots + crash recovery).

## Build & Run

### Standard Go commands
```bash
go build ./...
go test ./...
go run ./cmd/portd -config config/config.yaml
```

### Docker build
```bash
./build_deepseek_docker.sh portops linux/amd64
./build_deepseek_docker.sh portops linux/arm64
```

## Configuration
- Service port: **46043** (default, configurable via `PORTOPS_HTTP_PORT`)
- Data directory: `./data` (configurable via `PORTOPS_DATA_DIR`)
- Delivery dropzone: `./data/dropzone`
- Config file: `config/config.yaml`
- Env file example: `.env.example`

## Running
```bash
# Start the daemon (HTTP + background tasks)
PORTOPS_HTTP_PORT=46043 go run ./cmd/portd

# Query via CLI
go run ./cmd/portctl -addr http://localhost:46043 health
```
