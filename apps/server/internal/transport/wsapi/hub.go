package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"worldchannel/apps/server/internal/platform/id"
)

type Envelope struct {
	Op      string         `json:"op"`
	ReqID   string         `json:"req_id,omitempty"`
	EventID string         `json:"event_id,omitempty"`
	TS      *time.Time     `json:"ts,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
}

type sessionChecker interface {
	HasSession(ctx context.Context, sessionID string) bool
}

type clientConn interface {
	WriteJSON(v any) error
	Close() error
}

type websocketClientConn struct {
	conn *websocket.Conn
}

func (c *websocketClientConn) WriteJSON(v any) error {
	return c.conn.WriteJSON(v)
}

func (c *websocketClientConn) Close() error {
	deadline := time.Now().UTC().Add(time.Second)
	_ = c.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), deadline)
	return c.conn.Close()
}

type managedConn struct {
	mu        sync.Mutex
	conn      clientConn
	expiresAt time.Time
}

func (c *managedConn) WriteJSON(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.WriteJSON(v)
}

func (c *managedConn) Close() error {
	return c.conn.Close()
}

type Hub struct {
	mu      sync.RWMutex
	ids     *id.Generator
	checker sessionChecker
	clients map[string]map[string]*managedConn
}

func NewHub(ids *id.Generator, checkers ...sessionChecker) *Hub {
	var checker sessionChecker
	if len(checkers) > 0 {
		checker = checkers[0]
	}

	return &Hub{
		ids:     ids,
		checker: checker,
		clients: make(map[string]map[string]*managedConn),
	}
}

func WrapConn(conn *websocket.Conn, expiresAt time.Time) clientConn {
	return &managedConn{conn: &websocketClientConn{conn: conn}, expiresAt: expiresAt}
}

func (h *Hub) Register(userID, sessionID string, conn clientConn) {
	managed, ok := conn.(*managedConn)
	if !ok {
		managed = &managedConn{conn: conn}
	}

	h.mu.Lock()
	if _, ok := h.clients[userID]; !ok {
		h.clients[userID] = make(map[string]*managedConn)
	}

	previous, hasPrevious := h.clients[userID][sessionID]
	h.clients[userID][sessionID] = managed
	h.mu.Unlock()

	if hasPrevious && previous != managed {
		_ = previous.Close()
	}
}

func (h *Hub) Unregister(userID, sessionID string, conn clientConn) {
	h.mu.Lock()
	defer h.mu.Unlock()

	sessions, ok := h.clients[userID]
	if !ok {
		return
	}
	current, ok := sessions[sessionID]
	if !ok {
		return
	}
	if current != conn {
		managed, managedOK := conn.(*managedConn)
		if !managedOK || current != managed {
			if current.conn != conn {
				return
			}
		}
	}

	delete(sessions, sessionID)
	if len(sessions) == 0 {
		delete(h.clients, userID)
	}
}

func (h *Hub) RevokeSession(userID, sessionID string) {
	conn, ok := h.detach(userID, sessionID)
	if ok {
		_ = conn.Close()
	}
}

func (h *Hub) RevokeSessions(userID string, sessionIDs []string) {
	for _, sessionID := range sessionIDs {
		h.RevokeSession(userID, sessionID)
	}
}

func (h *Hub) detachIfCurrent(userID, sessionID string, current *managedConn) (*managedConn, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	sessions, ok := h.clients[userID]
	if !ok {
		return nil, false
	}

	conn, ok := sessions[sessionID]
	if !ok || conn != current {
		return nil, false
	}

	delete(sessions, sessionID)
	if len(sessions) == 0 {
		delete(h.clients, userID)
	}
	return conn, true
}

func (h *Hub) detach(userID, sessionID string) (*managedConn, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	sessions, ok := h.clients[userID]
	if !ok {
		return nil, false
	}

	conn, ok := sessions[sessionID]
	if !ok {
		return nil, false
	}

	delete(sessions, sessionID)
	if len(sessions) == 0 {
		delete(h.clients, userID)
	}
	return conn, true
}

func (h *Hub) PublishToUsers(ctx context.Context, userIDs []string, eventType string, data map[string]any) error {
	now := time.Now().UTC()
	envelope := Envelope{
		Op:      "event",
		EventID: h.ids.New("evt"),
		TS:      &now,
		Data: map[string]any{
			"type": eventType,
		},
	}
	for key, value := range data {
		envelope.Data[key] = value
	}

	type targetConn struct {
		userID    string
		sessionID string
		conn      *managedConn
	}

	h.mu.RLock()
	targets := make([]targetConn, 0)
	for _, userID := range userIDs {
		sessions := h.clients[userID]
		for sessionID, conn := range sessions {
			targets = append(targets, targetConn{userID: userID, sessionID: sessionID, conn: conn})
		}
	}
	h.mu.RUnlock()

	var publishErr error
	for _, target := range targets {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		now := time.Now().UTC()
		if !target.conn.expiresAt.IsZero() && (target.conn.expiresAt.Before(now) || target.conn.expiresAt.Equal(now)) {
			conn, ok := h.detachIfCurrent(target.userID, target.sessionID, target.conn)
			if ok {
				_ = conn.Close()
			}
			continue
		}

		if h.checker != nil && !h.checker.HasSession(ctx, target.sessionID) {
			conn, ok := h.detachIfCurrent(target.userID, target.sessionID, target.conn)
			if ok {
				_ = conn.Close()
			}
			continue
		}

		if err := target.conn.WriteJSON(envelope); err != nil {
			if publishErr == nil {
				publishErr = fmt.Errorf("write event for user %s session %s: %w", target.userID, target.sessionID, err)
			}
			conn, ok := h.detachIfCurrent(target.userID, target.sessionID, target.conn)
			if ok {
				_ = conn.Close()
			}
		}
	}

	return publishErr
}

func Decode(raw []byte) (Envelope, error) {
	var envelope Envelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return Envelope{}, fmt.Errorf("decode websocket frame: %w", err)
	}
	return envelope, nil
}
