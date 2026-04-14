# Shared IM Schemas

This directory is the contract handoff between the Go server and the Rust client.

## Files

- `http/openapi.yaml` — minimal OpenAPI 3.1 contract for v1 HTTP APIs
- `ws/protocol.yaml` — WebSocket frame protocol and event catalog

## Scope

Deepest v1 support is provided for:

- auth
- profile
- conversations
- direct chat text messaging
- read sync
- reconnect / resume

The following areas are scaffolded so server and client can reserve types and routes now, then deepen later without redoing the top-level layout:

- contacts
- groups
- files
- notifications
- settings

## Practical contract decisions

1. HTTP handles state fetches and durable mutations; WebSocket handles realtime delivery and send acknowledgements.
2. Every client-originated message carries `client_msg_id` for idempotent retry.
3. Every server-delivered event carries `event_id`; the client replies with `ack_event`.
4. Every persisted chat message carries a monotonic `seq` scoped to its conversation for stable pagination and resume.
5. Initial v1 semantics are at-least-once delivery. The client must de-duplicate by `message_id` and `client_msg_id`.
6. Auth uses short-lived access tokens plus refresh tokens over HTTP; the WebSocket upgrade uses the same bearer token.
7. File/image/group/contact modules are intentionally shallow here: enough path and payload shape to unblock parallel implementation.

## Suggested implementation mapping

- Go server: generate or hand-map request/response structs from `http/openapi.yaml`, and keep WebSocket frame DTOs aligned with `ws/protocol.yaml`.
- Rust client: treat the same files as the source of truth for typed models and connection-state handling.

## Versioning

Current contract namespace is `v1`. Additive changes should extend schemas; breaking changes should move to `v2` paths or op variants.
