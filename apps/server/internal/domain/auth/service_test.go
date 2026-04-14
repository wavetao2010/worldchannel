package auth

import (
	"context"
	"errors"
	"sync"
	"testing"

	"worldchannel/apps/server/internal/domain/model"
	"worldchannel/apps/server/internal/platform/id"
	"worldchannel/apps/server/internal/platform/store/memory"
)

type revokerStub struct {
	mu sync.Mutex

	calls []struct {
		userID    string
		sessionID string
	}
	bulkCalls []struct {
		userID     string
		sessionIDs []string
	}
}

func (r *revokerStub) RevokeSession(userID, sessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.calls = append(r.calls, struct {
		userID    string
		sessionID string
	}{userID: userID, sessionID: sessionID})
}

func (r *revokerStub) RevokeSessions(userID string, sessionIDs []string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	copied := append([]string(nil), sessionIDs...)
	r.bulkCalls = append(r.bulkCalls, struct {
		userID     string
		sessionIDs []string
	}{userID: userID, sessionIDs: copied})
}

func TestServiceRegisterAndAuthenticate(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	service := NewService(store, id.NewGenerator(), "test-secret")

	session, err := service.Register(context.Background(), model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	userID, sessionID, err := service.Authenticate(context.Background(), session.Tokens.AccessToken)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if userID != session.User.UserID {
		t.Fatalf("Authenticate() userID = %q, want %q", userID, session.User.UserID)
	}
	if sessionID == "" {
		t.Fatal("Authenticate() returned empty sessionID")
	}
}

func TestServiceRegisterRejectsDuplicateUsername(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	service := NewService(store, id.NewGenerator(), "test-secret")
	ctx := context.Background()

	request := model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	}

	if _, err := service.Register(ctx, request); err != nil {
		t.Fatalf("first Register() error = %v", err)
	}

	if _, err := service.Register(ctx, request); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("second Register() error = %v, want conflict", err)
	}
}

func TestServiceAuthenticateRejectsMalformedToken(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	service := NewService(store, id.NewGenerator(), "test-secret")

	if _, _, err := service.Authenticate(context.Background(), "not-a-token"); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("Authenticate() error = %v, want unauthorized", err)
	}
}

