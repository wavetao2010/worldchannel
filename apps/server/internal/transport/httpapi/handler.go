package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"worldchannel/apps/server/internal/domain/auth"
	"worldchannel/apps/server/internal/domain/contact"
	conversationdomain "worldchannel/apps/server/internal/domain/conversation"
	filedomain "worldchannel/apps/server/internal/domain/file"
	"worldchannel/apps/server/internal/domain/group"
	messagedomain "worldchannel/apps/server/internal/domain/message"
	"worldchannel/apps/server/internal/domain/model"
	"worldchannel/apps/server/internal/domain/notification"
	"worldchannel/apps/server/internal/domain/settings"
	"worldchannel/apps/server/internal/domain/user"
	"worldchannel/apps/server/internal/platform/config"
	"worldchannel/apps/server/internal/transport/wsapi"
)

type Dependencies struct {
	Auth          *auth.Service
	User          *user.Service
	Conversation  *conversationdomain.Service
	Message       *messagedomain.Service
	Contact       *contact.Service
	Group         *group.Service
	File          *filedomain.Service
	Notification  *notification.Service
	Settings      *settings.Service
	Hub           *wsapi.Hub
	HTTPAddress   string
	BuildTime     time.Time
	RuntimeConfig config.Config
}

type Handler struct {
	deps     Dependencies
	mux      *http.ServeMux
	upgrader websocket.Upgrader
	limiter  *rateLimiter
}

const (
	maxJSONBodyBytes          = 1 << 20
	wsReadLimitBytes          = maxJSONBodyBytes
	wsReadTimeout             = 60 * time.Second
	authRateLimitWindow       = time.Minute
	authRateLimitMaxRequests  = 10
	wsRateLimitWindow         = time.Minute
	wsRateLimitMaxRequests    = 30
	wsFrameRateLimitWindow    = time.Minute
	wsFrameRateLimitMaxFrames = 120
	rateLimiterSweepInterval  = 5 * time.Minute
)

func NewHandler(deps Dependencies) *Handler {
	h := &Handler{
		deps:    deps,
		mux:     http.NewServeMux(),
		limiter: newRateLimiter(rateLimiterSweepInterval),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				origin := strings.TrimSpace(r.Header.Get("Origin"))
				if origin == "" {
					return true
				}

				originURL, err := url.Parse(origin)
				if err != nil {
					return false
				}

				return strings.EqualFold(originURL.Host, r.Host)
			},
		},
	}
	h.routes()
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	requestID := strconv.FormatInt(started.UnixNano(), 10)
	w.Header().Set("X-Request-ID", requestID)
	h.mux.ServeHTTP(responseWriter{ResponseWriter: w, requestID: requestID}, r)
	log.Printf("request_id=%s method=%s path=%s duration_ms=%d", requestID, r.Method, r.URL.Path, time.Since(started).Milliseconds())
}

func (h *Handler) routes() {
	h.mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	h.mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
	h.mux.HandleFunc("/v1/auth/register", h.handleRegister)
	h.mux.HandleFunc("/v1/auth/login", h.handleLogin)
	h.mux.HandleFunc("/v1/auth/refresh", h.handleRefresh)
	h.mux.HandleFunc("/v1/auth/logout", h.withAuth(h.handleLogout))
	h.mux.HandleFunc("/v1/users/me", h.withAuth(h.handleMe))
	h.mux.HandleFunc("/v1/conversations", h.withAuth(h.handleConversations))
	h.mux.HandleFunc("/v1/conversations/direct", h.withAuth(h.handleDirectConversation))
	h.mux.HandleFunc("/v1/conversations/", h.withAuth(h.handleConversationSubresources))
	h.mux.HandleFunc("/v1/contacts", h.withAuth(h.handleContacts))
	h.mux.HandleFunc("/v1/contact-requests", h.withAuth(h.handleContactRequests))
	h.mux.HandleFunc("/v1/groups", h.withAuth(h.handleGroups))
	h.mux.HandleFunc("/v1/files/presign-upload", h.withAuth(h.handlePresignUpload))
	h.mux.HandleFunc("/v1/notifications", h.withAuth(h.handleNotifications))
	h.mux.HandleFunc("/v1/settings", h.withAuth(h.handleSettings))
	h.mux.HandleFunc("/v1/ws", h.handleWS)
}

type rateLimitEntry struct {
	windowStarted time.Time
	count         int
}

