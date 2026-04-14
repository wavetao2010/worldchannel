# WorldChannel API Reference

This document is a practical map of the current shared contracts in `schema/http/openapi.yaml` and `schema/ws/protocol.yaml`.

## HTTP API

Base URL in local development: `http://localhost:8080`

### Authentication

| Method | Path | Operation | Purpose |
| --- | --- | --- | --- |
| `POST` | `/v1/auth/register` | `register` | Create an account and return an authenticated session. |
| `POST` | `/v1/auth/login` | `login` | Authenticate an existing user and return an authenticated session. |
| `POST` | `/v1/auth/refresh` | `refreshToken` | Rotate an access token using a refresh token. |
| `POST` | `/v1/auth/logout` | `logout` | Invalidate the current session. |

### User profile

| Method | Path | Operation | Purpose |
| --- | --- | --- | --- |
| `GET` | `/v1/users/me` | `getMyProfile` | Fetch the current user profile. |
| `PATCH` | `/v1/users/me` | `patchMyProfile` | Update the current user profile. |

### Conversations and messages

| Method | Path | Operation | Purpose |
| --- | --- | --- | --- |
| `GET` | `/v1/conversations` | `listConversations` | List conversations with cursor pagination. |
| `POST` | `/v1/conversations/direct` | `createOrGetDirectConversation` | Create or reuse a direct conversation. |
| `GET` | `/v1/conversations/{conversation_id}/messages` | `listMessages` | Page conversation history before a sequence number. |
| `POST` | `/v1/conversations/{conversation_id}/messages/text` | `sendTextMessage` | Accept a text message for persistence and fanout. |
| `POST` | `/v1/conversations/{conversation_id}/read` | `markConversationRead` | Advance the read cursor for the conversation. |

### Contacts, groups, files, notifications, settings

| Method | Path | Operation | Purpose |
| --- | --- | --- | --- |
| `GET` | `/v1/contacts` | `listContacts` | List known contacts. |
| `GET` | `/v1/contact-requests` | `listContactRequests` | List inbound or pending contact requests. |
| `POST` | `/v1/contact-requests` | `createContactRequest` | Send a new contact request. |
| `GET` | `/v1/groups` | `listGroups` | List groups the user belongs to. |
| `POST` | `/v1/groups` | `createGroup` | Create a new group conversation. |
| `POST` | `/v1/files/presign-upload` | `presignUpload` | Request upload metadata or a presigned target. |
| `GET` | `/v1/notifications` | `listNotifications` | List notifications. |
| `GET` | `/v1/settings` | `getSettings` | Fetch user settings. |
| `PATCH` | `/v1/settings` | `patchSettings` | Update user settings. |

## WebSocket API

Local URL: `ws://localhost:8080/v1/ws`

### Client operations

| Op | Purpose |
| --- | --- |
| `hello` | Start or resume a WebSocket session with device and resume metadata. |
| `ping` | Keep the connection alive. |
| `send_message` | Send a direct or group message with `client_msg_id` dedupe. |
| `ack_event` | Confirm the client processed a pushed event. |
| `mark_read` | Advance the read cursor without an extra HTTP round trip. |

### Server operations

| Op | Purpose |
| --- | --- |
| `hello_ok` | Accept the WebSocket session and return heartbeat/session metadata. |
| `pong` | Reply to `ping`. |
| `ack` | Confirm a client request was accepted. |
| `event` | Push a durable realtime event such as `message.created` or `message.read`. |
| `nack` | Reject a request with a machine-readable error. |

## Delivery semantics

- HTTP is the source of truth for durable state fetches and mutations.
- WebSocket is the source of truth for live delivery and lightweight read sync.
- Message delivery is at-least-once.
- Clients must de-duplicate by `message_id` and `client_msg_id`.
- Clients resume from the last `event_id` after reconnect.

## Local endpoints already wired in the Go server

- `GET /healthz`
- `GET /readyz`
- `GET/POST/PATCH` routes aligned to the shared contract above
- `GET /v1/ws`

Implementation references:

- `/Users/chan/Desktop/my_project/WorldChannel/schema/http/openapi.yaml`
- `/Users/chan/Desktop/my_project/WorldChannel/schema/ws/protocol.yaml`
- `/Users/chan/Desktop/my_project/WorldChannel/apps/server/internal/transport/httpapi/handler.go`
