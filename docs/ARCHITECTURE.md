# WorldChannel Architecture

This repository contains the product design document, shared schema files, server and desktop scaffolds, and deployment scaffolding. This document defines the initial monorepo layout and runtime architecture so backend, desktop, and infra work can land against the same plan.

## Target stack

- Desktop client: Rust + Slint
- Local client cache: SQLite
- Server: Go modular monolith
- Realtime transport: WebSocket
- Request/response APIs: HTTP + JSON
- Primary database: PostgreSQL
- Realtime/cache support: Redis
- Object storage: MinIO in local/self-hosted setups, S3-compatible storage in production
- Deployment model: single-host Docker Compose for MVP

## Repository layout

```text
apps/
  desktop/              Rust + Slint desktop client
  server/               Go IM server (modular monolith)
deploy/
  docker-compose.yml    Local and single-host deployment scaffold
  minio/init.sh         Local MinIO bucket bootstrap
docs/
  ARCHITECTURE.md       This document
  API.md                HTTP and WebSocket contract map
  DEV_SETUP.md          Local development setup
  SETUP.md              Quick local setup and bring-up steps
  CONTRIB.md            Contributor workflow and script reference
  RUNBOOK.md            Deployment and operations notes
schema/
  http/openapi.yaml     Shared HTTP contract
  ws/protocol.yaml      Shared WebSocket contract
.env.example            Shared environment template
package.json            Root task runner for infra and docs checks
```

## MVP runtime topology

```text
Rust Desktop Client
  ├─ HTTP JSON API  ───────────────┐
  └─ WebSocket session ────────────┤
                                   ▼
                            Go IM Server
                  ├─ auth / user / contact
                  ├─ conversation / message / group
                  ├─ gateway / notification / file
                  ├─ PostgreSQL for durable state
                  ├─ Redis for online presence, routing, cache
                  └─ MinIO/S3 for images, files, avatars
```

## Server module boundaries

The Go server stays as one deployable service in v1, with internal packages split by domain:

- `auth`: registration, login, token issuance, refresh, device sessions
- `user`: profile updates and avatar metadata
- `contact`: friend requests, friend list, blocking hooks for later phases
- `conversation`: conversation metadata and unread counters
- `message`: send, persist, list, acknowledge, retry, cursor-based sync
- `group`: group creation, membership, basic group profile
- `file`: upload metadata, presigned URL or direct object-store integration
- `gateway`: WebSocket lifecycle, online routing, delivery ACKs, reconnect sync
- `notification`: desktop notification fan-out strategy hooks

## Data ownership

### PostgreSQL

Stores durable relational state:

- users
- device sessions
- friendships and friend requests
- groups and memberships
- conversations
- messages
- read cursors
- file metadata

### Redis

Stores fast-changing or coordination state:

- online presence
- WebSocket connection routing
- short-lived session and rate-limit data
- reconnect fan-out assistance

### MinIO / S3

Stores binary objects:

- avatars
- images
- uploaded files

## Current local deployment wiring

`deploy/docker-compose.yml` currently starts:

- PostgreSQL 16
- Redis 7
- MinIO
- `minio-init` one-shot bucket bootstrap

The Go server is currently run directly during development rather than through Compose. The HTTP listener serves both REST endpoints and WebSocket upgrades on `/v1/ws`.

Auth sessions currently rotate to a new session id on refresh, so previously issued access tokens stop authenticating once refresh succeeds. Logout also tears down the active WebSocket connection for that session.

## Message path

1. Client authenticates over HTTP.
2. Client opens a WebSocket session on `/v1/ws`.
3. Outbound messages include `client_msg_id` for idempotent retry.
4. Server persists accepted messages.
5. Server publishes delivery to online recipients through the gateway.
6. Clients reconcile by message id and resume from the last `event_id` after reconnect.

The initial delivery model is at-least-once, with client deduplication and explicit ACK handling.

## Observability expectations

The runnable server already exposes:

- `GET /healthz`
- `GET /readyz`
- request ids in HTTP responses
- basic request logging

Planned next observability additions:

- connection count and reconnect metrics
- message send and failure counters
- structured logging with correlation ids across transport and domain layers

## Security baseline

- password hashes only, never plaintext secrets
- access and refresh token separation
- upload type and size limits
- clear authz checks around conversation and group membership
- local `.env` values must be replaced before any shared or production deployment