type rateLimiter struct {
	mu            sync.Mutex
	entries       map[string]rateLimitEntry
	retention     time.Duration
	sweepInterval time.Duration
	lastGC        time.Time
}

func newRateLimiter(retention time.Duration) *rateLimiter {
	return &rateLimiter{
		entries:       make(map[string]rateLimitEntry),
		retention:     retention,
		sweepInterval: retention,
	}
}

func (l *rateLimiter) Allow(key string, now time.Time, window time.Duration, maxRequests int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.lastGC.IsZero() || now.Sub(l.lastGC) >= l.sweepInterval {
		l.gc(now)
		l.lastGC = now
	}

	entry, ok := l.entries[key]
	if !ok || now.Sub(entry.windowStarted) >= window {
		l.entries[key] = rateLimitEntry{windowStarted: now, count: 1}
		return true
	}
	if entry.count >= maxRequests {
		return false
	}
	entry.count++
	l.entries[key] = entry
	return true
}

func (l *rateLimiter) gc(now time.Time) {
	for key, entry := range l.entries {
		if now.Sub(entry.windowStarted) >= l.retention {
			delete(l.entries, key)
		}
	}
}

func clientIP(r *http.Request) string {
	host := strings.TrimSpace(r.RemoteAddr)
	if host == "" {
		return "unknown"
	}
	ip, _, err := net.SplitHostPort(host)
	if err == nil && ip != "" {
		return ip
	}
	return host
}

func (h *Handler) allowRateLimit(r *http.Request, scope string, window time.Duration, maxRequests int) bool {
	key := scope + ":" + clientIP(r)
	return h.limiter.Allow(key, time.Now().UTC(), window, maxRequests)
}

func (h *Handler) requireRateLimit(w http.ResponseWriter, r *http.Request, scope string, window time.Duration, maxRequests int) bool {
	if h.allowRateLimit(r, scope, window, maxRequests) {
		return true
	}
	writeError(w, http.StatusTooManyRequests, errors.New("rate limit exceeded"))
	return false
}

type authedHandler func(http.ResponseWriter, *http.Request, string, string)

func (h *Handler) withAuth(next authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		bearer, err := parseBearerToken(r.Header.Get("Authorization"))
		if err != nil {
			writeError(w, http.StatusUnauthorized, model.ErrUnauthorized)
			return
		}
		userID, sessionID, err := h.deps.Auth.Authenticate(r.Context(), bearer)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		next(w, r, userID, sessionID)
	}
}