func TestServiceRefreshRotatesRefreshToken(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	service := NewService(store, id.NewGenerator(), "test-secret")
	ctx := context.Background()

	session, err := service.Register(ctx, model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	refreshed, err := service.Refresh(ctx, session.Tokens.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if refreshed.Tokens.RefreshToken == session.Tokens.RefreshToken {
		t.Fatal("Refresh() did not rotate refresh token")
	}
	if refreshed.Tokens.AccessToken == "" {
		t.Fatal("Refresh() returned empty access token")
	}
}

func TestServiceLoginTrimsUsername(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	service := NewService(store, id.NewGenerator(), "test-secret")
	ctx := context.Background()

	if _, err := service.Register(ctx, model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	if _, err := service.Login(ctx, model.LoginRequest{
		Login:      "  alice  ",
		Password:   "password123",
		DeviceName: "macbook",
	}); err != nil {
		t.Fatalf("Login() error = %v", err)
	}
}

func TestServiceRefreshInvalidatesPreviousRefreshToken(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	service := NewService(store, id.NewGenerator(), "test-secret")
	ctx := context.Background()

	session, err := service.Register(ctx, model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	if _, err := service.Refresh(ctx, session.Tokens.RefreshToken); err != nil {
		t.Fatalf("first Refresh() error = %v", err)
	}

	if _, err := service.Refresh(ctx, session.Tokens.RefreshToken); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("second Refresh() error = %v, want unauthorized", err)
	}
}

func TestServiceRefreshInvalidatesPreviousAccessToken(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	service := NewService(store, id.NewGenerator(), "test-secret")
	ctx := context.Background()

	session, err := service.Register(ctx, model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	refreshed, err := service.Refresh(ctx, session.Tokens.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}

	if _, _, err := service.Authenticate(ctx, session.Tokens.AccessToken); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("Authenticate() with stale access token error = %v, want unauthorized", err)
	}
	if _, _, err := service.Authenticate(ctx, refreshed.Tokens.AccessToken); err != nil {
		t.Fatalf("Authenticate() with refreshed access token error = %v", err)
	}
}

func TestServiceRefreshRevokesPreviousSession(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	revoker := &revokerStub{}
	service := NewService(store, id.NewGenerator(), "test-secret", revoker)
	ctx := context.Background()

	session, err := service.Register(ctx, model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	userID, sessionID, err := service.Authenticate(ctx, session.Tokens.AccessToken)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}

	if _, err := service.Refresh(ctx, session.Tokens.RefreshToken); err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if len(revoker.calls) != 1 {
		t.Fatalf("RevokeSession() calls = %d, want 1", len(revoker.calls))
	}
	if revoker.calls[0].userID != userID || revoker.calls[0].sessionID != sessionID {
		t.Fatalf("RevokeSession() = (%q, %q), want (%q, %q)", revoker.calls[0].userID, revoker.calls[0].sessionID, userID, sessionID)
	}
}

func TestServiceRefreshRevokesRotatedSessionFamilyOnReplay(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	revoker := &revokerStub{}
	service := NewService(store, id.NewGenerator(), "test-secret", revoker)
	ctx := context.Background()

	session, err := service.Register(ctx, model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	refreshed, err := service.Refresh(ctx, session.Tokens.RefreshToken)
	if err != nil {
		t.Fatalf("first Refresh() error = %v", err)
	}

	_, refreshedSessionID, err := service.Authenticate(ctx, refreshed.Tokens.AccessToken)
	if err != nil {
		t.Fatalf("Authenticate() with refreshed access token error = %v", err)
	}

	if _, err := service.Refresh(ctx, session.Tokens.RefreshToken); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("second Refresh() with replayed token error = %v, want unauthorized", err)
	}
	if _, _, err := service.Authenticate(ctx, refreshed.Tokens.AccessToken); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("Authenticate() after replay error = %v, want unauthorized", err)
	}
	if _, err := service.Refresh(ctx, refreshed.Tokens.RefreshToken); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("Refresh() with rotated token after replay error = %v, want unauthorized", err)
	}
	if len(revoker.bulkCalls) != 1 {
		t.Fatalf("RevokeSessions() calls = %d, want 1", len(revoker.bulkCalls))
	}
	if len(revoker.bulkCalls[0].sessionIDs) != 1 || revoker.bulkCalls[0].sessionIDs[0] != refreshedSessionID {
		t.Fatalf("RevokeSessions() sessionIDs = %v, want [%q]", revoker.bulkCalls[0].sessionIDs, refreshedSessionID)
	}
}

func TestServiceRefreshRevokesLatestSessionFamilyOnRotatedTokenReplay(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	revoker := &revokerStub{}
	service := NewService(store, id.NewGenerator(), "test-secret", revoker)
	ctx := context.Background()

	session, err := service.Register(ctx, model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	rotatedOnce, err := service.Refresh(ctx, session.Tokens.RefreshToken)
	if err != nil {
		t.Fatalf("first Refresh() error = %v", err)
	}
	rotatedTwice, err := service.Refresh(ctx, rotatedOnce.Tokens.RefreshToken)
	if err != nil {
		t.Fatalf("second Refresh() error = %v", err)
	}

	_, latestSessionID, err := service.Authenticate(ctx, rotatedTwice.Tokens.AccessToken)
	if err != nil {
		t.Fatalf("Authenticate() with latest access token error = %v", err)
	}

	if _, err := service.Refresh(ctx, rotatedOnce.Tokens.RefreshToken); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("Refresh() with replayed rotated token error = %v, want unauthorized", err)
	}
	if _, _, err := service.Authenticate(ctx, rotatedTwice.Tokens.AccessToken); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("Authenticate() after rotated replay error = %v, want unauthorized", err)
	}
	if _, err := service.Refresh(ctx, rotatedTwice.Tokens.RefreshToken); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("Refresh() with latest token after replay error = %v, want unauthorized", err)
	}
	if len(revoker.bulkCalls) != 1 {
		t.Fatalf("RevokeSessions() calls = %d, want 1", len(revoker.bulkCalls))
	}
	if len(revoker.bulkCalls[0].sessionIDs) != 1 || revoker.bulkCalls[0].sessionIDs[0] != latestSessionID {
		t.Fatalf("RevokeSessions() sessionIDs = %v, want [%q]", revoker.bulkCalls[0].sessionIDs, latestSessionID)
	}
}

