package wsapi

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"worldchannel/apps/server/internal/platform/id"
)

type stubConn struct {
	mu          sync.Mutex
	closeCalls  int
	writeCalls  int
	writeGate   chan struct{}
	writeWait   chan struct{}
	writeErr    error
	lastPayload any
}

func (c *stubConn) WriteJSON(v any) error {
	c.mu.Lock()
	c.writeCalls++
	c.lastPayload = v
	writeGate := c.writeGate
	writeWait := c.writeWait
	writeErr := c.writeErr
	c.mu.Unlock()

	if writeWait != nil {
		close(writeWait)
	}
	if writeGate != nil {
		<-writeGate
	}
	return writeErr
}

func (c *stubConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeCalls++
	return nil
}

func (c *stubConn) closedCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closeCalls
}

type stubSessionChecker struct {
	sessions map[string]bool
}

func (s *stubSessionChecker) HasSession(_ context.Context, sessionID string) bool {
	return s.sessions[sessionID]
}

func TestHubRegisterReplacesExistingConnection(t *testing.T) {
	t.Parallel()

	hub := NewHub(id.NewGenerator())
	first := &stubConn{}
	second := &stubConn{}

	hub.Register("user-1", "session-1", first)
	hub.Register("user-1", "session-1", second)

	if got := first.closedCount(); got != 1 {
		t.Fatalf("first connection closeCalls = %d, want 1", got)
	}

	hub.Unregister("user-1", "session-1", first)
	if got := len(hub.clients["user-1"]); got != 1 {
		t.Fatalf("connections after unregistering stale conn = %d, want 1", got)
	}

	hub.Unregister("user-1", "session-1", second)
	if _, ok := hub.clients["user-1"]; ok {
		t.Fatal("user connections still registered after unregistering active conn")
	}
}

func TestHubRevokeSessionClosesOnlyActiveConnection(t *testing.T) {
	t.Parallel()

	hub := NewHub(id.NewGenerator())
	conn := &stubConn{}

	hub.Register("user-1", "session-1", conn)
	hub.RevokeSession("user-1", "session-1")

	if got := conn.closedCount(); got != 1 {
		t.Fatalf("Close() calls = %d, want 1", got)
	}
	if _, ok := hub.clients["user-1"]; ok {
		t.Fatal("user connections still registered after revoke")
	}
}

func TestHubPublishReturnsErrorAndDetachesBrokenConnection(t *testing.T) {
	t.Parallel()

	hub := NewHub(id.NewGenerator())
	conn := &stubConn{writeErr: context.DeadlineExceeded}

	hub.Register("user-1", "session-1", conn)

	err := hub.PublishToUsers(context.Background(), []string{"user-1"}, "message.created", map[string]any{"conversation_id": "conv-1"})
	if err == nil {
		t.Fatal("PublishToUsers() error = nil, want write error")
	}
	if !strings.Contains(err.Error(), "session-1") {
		t.Fatalf("PublishToUsers() error = %v, want session context", err)
	}
	if got := conn.closedCount(); got != 1 {
		t.Fatalf("Close() calls = %d, want 1", got)
	}
	if _, ok := hub.clients["user-1"]; ok {
		t.Fatal("broken connection still registered after publish error")
	}
}

func TestHubPublishDetachesMissingSessionBeforeWrite(t *testing.T) {
	t.Parallel()

	hub := NewHub(id.NewGenerator())
	conn := &stubConn{}

	hub.Register("user-1", "session-1", conn)
	hub.checker = &stubSessionChecker{sessions: map[string]bool{"session-1": false}}

	if err := hub.PublishToUsers(context.Background(), []string{"user-1"}, "message.created", map[string]any{"conversation_id": "conv-1"}); err != nil {
		t.Fatalf("PublishToUsers() error = %v", err)
	}
	if conn.writeCalls != 0 {
		t.Fatalf("WriteJSON() calls = %d, want 0", conn.writeCalls)
	}
	if got := conn.closedCount(); got != 1 {
		t.Fatalf("Close() calls = %d, want 1", got)
	}
	if _, ok := hub.clients["user-1"]; ok {
		t.Fatal("missing session still registered after publish")
	}
}

func TestHubPublishDetachesExpiredConnectionBeforeWrite(t *testing.T) {
	t.Parallel()

	hub := NewHub(id.NewGenerator())
	conn := &stubConn{}
	expired := &managedConn{conn: conn, expiresAt: time.Now().UTC().Add(-time.Second)}

	hub.Register("user-1", "session-1", expired)

	if err := hub.PublishToUsers(context.Background(), []string{"user-1"}, "message.created", map[string]any{"conversation_id": "conv-1"}); err != nil {
		t.Fatalf("PublishToUsers() error = %v", err)
	}
	if conn.writeCalls != 0 {
		t.Fatalf("WriteJSON() calls = %d, want 0", conn.writeCalls)
	}
	if got := conn.closedCount(); got != 1 {
		t.Fatalf("Close() calls = %d, want 1", got)
	}
	if _, ok := hub.clients["user-1"]; ok {
		t.Fatal("expired connection still registered after publish")
	}
}

func TestHubPublishKeepsReplacementConnectionOnStaleWriteFailure(t *testing.T) {
	t.Parallel()

	hub := NewHub(id.NewGenerator())
	stale := &stubConn{writeErr: context.DeadlineExceeded}
	replacement := &stubConn{}

	hub.Register("user-1", "session-1", stale)

	hub.mu.RLock()
	snapshotted := hub.clients["user-1"]["session-1"]
	hub.mu.RUnlock()

	hub.Register("user-1", "session-1", replacement)

	now := time.Now().UTC()
	envelope := Envelope{Op: "event", EventID: "evt-1", TS: &now, Data: map[string]any{"type": "message.created"}}
	if err := snapshotted.WriteJSON(envelope); err == nil {
		t.Fatal("WriteJSON() error = nil, want failure")
	}
	if conn, ok := hub.detachIfCurrent("user-1", "session-1", snapshotted); ok {
		_ = conn.Close()
	}

	hub.mu.RLock()
	current := hub.clients["user-1"]["session-1"]
	hub.mu.RUnlock()
	if current == nil {
		t.Fatal("replacement connection missing after stale detach")
	}
	if current.conn != replacement {
		t.Fatal("replacement connection was replaced by stale detach")
	}
	if got := replacement.closedCount(); got != 0 {
		t.Fatalf("replacement Close() calls = %d, want 0", got)
	}
}

func TestHubPublishDoesNotBlockRevokeOnWrite(t *testing.T) {
	t.Parallel()

	hub := NewHub(id.NewGenerator())
	conn := &stubConn{
		writeGate: make(chan struct{}),
		writeWait: make(chan struct{}),
	}
	hub.Register("user-1", "session-1", conn)

	publishDone := make(chan error, 1)
	go func() {
		publishDone <- hub.PublishToUsers(context.Background(), []string{"user-1"}, "message.created", map[string]any{"conversation_id": "conv-1"})
	}()

	<-conn.writeWait

	revokeDone := make(chan struct{})
	go func() {
		hub.RevokeSession("user-1", "session-1")
		close(revokeDone)
	}()

	select {
	case <-revokeDone:
	case <-time.After(time.Second):
		t.Fatal("RevokeSession() blocked on in-flight websocket write")
	}

	close(conn.writeGate)
	if err := <-publishDone; err != nil {
		t.Fatalf("PublishToUsers() error = %v", err)
	}

	if got := conn.closedCount(); got != 1 {
		t.Fatalf("Close() calls after revoke = %d, want 1", got)
	}
}