func (h *Handler) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !h.requireRateLimit(w, r, "auth_register", authRateLimitWindow, authRateLimitMaxRequests) {
		return
	}
	var req model.RegisterRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	resp, err := h.deps.Auth.Register(r.Context(), req)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !h.requireRateLimit(w, r, "auth_login", authRateLimitWindow, authRateLimitMaxRequests) {
		return
	}
	var req model.LoginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	resp, err := h.deps.Auth.Login(r.Context(), req)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !h.requireRateLimit(w, r, "auth_refresh", authRateLimitWindow, authRateLimitMaxRequests) {
		return
	}
	var req model.RefreshTokenRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	resp, err := h.deps.Auth.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request, _ string, _ string) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	bearer, err := parseBearerToken(r.Header.Get("Authorization"))
	if err != nil {
		writeError(w, http.StatusUnauthorized, model.ErrUnauthorized)
		return
	}
	if err := h.deps.Auth.Logout(r.Context(), bearer); err != nil {
		writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleMe(w http.ResponseWriter, r *http.Request, userID string, _ string) {
	switch r.Method {
	case http.MethodGet:
		resp, err := h.deps.User.GetMe(r.Context(), userID)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	case http.MethodPatch:
		var req model.PatchMyProfileRequest
		if err := decodeJSON(r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
		resp, err := h.deps.User.PatchMe(r.Context(), userID, req)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *Handler) handleConversations(w http.ResponseWriter, r *http.Request, userID string, _ string) {
	switch r.Method {
	case http.MethodGet:
		cursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
		limit := parseLimit(r.URL.Query().Get("limit"), 20, 100)
		resp, err := h.deps.Conversation.List(r.Context(), userID, cursor, limit)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *Handler) handleDirectConversation(w http.ResponseWriter, r *http.Request, userID string, _ string) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req model.CreateDirectConversationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	resp, status, err := h.deps.Conversation.CreateOrGetDirect(r.Context(), userID, req)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, status, resp)
}

func (h *Handler) handleConversationSubresources(w http.ResponseWriter, r *http.Request, userID string, _ string) {
	path := strings.TrimPrefix(r.URL.Path, "/v1/conversations/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 2 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	conversationID, resource := parts[0], parts[1]

	switch resource {
	case "messages":
		h.handleMessages(w, r, userID, conversationID)
	case "read":
		h.handleMarkRead(w, r, userID, conversationID)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (h *Handler) handleMessages(w http.ResponseWriter, r *http.Request, userID, conversationID string) {
	switch r.Method {
	case http.MethodGet:
		beforeSeq, err := parseBeforeSeq(r.URL.Query().Get("before_seq"))
		if err != nil {
			writeDecodeError(w, err)
			return
		}
		limit := parseLimit(r.URL.Query().Get("limit"), 50, 200)
		resp, err := h.deps.Message.List(r.Context(), userID, conversationID, beforeSeq, limit)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	case http.MethodPost:
		var req model.SendTextMessageRequest
		if err := decodeJSON(r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
		msg, err := h.deps.Message.SendText(r.Context(), userID, conversationID, req)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, msg)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *Handler) handleMarkRead(w http.ResponseWriter, r *http.Request, userID, conversationID string) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req model.MarkReadRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := h.deps.Message.MarkRead(r.Context(), userID, conversationID, req.ReadSeq); err != nil {
		writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleContacts(w http.ResponseWriter, r *http.Request, userID string, _ string) {
	switch r.Method {
	case http.MethodGet:
		resp, err := h.deps.Contact.List(r.Context(), userID)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	case http.MethodPost:
		var req model.CreateContactRequest
		if err := decodeJSON(r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
		resp, err := h.deps.Contact.CreateRequest(r.Context(), userID, req)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, resp)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *Handler) handleContactRequests(w http.ResponseWriter, r *http.Request, userID string, _ string) {
	switch r.Method {
	case http.MethodGet:
		resp, err := h.deps.Contact.ListRequests(r.Context(), userID)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	case http.MethodPost:
		w.WriteHeader(http.StatusMethodNotAllowed)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *Handler) handleGroups(w http.ResponseWriter, r *http.Request, userID string, _ string) {
	switch r.Method {
	case http.MethodGet:
		resp, err := h.deps.Group.List(r.Context(), userID)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	case http.MethodPost:
		var req model.CreateGroupRequest
		if err := decodeJSON(r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
		resp, err := h.deps.Group.Create(r.Context(), userID, req)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, resp)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *Handler) handlePresignUpload(w http.ResponseWriter, r *http.Request, _ string, _ string) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req model.PresignUploadRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	resp, err := h.deps.File.PresignUpload(r.Context(), req)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleNotifications(w http.ResponseWriter, r *http.Request, userID string, _ string) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	resp, err := h.deps.Notification.List(r.Context(), userID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleSettings(w http.ResponseWriter, r *http.Request, userID string, _ string) {
	switch r.Method {
	case http.MethodGet:
		resp, err := h.deps.Settings.Get(r.Context(), userID)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	case http.MethodPatch:
		var req model.PatchUserSettingsRequest
		if err := decodeJSON(r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
		resp, err := h.deps.Settings.Patch(r.Context(), userID, req)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *Handler) handleWS(w http.ResponseWriter, r *http.Request) {
	if !h.requireRateLimit(w, r, "ws_upgrade", wsRateLimitWindow, wsRateLimitMaxRequests) {
		return
	}

	bearer, err := parseBearerToken(r.Header.Get("Authorization"))
	if err != nil {
		writeError(w, http.StatusUnauthorized, model.ErrUnauthorized)
		return
	}
	userID, sessionID, err := h.deps.Auth.Authenticate(r.Context(), bearer)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	accessExpiresAt, err := h.deps.Auth.AccessTokenExpiresAt(bearer)
	if err != nil {
		writeDomainError(w, err)
		return
	}

	rawConn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer rawConn.Close()

	rawConn.SetReadLimit(wsReadLimitBytes)
	if err := rawConn.SetReadDeadline(time.Now().UTC().Add(wsReadTimeout)); err != nil {
		return
	}
	rawConn.SetPongHandler(func(string) error {
		return rawConn.SetReadDeadline(time.Now().UTC().Add(wsReadTimeout))
	})

	conn := wsapi.WrapConn(rawConn, accessExpiresAt)
	h.deps.Hub.Register(userID, sessionID, conn)
	defer h.deps.Hub.Unregister(userID, sessionID, conn)

	for {
		_, raw, err := rawConn.ReadMessage()
		if err != nil {
			return
		}
		if err := rawConn.SetReadDeadline(time.Now().UTC().Add(wsReadTimeout)); err != nil {
			return
		}
		if !h.limiter.Allow("ws_frame:"+sessionID, time.Now().UTC(), wsFrameRateLimitWindow, wsFrameRateLimitMaxFrames) {
			_ = conn.WriteJSON(wsapi.Envelope{Op: "nack", Data: map[string]any{"code": "rate_limited", "message": "rate limit exceeded"}})
			return
		}
		if _, _, err := h.deps.Auth.Authenticate(r.Context(), bearer); err != nil {
			_ = conn.WriteJSON(wsapi.Envelope{Op: "nack", Data: map[string]any{"code": "unauthorized", "message": model.ErrUnauthorized.Error()}})
			return
		}
		envelope, err := wsapi.Decode(raw)
		if err != nil {
			_ = conn.WriteJSON(wsapi.Envelope{Op: "nack", Data: map[string]any{"code": "bad_request", "message": "invalid frame"}})
			continue
		}
		if err := h.handleWSFrame(r.Context(), conn, userID, sessionID, envelope); err != nil {
			_ = conn.WriteJSON(wsapi.Envelope{Op: "nack", ReqID: envelope.ReqID, Data: map[string]any{"code": wsErrorCode(err), "message": err.Error()}})
		}
	}
}

func (h *Handler) handleWSFrame(ctx context.Context, conn interface{ WriteJSON(v any) error }, userID, sessionID string, envelope wsapi.Envelope) error {
	switch envelope.Op {
	case "hello":
		return conn.WriteJSON(wsapi.Envelope{Op: "hello_ok", ReqID: envelope.ReqID, Data: map[string]any{"session_id": sessionID, "user_id": userID, "heartbeat_interval_ms": 25000}})
	case "ping":
		return conn.WriteJSON(wsapi.Envelope{Op: "pong", ReqID: envelope.ReqID})
	case "ack_event":
		return conn.WriteJSON(wsapi.Envelope{Op: "ack", ReqID: envelope.ReqID, Data: map[string]any{"accepted": true}})
	case "mark_read":
		conversationID, readSeq, err := parseMarkReadFrame(envelope)
		if err != nil {
			return err
		}
		if err := h.deps.Message.MarkRead(ctx, userID, conversationID, readSeq); err != nil {
			return err
		}
		return conn.WriteJSON(wsapi.Envelope{Op: "ack", ReqID: envelope.ReqID, Data: map[string]any{"accepted": true, "conversation_id": conversationID, "read_seq": readSeq}})
	case "send_message":
		conversationID, req, err := parseSendMessageFrame(envelope)
		if err != nil {
			return err
		}
		msg, err := h.deps.Message.SendText(ctx, userID, conversationID, req)
		if err != nil {
			return err
		}
		return conn.WriteJSON(wsapi.Envelope{Op: "ack", ReqID: envelope.ReqID, Data: map[string]any{"accepted": true, "message_id": msg.MessageID, "conversation_id": msg.ConversationID, "seq": msg.Seq}})
	default:
		return fmt.Errorf("validate op: %w", model.ErrInvalidInput)
	}
}

func parseMarkReadFrame(envelope wsapi.Envelope) (string, int64, error) {
	conversationID, ok := envelope.Data["conversation_id"].(string)
	if !ok || strings.TrimSpace(conversationID) == "" {
		return "", 0, fmt.Errorf("validate conversation_id: %w", model.ErrInvalidInput)
	}

	readSeqRaw, ok := envelope.Data["read_seq"].(float64)
	if !ok || math.Trunc(readSeqRaw) != readSeqRaw {
		return "", 0, fmt.Errorf("validate read_seq: %w", model.ErrInvalidInput)
	}
	readSeq := int64(readSeqRaw)
	if readSeq < 0 {
		return "", 0, fmt.Errorf("validate read_seq: %w", model.ErrInvalidInput)
	}

	return strings.TrimSpace(conversationID), readSeq, nil
}

func parseSendMessageFrame(envelope wsapi.Envelope) (string, model.SendTextMessageRequest, error) {
	conversationID, ok := envelope.Data["conversation_id"].(string)
	if !ok || strings.TrimSpace(conversationID) == "" {
		return "", model.SendTextMessageRequest{}, fmt.Errorf("validate conversation_id: %w", model.ErrInvalidInput)
	}
	clientMsgID, ok := envelope.Data["client_msg_id"].(string)
	if !ok || strings.TrimSpace(clientMsgID) == "" {
		return "", model.SendTextMessageRequest{}, fmt.Errorf("validate client_msg_id: %w", model.ErrInvalidInput)
	}
	kind, ok := envelope.Data["kind"].(string)
	if !ok || kind != "text" {
		return "", model.SendTextMessageRequest{}, fmt.Errorf("unsupported message kind: %w", model.ErrInvalidInput)
	}
	content, ok := envelope.Data["content"].(map[string]any)
	if !ok {
		return "", model.SendTextMessageRequest{}, fmt.Errorf("validate content: %w", model.ErrInvalidInput)
	}
	text, ok := content["text"].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", model.SendTextMessageRequest{}, fmt.Errorf("validate content.text: %w", model.ErrInvalidInput)
	}

	return strings.TrimSpace(conversationID), model.SendTextMessageRequest{
		ClientMsgID: strings.TrimSpace(clientMsgID),
		Text:        strings.TrimSpace(text),
	}, nil
}

func wsErrorCode(err error) string {
	switch {
	case errors.Is(err, model.ErrInvalidInput):
		return "bad_request"
	case errors.Is(err, model.ErrUnauthorized):
		return "unauthorized"
	case errors.Is(err, model.ErrNotFound):
		return "not_found"
	case errors.Is(err, model.ErrConflict):
		return "conflict"
	default:
		return "internal_error"
	}
}

func parseBearerToken(raw string) (string, error) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") || strings.TrimSpace(fields[1]) == "" {
		return "", model.ErrUnauthorized
	}
	return fields[1], nil
}

func parseBeforeSeq(raw string) (int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}

	value, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || value < 0 {
		return 0, fmt.Errorf("validate before_seq: %w", model.ErrInvalidInput)
	}
	return value, nil
}

func parseLimit(raw string, fallback, max int) int {
	if fallback <= 0 {
		fallback = 1
	}
	if max < fallback {
		max = fallback
	}

	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || value <= 0 {
		return fallback
	}
	if value > max {
		return max
	}
	return value
}

var errRequestBodyTooLarge = errors.New("request body too large")

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()

	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxJSONBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return fmt.Errorf("decode json body: %w", errRequestBodyTooLarge)
		}
		return fmt.Errorf("decode json body: %w", err)
	}

	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return fmt.Errorf("decode json body: %w", model.ErrInvalidInput)
		}
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return fmt.Errorf("decode json body: %w", errRequestBodyTooLarge)
		}
		return fmt.Errorf("decode json body: %w", err)
	}

	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, model.ErrorResponse{Code: http.StatusText(status), Message: err.Error()})
}

func writeDecodeError(w http.ResponseWriter, err error) {
	if errors.Is(err, errRequestBodyTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	writeError(w, http.StatusBadRequest, err)
}

func writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, model.ErrInvalidInput):
		writeDecodeError(w, err)
	case errors.Is(err, model.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, err)
	case errors.Is(err, model.ErrNotFound):
		writeError(w, http.StatusNotFound, err)
	case errors.Is(err, model.ErrConflict):
		writeError(w, http.StatusConflict, err)
	default:
		writeError(w, http.StatusInternalServerError, errors.New("internal server error"))
	}
}

type responseWriter struct {
	http.ResponseWriter
	requestID string
}

func (w responseWriter) Header() http.Header {
	header := w.ResponseWriter.Header()
	header.Set("X-Request-ID", w.requestID)
	return header
}

func (w responseWriter) WriteHeader(statusCode int) {
	w.Header().Set("X-Request-ID", w.requestID)
	w.ResponseWriter.WriteHeader(statusCode)
}

func (w responseWriter) Write(p []byte) (int, error) {
	w.Header().Set("X-Request-ID", w.requestID)
	return w.ResponseWriter.Write(p)
}

func (w responseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("response writer does not support hijacking")
	}
	return hijacker.Hijack()
}

func (w responseWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}
