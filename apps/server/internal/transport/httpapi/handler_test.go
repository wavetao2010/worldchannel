package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"worldchannel/apps/server/internal/domain/auth"
	conversationdomain "worldchannel/apps/server/internal/domain/conversation"
	messagedomain "worldchannel/apps/server/internal/domain/message"
	"worldchannel/apps/server/internal/domain/model"
	"worldchannel/apps/server/internal/domain/notification"
	"worldchannel/apps/server/internal/platform/config"
	"worldchannel/apps/server/internal/platform/id"
	"worldchannel/apps/server/internal/platform/store/memory"
	"worldchannel/apps/server/internal/transport/wsapi"
)

func TestHandleWSAcceptsCaseInsensitiveBearerAuthorization(t *testing.T) {
	t.Parallel()

	handler, token := newTestWSHandler(t)
	server := httptest.NewServer(handler)
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/v1/ws"
	dialer := websocket.Dialer{}
	headers := http.Header{}
	headers.Set("Authorization", "bearer "+token)
	headers.Set("Origin", server.URL)

	conn, resp, err := dialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer conn.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("Dial() status = %d, want %d", resp.StatusCode, http.StatusSwitchingProtocols)
	}
}

func TestHandleMessagesRejectsInvalidBeforeSeq(t *testing.T) {
	t.Parallel()

	handler, authService, token := newTestWSHandlerWithAuth(t)
	ctx := context.Background()

	peerSession, err := authService.Register(ctx, model.RegisterRequest{
		Username:    "bob",
		Password:    "password123",
		DisplayName: "Bob",
		DeviceName:  "iphone",
	})
	if err != nil {
		t.Fatalf("Register() peer error = %v", err)
	}

	userID, _, err := authService.Authenticate(ctx, token)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}

	conversation, _, err := handler.deps.Conversation.CreateOrGetDirect(ctx, userID, model.CreateDirectConversationRequest{PeerUserID: peerSession.User.UserID})
	if err != nil {
		t.Fatalf("CreateOrGetDirect() error = %v", err)
	}

	tests := []struct {
		name      string
		beforeSeq string
	}{
		{name: "non-numeric", beforeSeq: "abc"},
		{name: "negative", beforeSeq: "-1"},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(http.MethodGet, "/v1/conversations/"+conversation.ConversationID+"/messages?before_seq="+tt.beforeSeq, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}

			var resp model.ErrorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("json.Unmarshal() error = %v", err)
			}
			if !strings.Contains(resp.Message, "validate before_seq") {
				t.Fatalf("message = %q, want before_seq validation error", resp.Message)
			}
		})
	}
}

func TestHandleWSRejectsCrossOriginUpgrade(t *testing.T) {
	t.Parallel()

	handler, token := newTestWSHandler(t)
	server := httptest.NewServer(handler)
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/v1/ws"
	dialer := websocket.Dialer{}
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+token)
	headers.Set("Origin", "http://evil.example")

	conn, resp, err := dialer.Dial(wsURL, headers)
	if err == nil {
		conn.Close()
		t.Fatal("Dial() error = nil, want origin rejection")
	}
	if resp == nil {
		t.Fatal("Dial() response = nil, want HTTP response")
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("Dial() status = %d, want %d", resp.StatusCode, http.StatusForbidden)
	}
}

func TestHandleWSAllowsSameHostOrigin(t *testing.T) {
	t.Parallel()

	handler, token := newTestWSHandler(t)
	server := httptest.NewServer(handler)
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/v1/ws"
	dialer := websocket.Dialer{}
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+token)
	headers.Set("Origin", server.URL)

	conn, resp, err := dialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer conn.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("Dial() status = %d, want %d", resp.StatusCode, http.StatusSwitchingProtocols)
	}
}

