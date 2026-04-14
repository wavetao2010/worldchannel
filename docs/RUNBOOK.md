# WorldChannel Runbook

This runbook covers the current single-host bootstrap deployment model defined by `package.json`, `.env.example`, and `deploy/docker-compose.yml`.

## Deployment procedures

### 1. Prepare environment

```bash
npm run env:copy
```

Then review `.env` and replace secret placeholders before using anything beyond disposable local development.

### 2. Validate configuration

```bash
npm run check:infra
```

This renders the Docker Compose config and catches missing variables early.

### 3. Start infrastructure

```bash
npm run infra:up
```

Current stack:

- PostgreSQL
- Redis
- MinIO
- MinIO bucket bootstrap job

### 4. Start the application

Current application start path:

```bash
cd apps/server
go run ./cmd/worldchannel-server
```

Health endpoints:

- `http://localhost:8080/healthz`
- `http://localhost:8080/readyz`

Realtime endpoint:

- `ws://localhost:8080/v1/ws`

### 5. Inspect runtime state

```bash
npm run infra:ps
npm run infra:logs
```

## Monitoring and alerts

Current scripts support manual inspection through Compose status and logs.

Minimum checks to watch:

- PostgreSQL container health
- Redis container health
- MinIO container health
- successful completion of the MinIO bucket bootstrap job
- Go server process health through `/healthz` and `/readyz`
- repeated restarts or crash loops in any container once the server is containerized

Recommended future alerts:

- `/healthz` failing for 5 minutes
- `/readyz` failing for 5 minutes
- WebSocket connection count dropping sharply
- message send failure rate above baseline
- upload failure spikes
- database connection exhaustion
- Redis unavailable events

## Common issues and fixes

### `npm run check:infra` fails

Checks:

- confirm `.env` exists
- confirm `.env` values match `.env.example` keys
- inspect the rendered Compose error message for the missing variable or malformed value

### PostgreSQL does not become healthy

Checks:

- verify `POSTGRES_DB`, `POSTGRES_USER`, and `POSTGRES_PASSWORD`
- verify `5432` is free on the host
- inspect logs with `npm run infra:logs`

### Redis does not respond

Checks:

- verify `6379` is free on the host
- inspect logs with `npm run infra:logs`
- restart services with `npm run infra:restart`

### MinIO starts but bucket bootstrap fails

Checks:

- verify `MINIO_ROOT_USER` and `MINIO_ROOT_PASSWORD`
- verify `S3_BUCKET` is a valid bucket name
- inspect the `minio-init` container logs in `npm run infra:logs`

### Go server fails to boot

Checks:

- verify `DATABASE_URL`, `REDIS_URL`, `JWT_SECRET`, and `S3_*` values in `.env`
- run `cd apps/server && go test ./...`
- verify port `8080` is free
- re-run `go run ./cmd/worldchannel-server` and inspect the error output

### Desktop client cannot connect later

Checks:

- verify `WORLDCHANNEL_API_BASE_URL`
- confirm the server is reachable on `http://localhost:8080`

## Rollback procedures

Current rollback is config-and-process oriented:

1. Stop the Go server process.
2. Stop infra with `npm run infra:down` if needed.
3. Restore the previous `.env` values if a config change caused the issue.
4. Start infra again with `npm run infra:up`.
5. Re-run the previous server revision with `go run ./cmd/worldchannel-server` or the prior built artifact.
6. Re-check health with `npm run infra:ps`, `npm run infra:logs`, `/healthz`, and `/readyz`.

For future containerized app deployments, prefer rolling back the server image or release tag without touching PostgreSQL or object storage volumes unless a migration explicitly requires recovery.
