# WorldChannel Contributor Guide

This document is source-driven from `package.json` and `.env.example`. Update those files first when scripts or environment variables change.

## Development workflow

1. Create a local environment file with `npm run env:copy`.
2. Review `.env` and replace placeholder secrets.
3. Validate Compose rendering with `npm run check:infra`.
4. Start local infrastructure with `npm run infra:up`.
5. Inspect status with `npm run infra:ps` and logs with `npm run infra:logs`.
6. Run Go tests from `apps/server` with `go test ./...`.
7. Start the server with `go run ./cmd/worldchannel-server`.
8. Stop the stack with `npm run infra:down` when finished.

## Available scripts

| Script | Command | Purpose |
| --- | --- | --- |
| `env:copy` | `test -f .env || cp .env.example .env` | Create a local `.env` from `.env.example` when one does not already exist. |
| `infra:config` | `docker compose -f deploy/docker-compose.yml --env-file .env config` | Render the Docker Compose configuration to validate environment and service wiring. |
| `infra:up` | `npm run env:copy && docker compose -f deploy/docker-compose.yml --env-file .env up -d postgres redis minio minio-init` | Start the local PostgreSQL, Redis, MinIO, and MinIO bucket bootstrap services. |
| `infra:down` | `docker compose -f deploy/docker-compose.yml --env-file .env down` | Stop and remove the local infrastructure containers. |
| `infra:logs` | `docker compose -f deploy/docker-compose.yml --env-file .env logs -f postgres redis minio minio-init` | Tail logs for the local infrastructure services. |
| `infra:ps` | `docker compose -f deploy/docker-compose.yml --env-file .env ps` | Show current local infrastructure container status. |
| `infra:restart` | `docker compose -f deploy/docker-compose.yml --env-file .env restart postgres redis minio` | Restart the core local infrastructure services. |
| `check:infra` | `npm run env:copy && npm run infra:config` | Validate that the environment file exists and Docker Compose renders successfully. |
| `check:docs` | `test -f docs/ARCHITECTURE.md && test -f docs/SETUP.md && test -f docs/CONTRIB.md && test -f docs/RUNBOOK.md` | Confirm the core architecture, setup, contributor, and runbook docs are present. |

## Environment setup

### Runtime and logging

| Variable | Example | Purpose |
| --- | --- | --- |
| `APP_ENV` | `development` | Runtime environment name. |
| `LOG_LEVEL` | `debug` | Structured logging verbosity. |

### Server ports

| Variable | Example | Purpose |
| --- | --- | --- |
| `APP_HTTP_HOST` | `0.0.0.0` | HTTP API bind host. |
| `APP_HTTP_PORT` | `8080` | HTTP API bind port. |
| `APP_WS_PORT` | `8080` | Reserved WebSocket port setting; current server serves WebSocket on the HTTP listener at `/v1/ws`. |

### Desktop client

| Variable | Example | Purpose |
| --- | --- | --- |
| `WORLDCHANNEL_API_BASE_URL` | `http://localhost:8080` | Desktop client HTTP API origin. |
| `WORLDCHANNEL_DEVICE_ID` | `` | Optional stable local device id; leave blank to auto-generate one. |

### PostgreSQL

| Variable | Example | Purpose |
| --- | --- | --- |
| `POSTGRES_HOST` | `postgres` | PostgreSQL service hostname. |
| `POSTGRES_PORT` | `5432` | PostgreSQL service port. |
| `POSTGRES_DB` | `worldchannel` | PostgreSQL database name. |
| `POSTGRES_USER` | `worldchannel` | PostgreSQL username. |
| `POSTGRES_PASSWORD` | `change-me-postgres` | PostgreSQL password. |
| `DATABASE_URL` | `postgres://worldchannel:change-me-postgres@postgres:5432/worldchannel?sslmode=disable` | Full PostgreSQL connection string for the app. |

### Redis

| Variable | Example | Purpose |
| --- | --- | --- |
| `REDIS_HOST` | `redis` | Redis service hostname. |
| `REDIS_PORT` | `6379` | Redis service port. |
| `REDIS_URL` | `redis://redis:6379/0` | Full Redis connection string for the app. |

### Object storage

| Variable | Example | Purpose |
| --- | --- | --- |
| `MINIO_PORT` | `9000` | MinIO API port exposed on the host. |
| `MINIO_CONSOLE_PORT` | `9001` | MinIO admin console port exposed on the host. |
| `MINIO_ROOT_USER` | `minioadmin` | MinIO admin access key for local bootstrap. |
| `MINIO_ROOT_PASSWORD` | `change-me-minio` | MinIO admin secret key for local bootstrap. |
| `S3_ENDPOINT` | `http://minio:9000` | S3-compatible endpoint used by the app. |
| `S3_BUCKET` | `worldchannel-dev` | Default object bucket name. |
| `S3_REGION` | `us-east-1` | S3 region identifier. |
| `S3_ACCESS_KEY` | `minioadmin` | App-facing object storage access key. |
| `S3_SECRET_KEY` | `change-me-minio` | App-facing object storage secret key. |
| `S3_USE_SSL` | `false` | Whether the object storage endpoint uses TLS. |

### Security and uploads

| Variable | Example | Purpose |
| --- | --- | --- |
| `JWT_SECRET` | `change-me-jwt-secret` | Signing secret for access and refresh tokens. |
| `UPLOAD_MAX_MB` | `50` | Maximum allowed upload size in megabytes. |

## Testing procedures

Current verification is scaffold-level:

1. Run `npm run check:infra` to validate `.env` and Compose wiring.
2. Run `npm run check:docs` to ensure required docs are present.
3. Run `cd apps/server && go test ./...` to verify the Go server packages.
4. Bring infra up with `npm run infra:up`.
5. Confirm healthy services with `npm run infra:ps`.
6. Inspect startup logs with `npm run infra:logs`.
7. Start the server with `cd apps/server && go run ./cmd/worldchannel-server`.
8. Hit `http://localhost:8080/healthz` and `http://localhost:8080/readyz`.

The Rust desktop scaffold exists, but `cargo` was not available in this environment during verification, so Rust build validation is still pending.

## Obsolete documentation review

No markdown files in `/Users/chan/Desktop/my_project/WorldChannel/docs` are older than 90 days based on current modification times, so there is nothing to flag for manual stale-doc review.
