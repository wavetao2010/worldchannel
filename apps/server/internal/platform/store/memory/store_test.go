package memory

import (
	"context"
	"errors"
	"testing"
	"time"

	"worldchannel/apps/server/internal/domain/model"
)

func TestStoreRotateSessionByRefreshTokenRejectsMissingRefreshToken(t *testing.T) {
	t.Parallel()

	store := NewStore()
	_, err := store.RotateSessionByRefreshToken(context.Background(), "missing-refresh", SessionRecord{SessionID: "sess_2", FamilyID: "fam_1", RefreshToken: "refresh_2"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("RotateSessionByRefreshToken() error = %v, want ErrNotFound", err)
	}
}

func TestStoreRotateSessionByRefreshTokenReplacesSessionAtomically(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := NewStore()
	oldSession := SessionRecord{
		SessionID:     "sess_1",
		FamilyID:      "fam_1",
		UserID:        "usr_1",
		RefreshToken:  "refresh_1",
		RefreshExpiry: time.Now().UTC().Add(time.Hour),
		CreatedAt:     time.Now().UTC(),
	}
	if err := store.SaveSession(ctx, oldSession); err != nil {
		t.Fatalf("SaveSession() error = %v", err)
	}

	rotatedSession := SessionRecord{
		SessionID:     "sess_2",
		FamilyID:      oldSession.FamilyID,
		UserID:        oldSession.UserID,
		RefreshToken:  "refresh_2",
		RefreshExpiry: time.Now().UTC().Add(2 * time.Hour),
		CreatedAt:     time.Now().UTC(),
	}
	previous, err := store.RotateSessionByRefreshToken(ctx, oldSession.RefreshToken, rotatedSession)
	if err != nil {
		t.Fatalf("RotateSessionByRefreshToken() error = %v", err)
	}
	if previous.SessionID != oldSession.SessionID {
		t.Fatalf("previous.SessionID = %q, want %q", previous.SessionID, oldSession.SessionID)
	}
	if _, err := store.GetSessionByRefreshToken(ctx, oldSession.RefreshToken); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSessionByRefreshToken() old token error = %v, want ErrNotFound", err)
	}
	current, err := store.GetSessionByRefreshToken(ctx, rotatedSession.RefreshToken)
	if err != nil {
		t.Fatalf("GetSessionByRefreshToken() rotated token error = %v", err)
	}
	if current.SessionID != rotatedSession.SessionID {
		t.Fatalf("rotated sessionID = %q, want %q", current.SessionID, rotatedSession.SessionID)
	}
}

func TestStoreMarkReadRejectsUnknownConversation(t *testing.T) {
	t.Parallel()

	store := NewStore()
	err := store.MarkRead(context.Background(), "usr_1", "missing", 1)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkRead() error = %v, want ErrNotFound", err)
	}
}

func TestStoreListMessagesRejectsUnknownConversation(t *testing.T) {
	t.Parallel()

	store := NewStore()
	_, _, err := store.ListMessages(context.Background(), "usr_1", "missing", 0, 20)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("ListMessages() error = %v, want ErrNotFound", err)
	}
}

func TestStoreListConversationsIncludesUnreadCount(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := NewStore()

	mustCreateUser(t, ctx, store, model.UserProfile{UserID: "usr_alice", Username: "alice", DisplayName: "Alice"})
	mustCreateUser(t, ctx, store, model.UserProfile{UserID: "usr_bob", Username: "bob", DisplayName: "Bob"})
	if err := store.SaveConversation(ctx, ConversationRecord{
		ConversationID: "conv_1",
		Type:           "direct",
		MemberIDs:      []string{"usr_alice", "usr_bob"},
		CreatedAt:      time.Now().UTC(),
	}); err != nil {
		t.Fatalf("SaveConversation() error = %v", err)
	}
	if _, err := store.AppendMessage(ctx, "conv_1", model.Message{
		MessageID:      "msg_1",
		ClientMsgID:    "client-1",
		ConversationID: "conv_1",
		SenderID:       "usr_bob",
		Kind:           "text",
		SentAt:         time.Now().UTC(),
	}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}

	items, _, err := store.ListConversations(ctx, "usr_alice", 20)
	if err != nil {
		t.Fatalf("ListConversations() error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("ListConversations() len = %d, want 1", len(items))
	}
	if items[0].UnreadCount != 1 {
		t.Fatalf("UnreadCount = %d, want 1", items[0].UnreadCount)
	}
}

func TestStoreListEmptyCollectionsReturnEmptySlices(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := NewStore()

	mustCreateUser(t, ctx, store, model.UserProfile{UserID: "usr_alice", Username: "alice", DisplayName: "Alice"})

	contactRequests, err := store.ListContactRequests(ctx, "usr_alice")
	if err != nil {
		t.Fatalf("ListContactRequests() error = %v", err)
	}
	if contactRequests == nil {
		t.Fatal("ListContactRequests() = nil, want empty slice")
	}
	if len(contactRequests) != 0 {
		t.Fatalf("ListContactRequests() len = %d, want 0", len(contactRequests))
	}

	groups, err := store.ListGroups(ctx, "usr_alice")
	if err != nil {
		t.Fatalf("ListGroups() error = %v", err)
	}
	if groups == nil {
		t.Fatal("ListGroups() = nil, want empty slice")
	}
	if len(groups) != 0 {
		t.Fatalf("ListGroups() len = %d, want 0", len(groups))
	}

	notifications, err := store.ListNotifications(ctx, "usr_alice")
	if err != nil {
		t.Fatalf("ListNotifications() error = %v", err)
	}
	if notifications == nil {
		t.Fatal("ListNotifications() = nil, want empty slice")
	}
	if len(notifications) != 0 {
		t.Fatalf("ListNotifications() len = %d, want 0", len(notifications))
	}
}

func mustCreateUser(t *testing.T, ctx context.Context, store *Store, profile model.UserProfile) {
	t.Helper()

	if err := store.CreateUser(ctx, profile, "hash"); err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
}
