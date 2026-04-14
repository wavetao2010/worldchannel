# WorldChannel Setup

This repository is in the bootstrap phase. Use this guide for the fastest local bring-up path.

For a fuller developer workflow, see `docs/DEV_SETUP.md`. For contract details, see `docs/API.md`.

## Prerequisites

- Docker and Docker Compose plugin
- Node.js and npm to run the repository scripts
- Go toolchain if you want to run `apps/server`
- Rust toolchain if you want to work on `apps/desktop`

## Quick start

### 1. Create a local environment file

```bash
npm run env:copy
```

### 2. Validate Docker Compose wiring

```bash
npm run check:infra
```

### 3. Start local infrastructure

```bash
npm run infra:up
```

This starts:

- PostgreSQL on `localhost:5432`
- Redis on `localhost:6379`
- MinIO API on `localhost:9000`
- MinIO console on `localhost:9001`

### 4. Verify infrastructure health

```bash
npm run infra:ps
npm run infra:logs
```

Expected healthy services:

- `postgres`
- `redis`
- `minio`
- `minio-init` should exit successfully after bucket creation

### 5. Run the Go server

```bash
cd apps/server
go test ./...
go run ./cmd/worldchannel-server
```

### 6. Smoke check

- `http://localhost:8080/healthz`
- `http://localhost:8080/readyz`
- WebSocket endpoint: `ws://localhost:8080/v1/ws`

## Notes

- Keep `.env` local and uncommitted.
- The server currently serves HTTP and WebSocket traffic from the same listener.
- The desktop client scaffold reads `WORLDCHANNEL_API_BASE_URL` from the environment.