func TestHandleWSRejectsMalformedFrame(t *testing.T) {
	t.Parallel()

	handler, token := newTestWSHandler(t)
	server := httptest.NewServer(handler)
	defer server.Close()

	conn := mustDialWS(t, server.URL, token, "")
	defer conn.Close()

	if err := conn.WriteMessage(websocket.TextMessage, []byte("{")); err != nil {
		t.Fatalf("WriteMessage() error = %v", err)
	}

	envelope := mustReadEnvelope(t, conn)
	if envelope.Op != "nack" {
		t.Fatalf("response op = %q, want nack", envelope.Op)
	}
	if envelope.Data["code"] != "bad_request" {
		t.Fatalf("response code = %v, want bad_request", envelope.Data["code"])
	}
}

func TestHandleWSRejectsMalformedFrameAfterSessionRevocation(t *testing.T) {
	t.Parallel()

	handler, authService, token := newTestWSHandlerWithoutRevoker(t)
	server := httptest.NewServer(handler)
	defer server.Close()

	conn := mustDialWS(t, server.URL, token, "")
	defer conn.Close()

	if err := authService.Logout(context.Background(), token); err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte("{")); err != nil {
		t.Fatalf("WriteMessage() error = %v", err)
	}

	envelope := mustReadEnvelope(t, conn)
	if envelope.Op != "nack" {
		t.Fatalf("response op = %q, want nack", envelope.Op)
	}
	if envelope.Data["code"] != "unauthorized" {
		t.Fatalf("response code = %v, want unauthorized", envelope.Data["code"])
	}
}

func TestWSNackErrorCodeMapping(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "invalid input", err: fmt.Errorf("wrap: %w", model.ErrInvalidInput), want: "bad_request"},
		{name: "unauthorized", err: fmt.Errorf("wrap: %w", model.ErrUnauthorized), want: "unauthorized"},
		{name: "not found", err: fmt.Errorf("wrap: %w", model.ErrNotFound), want: "not_found"},
		{name: "conflict", err: fmt.Errorf("wrap: %w", model.ErrConflict), want: "conflict"},
		{name: "internal", err: errors.New("boom"), want: "internal_error"},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := wsErrorCode(tt.err); got != tt.want {
				t.Fatalf("wsErrorCode(%v) = %q, want %q", tt.err, got, tt.want)
			}
		})
	}
}

func TestHandleEmptyNotificationsSerializesItemsAsEmptyArray(t *testing.T) {
	t.Parallel()

	handler, token := newTestWSHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/v1/notifications", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("body = %s, want items serialized as []", rec.Body.String())
	}

	var resp model.ListNotificationsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if resp.Items == nil {
		t.Fatal("Items = nil, want empty slice")
	}
	if len(resp.Items) != 0 {
		t.Fatalf("len(Items) = %d, want 0", len(resp.Items))
	}
}

func TestHandleRegisterRejectsOversizedJSONBody(t *testing.T) {
	t.Parallel()

	handler, _ := newTestWSHandler(t)
	body := `{"username":"alice","password":"password123","display_name":"Alice","device_name":"` + strings.Repeat("a", maxJSONBodyBytes) + `"}`

	req := httptest.NewRequest(http.MethodPost, "/v1/auth/register", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
	}

	var resp model.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if resp.Message != "decode json body: request body too large" {
		t.Fatalf("message = %q, want %q", resp.Message, "decode json body: request body too large")
	}
}

func TestHandleWSRejectsUnsupportedOpAsBadRequest(t *testing.T) {
	t.Parallel()

	handler, token := newTestWSHandler(t)
	server := httptest.NewServer(handler)
	defer server.Close()

	conn := mustDialWS(t, server.URL, token, "")
	defer conn.Close()

	if err := conn.WriteJSON(wsapi.Envelope{Op: "wat", ReqID: "req-1", Data: map[string]any{}}); err != nil {
		t.Fatalf("WriteJSON() error = %v", err)
	}

	envelope := mustReadEnvelope(t, conn)
	if envelope.Op != "nack" {
		t.Fatalf("response op = %q, want nack", envelope.Op)
	}
	if envelope.ReqID != "req-1" {
		t.Fatalf("response req_id = %q, want %q", envelope.ReqID, "req-1")
	}
	if envelope.Data["code"] != "bad_request" {
		t.Fatalf("response code = %v, want bad_request", envelope.Data["code"])
	}
}

