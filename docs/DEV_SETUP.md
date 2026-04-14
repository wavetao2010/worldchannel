# WorldChannel Development Setup

This setup guide is for local development of the current WorldChannel bootstrap repository.

## Prerequisites

- Docker with the Compose plugin
- Node.js and npm for repository scripts
- Go toolchain to work on `apps/server`
- Rust toolchain to work on `apps/desktop`

## 1. Create local environment

```bash
npm run env:copy
```

Edit `.env` and replace placeholder secrets if you are using anything beyond disposable local development.

## 2. Validate infrastructure config

```bash
npm run check:infra
```

This confirms Docker Compose can render the stack from `.env` and `deploy/docker-compose.yml`.

## 3. Start local dependencies

```bash
npm run infra:up
```

Services started:

- PostgreSQL on `localhost:5432`
- Redis on `localhost:6379`
- MinIO API on `localhost:9000`
- MinIO console on `localhost:9001`
- a one-shot MinIO bucket bootstrap job

## 4. Inspect service health

```bash
npm run infra:ps
npm run infra:logs
```

Expected healthy services:

- `postgres`
- `redis`
- `minio`
- `minio-init` exits successfully after creating the default bucket

## 5. Server development

Current Go entrypoint:

- `/Users/chan/Desktop/my_project/WorldChannel/apps/server/cmd/worldchannel-server/main.go`

Current server behavior:

- binds HTTP on `APP_HTTP_HOST:APP_HTTP_PORT`
- serves `GET /healthz`
- serves `GET /readyz`
- serves HTTP API routes under `/v1/...`
- serves WebSocket upgrades on `/v1/ws`

Useful commands:

```bash
cd apps/server
go test ./...
go run ./cmd/worldchannel-server
```

## 6. Desktop client development

Current Rust package:

- `/Users/chan/Desktop/my_project/WorldChannel/apps/desktop/Cargo.toml`

Relevant environment variables:

- `WORLDCHANNEL_API_BASE_URL`
- `WORLDCHANNEL_DEVICE_ID`

Default local values in `.env.example` point at:

- `http://localhost:8080`

The desktop scaffold currently reads those variables in `/Users/chan/Desktop/my_project/WorldChannel/apps/desktop/src/config.rs`.

## 7. Shared contracts

Source-of-truth schema files:

- `/Users/chan/Desktop/my_project/WorldChannel/schema/http/openapi.yaml`
- `/Users/chan/Desktop/my_project/WorldChannel/schema/ws/protocol.yaml`

When adding routes or realtime operations, update these schema files first, then update docs.

## 8. Stop local dependencies

```bash
npm run infra:down
```

## Local boot checklist

1. `npm run env:copy`
2. `npm run check:infra`
3. `npm run infra:up`
4. `cd apps/server && go test ./...`
5. `cd apps/server && go run ./cmd/worldchannel-server`
6. Visit `http://localhost:8080/healthz`