func TestServiceLogoutRevokesSession(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	revoker := &revokerStub{}
	service := NewService(store, id.NewGenerator(), "test-secret", revoker)
	ctx := context.Background()

	session, err := service.Register(ctx, model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	userID, sessionID, err := service.Authenticate(ctx, session.Tokens.AccessToken)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}

	if err := service.Logout(ctx, session.Tokens.AccessToken); err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	if _, _, err := service.Authenticate(ctx, session.Tokens.AccessToken); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("Authenticate() after logout error = %v, want unauthorized", err)
	}
	if len(revoker.bulkCalls) != 1 {
		t.Fatalf("RevokeSessions() calls = %d, want 1", len(revoker.bulkCalls))
	}
	if revoker.bulkCalls[0].userID != userID {
		t.Fatalf("RevokeSessions() userID = %q, want %q", revoker.bulkCalls[0].userID, userID)
	}
	if len(revoker.bulkCalls[0].sessionIDs) != 1 || revoker.bulkCalls[0].sessionIDs[0] != sessionID {
		t.Fatalf("RevokeSessions() sessionIDs = %v, want [%q]", revoker.bulkCalls[0].sessionIDs, sessionID)
	}
}

func TestServiceLogoutRejectsStaleAccessToken(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	revoker := &revokerStub{}
	service := NewService(store, id.NewGenerator(), "test-secret", revoker)
	ctx := context.Background()

	session, err := service.Register(ctx, model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	refreshed, err := service.Refresh(ctx, session.Tokens.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}

	if err := service.Logout(ctx, session.Tokens.AccessToken); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("Logout() with stale access token error = %v, want unauthorized", err)
	}
	if _, _, err := service.Authenticate(ctx, refreshed.Tokens.AccessToken); err != nil {
		t.Fatalf("Authenticate() with refreshed access token error = %v", err)
	}
	if len(revoker.bulkCalls) != 0 {
		t.Fatalf("RevokeSessions() calls = %d, want 0", len(revoker.bulkCalls))
	}
}

func TestServiceRefreshConcurrentReplayRevokesFamily(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	revoker := &revokerStub{}
	service := NewService(store, id.NewGenerator(), "test-secret", revoker)
	ctx := context.Background()

	session, err := service.Register(ctx, model.RegisterRequest{
		Username:    "alice",
		Password:    "password123",
		DisplayName: "Alice",
		DeviceName:  "macbook",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := service.Refresh(ctx, session.Tokens.RefreshToken)
			results <- err
		}()
	}
	wg.Wait()
	close(results)

	var successCount int
	for err := range results {
		if err == nil {
			successCount++
			continue
		}
		if !errors.Is(err, model.ErrUnauthorized) {
			t.Fatalf("Refresh() concurrent error = %v, want unauthorized", err)
		}
	}
	if successCount != 1 {
		t.Fatalf("successful Refresh() calls = %d, want 1", successCount)
	}
	if _, _, err := service.Authenticate(ctx, session.Tokens.AccessToken); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("Authenticate() with original access token error = %v, want unauthorized", err)
	}
	if len(revoker.bulkCalls) != 1 {
		t.Fatalf("RevokeSessions() calls = %d, want 1", len(revoker.bulkCalls))
	}
	if len(revoker.bulkCalls[0].sessionIDs) != 1 {
		t.Fatalf("RevokeSessions() sessionIDs = %v, want one rotated session", revoker.bulkCalls[0].sessionIDs)
	}
}