func TestHandleRegisterRateLimit(t *testing.T) {
	t.Parallel()

	handler, _ := newTestWSHandler(t)

	for i := range authRateLimitMaxRequests {
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/register", strings.NewReader("{}"))
		req.RemoteAddr = "203.0.113.10:1234"
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("request %d status = %d, want %d", i+1, rec.Code, http.StatusBadRequest)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/auth/register", strings.NewReader("{}"))
	req.RemoteAddr = "203.0.113.10:1234"
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited status = %d, want %d", rec.Code, http.StatusTooManyRequests)
	}
}

func TestHandleWSRateLimit(t *testing.T) {
	t.Parallel()

	handler, _ := newTestWSHandler(t)

	for i := range wsRateLimitMaxRequests {
		req := httptest.NewRequest(http.MethodGet, "/v1/ws", nil)
		req.RemoteAddr = "203.0.113.20:5678"
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("request %d status = %d, want %d", i+1, rec.Code, http.StatusUnauthorized)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/ws", nil)
	req.RemoteAddr = "203.0.113.20:5678"
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited status = %d, want %d", rec.Code, http.StatusTooManyRequests)
	}
}

func TestHandleWSFrameRateLimit(t *testing.T) {
	t.Parallel()

	handler, token := newTestWSHandler(t)
	server := httptest.NewServer(handler)
	defer server.Close()

	conn := mustDialWS(t, server.URL, token, "")
	defer conn.Close()

	for i := 0; i < wsFrameRateLimitMaxFrames; i++ {
		if err := conn.WriteJSON(wsapi.Envelope{Op: "ping", ReqID: fmt.Sprintf("req-%d", i)}); err != nil {
			t.Fatalf("WriteJSON() error = %v", err)
		}
		envelope := mustReadEnvelope(t, conn)
		if envelope.Op != "pong" {
			t.Fatalf("response op = %q, want pong", envelope.Op)
		}
	}

	if err := conn.WriteJSON(wsapi.Envelope{Op: "ping", ReqID: "rate-limit"}); err != nil {
		t.Fatalf("WriteJSON() error = %v", err)
	}
	envelope := mustReadEnvelopeOrClose(t, conn)
	if envelope.Op == "" {
		return
	}
	if envelope.Op != "nack" {
		t.Fatalf("response op = %q, want nack", envelope.Op)
	}
	if envelope.Data["code"] != "rate_limited" {
		t.Fatalf("response code = %v, want rate_limited", envelope.Data["code"])
	}
}

func TestRateLimiterSweepsOnInterval(t *testing.T) {
	t.Parallel()

	retention := 5 * time.Minute
	start := time.Now().UTC()
	limiter := newRateLimiter(retention)
	limiter.entries["stale"] = rateLimitEntry{windowStarted: start.Add(-2 * retention), count: 1}
	limiter.lastGC = start

	if !limiter.Allow("active", start.Add(time.Minute), time.Minute, 10) {
		t.Fatal("Allow() before sweep interval = false, want true")
	}
	if _, ok := limiter.entries["stale"]; !ok {
		t.Fatal("gc ran before sweep interval elapsed")
	}

	if !limiter.Allow("later", start.Add(retention+time.Second), time.Minute, 10) {
		t.Fatal("Allow() after sweep interval = false, want true")
	}
	if _, ok := limiter.entries["stale"]; ok {
		t.Fatal("stale entry still present after sweep interval elapsed")
	}
}

func TestHandleWSDisconnectsAfterSessionRevocation(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	ids := id.NewGenerator()
	hub := wsapi.NewHub(ids, store)
	authService := auth.NewService(store, ids, "test-secret", hub)
	conversationService := conversationdomain.NewService(store, ids)
	messageService := messagedomain.NewService(store, ids, hub)
	notificationService := notification.NewService(store)

	session, err := authService.Register(context.Background(), model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	handler := NewHandler(Dependencies{
		Auth:         authService,
		Conversation: conversationService,
		Message:      messageService,
		Notification: notificationService,
		Hub:          hub,
		RuntimeConfig: config.Config{
			HTTPHost: "127.0.0.1",
			HTTPPort: 8080,
		},
	})

	server := httptest.NewServer(handler)
	defer server.Close()

	conn := mustDialWS(t, server.URL, session.Tokens.AccessToken, "")
	defer conn.Close()

	if err := authService.Logout(context.Background(), session.Tokens.AccessToken); err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	_ = conn.WriteJSON(wsapi.Envelope{Op: "ping", ReqID: "req-1"})

	envelope := mustReadEnvelopeOrClose(t, conn)
	if envelope.Op == "" {
		return
	}
	if envelope.Op != "nack" {
		t.Fatalf("response op = %q, want nack", envelope.Op)
	}
	if envelope.Data["code"] != "unauthorized" {
		t.Fatalf("response code = %v, want unauthorized", envelope.Data["code"])
	}
}

func newTestWSHandlerWithoutRevoker(t *testing.T) (*Handler, *auth.Service, string) {
	t.Helper()

	store := memory.NewStore()
	ids := id.NewGenerator()
	hub := wsapi.NewHub(ids, store)
	authService := auth.NewService(store, ids, "test-secret")
	conversationService := conversationdomain.NewService(store, ids)
	messageService := messagedomain.NewService(store, ids, hub)
	notificationService := notification.NewService(store)

	session, err := authService.Register(context.Background(), model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	return NewHandler(Dependencies{
		Auth:         authService,
		Conversation: conversationService,
		Message:      messageService,
		Notification: notificationService,
		Hub:          hub,
		RuntimeConfig: config.Config{
			HTTPHost: "127.0.0.1",
			HTTPPort: 8080,
		},
	}), authService, session.Tokens.AccessToken
}

func newTestWSHandlerWithAuth(t *testing.T) (*Handler, *auth.Service, string) {
	t.Helper()

	store := memory.NewStore()
	ids := id.NewGenerator()
	hub := wsapi.NewHub(ids, store)
	authService := auth.NewService(store, ids, "test-secret", hub)
	conversationService := conversationdomain.NewService(store, ids)
	messageService := messagedomain.NewService(store, ids, hub)
	notificationService := notification.NewService(store)

	session, err := authService.Register(context.Background(), model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	return NewHandler(Dependencies{
		Auth:         authService,
		Conversation: conversationService,
		Message:      messageService,
		Notification: notificationService,
		Hub:          hub,
		RuntimeConfig: config.Config{
			HTTPHost: "127.0.0.1",
			HTTPPort: 8080,
		},
	}), authService, session.Tokens.AccessToken
}

func newTestWSHandler(t *testing.T) (*Handler, string) {
	t.Helper()

	handler, _, token := newTestWSHandlerWithAuth(t)
	return handler, token
}

func mustDialWS(t *testing.T, serverURL, token, origin string) *websocket.Conn {
	t.Helper()

	wsURL := "ws" + strings.TrimPrefix(serverURL, "http") + "/v1/ws"
	dialer := websocket.Dialer{}
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+token)
	if origin != "" {
		headers.Set("Origin", origin)
	}

	conn, _, err := dialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	return conn
}

func mustReadEnvelope(t *testing.T, conn *websocket.Conn) wsapi.Envelope {
	t.Helper()

	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage() error = %v", err)
	}

	var envelope wsapi.Envelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	return envelope
}

func mustReadEnvelopeOrClose(t *testing.T, conn *websocket.Conn) wsapi.Envelope {
	t.Helper()

	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		if closeErr, ok := err.(*websocket.CloseError); ok && (closeErr.Code == websocket.CloseAbnormalClosure || closeErr.Code == websocket.CloseNormalClosure) {
			return wsapi.Envelope{}
		}
		if strings.Contains(err.Error(), "connection reset by peer") {
			return wsapi.Envelope{}
		}
		t.Fatalf("ReadMessage() error = %v", err)
	}

	var envelope wsapi.Envelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	return envelope
}
