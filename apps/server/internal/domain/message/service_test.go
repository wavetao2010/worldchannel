package message

import (
	"context"
	"errors"
	"testing"
	"time"

	"worldchannel/apps/server/internal/domain/model"
	"worldchannel/apps/server/internal/platform/id"
	"worldchannel/apps/server/internal/platform/store/memory"
)

type notifierCall struct {
	userIDs   []string
	eventType string
	data      map[string]any
}

type stubNotifier struct {
	calls []notifierCall
	err   error
}

func (n *stubNotifier) PublishToUsers(_ context.Context, userIDs []string, eventType string, data map[string]any) error {
	n.calls = append(n.calls, notifierCall{
		userIDs:   append([]string(nil), userIDs...),
		eventType: eventType,
		data:      data,
	})
	return n.err
}

func TestServiceSendTextIsIdempotent(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.NewStore()
	ids := id.NewGenerator()
	notifier := &stubNotifier{}
	service := NewService(store, ids, notifier)

	mustCreateUser(t, ctx, store, "usr_alice", "alice", "Alice")
	mustCreateUser(t, ctx, store, "usr_bob", "bob", "Bob")
	mustCreateConversation(t, ctx, store, memory.ConversationRecord{
		ConversationID: "conv_1",
		Type:           "direct",
		MemberIDs:      []string{"usr_alice", "usr_bob"},
		DirectKey:      "usr_alice:usr_bob",
		CreatedAt:      time.Now().UTC(),
	})

	request := model.SendTextMessageRequest{ClientMsgID: "client-1", Text: "hello"}
	first, err := service.SendText(ctx, "usr_alice", "conv_1", request)
	if err != nil {
		t.Fatalf("first SendText() error = %v", err)
	}
	second, err := service.SendText(ctx, "usr_alice", "conv_1", request)
	if err != nil {
		t.Fatalf("second SendText() error = %v", err)
	}

	if first.MessageID != second.MessageID {
		t.Fatalf("SendText() message IDs differ: %q != %q", first.MessageID, second.MessageID)
	}
	if first.Seq != 1 || second.Seq != 1 {
		t.Fatalf("SendText() seqs = %d and %d, want 1 and 1", first.Seq, second.Seq)
	}
	if len(notifier.calls) != 1 {
		t.Fatalf("PublishToUsers() calls = %d, want 1", len(notifier.calls))
	}
}

func TestServiceSendTextRejectsNonMember(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.NewStore()
	ids := id.NewGenerator()
	service := NewService(store, ids, nil)

	mustCreateUser(t, ctx, store, "usr_alice", "alice", "Alice")
	mustCreateUser(t, ctx, store, "usr_bob", "bob", "Bob")
	mustCreateUser(t, ctx, store, "usr_carol", "carol", "Carol")
	mustCreateConversation(t, ctx, store, memory.ConversationRecord{
		ConversationID: "conv_1",
		Type:           "direct",
		MemberIDs:      []string{"usr_alice", "usr_bob"},
		CreatedAt:      time.Now().UTC(),
	})

	_, err := service.SendText(ctx, "usr_carol", "conv_1", model.SendTextMessageRequest{ClientMsgID: "client-1", Text: "hello"})
	if !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("SendText() error = %v, want unauthorized", err)
	}
}

func TestServiceSendTextIdempotencyScope(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.NewStore()
	ids := id.NewGenerator()
	service := NewService(store, ids, nil)

	mustCreateUser(t, ctx, store, "usr_alice", "alice", "Alice")
	mustCreateUser(t, ctx, store, "usr_bob", "bob", "Bob")
	mustCreateUser(t, ctx, store, "usr_carol", "carol", "Carol")
	mustCreateConversation(t, ctx, store, memory.ConversationRecord{
		ConversationID: "conv_1",
		Type:           "group",
		MemberIDs:      []string{"usr_alice", "usr_bob", "usr_carol"},
		CreatedAt:      time.Now().UTC(),
	})
	mustCreateConversation(t, ctx, store, memory.ConversationRecord{
		ConversationID: "conv_2",
		Type:           "direct",
		MemberIDs:      []string{"usr_alice", "usr_bob"},
		CreatedAt:      time.Now().UTC(),
	})

	first, err := service.SendText(ctx, "usr_alice", "conv_1", model.SendTextMessageRequest{ClientMsgID: "client-1", Text: "hello"})
	if err != nil {
		t.Fatalf("SendText() first error = %v", err)
	}
	otherSender, err := service.SendText(ctx, "usr_bob", "conv_1", model.SendTextMessageRequest{ClientMsgID: "client-1", Text: "hello from bob"})
	if err != nil {
		t.Fatalf("SendText() other sender error = %v", err)
	}
	otherConversation, err := service.SendText(ctx, "usr_alice", "conv_2", model.SendTextMessageRequest{ClientMsgID: "client-1", Text: "hello in conv 2"})
	if err != nil {
		t.Fatalf("SendText() other conversation error = %v", err)
	}

	if otherSender.MessageID == first.MessageID {
		t.Fatalf("SendText() reused message ID across senders: %q", otherSender.MessageID)
	}
	if otherConversation.MessageID == first.MessageID {
		t.Fatalf("SendText() reused message ID across conversations: %q", otherConversation.MessageID)
	}
	if otherSender.Seq != 2 {
		t.Fatalf("SendText() seq for other sender = %d, want 2", otherSender.Seq)
	}
	if otherConversation.Seq != 1 {
		t.Fatalf("SendText() seq for other conversation = %d, want 1", otherConversation.Seq)
	}
}

func TestServiceSendTextReturnsErrorWhenPublishFails(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.NewStore()
	ids := id.NewGenerator()
	notifier := &stubNotifier{err: errors.New("boom")}
	service := NewService(store, ids, notifier)

	mustCreateUser(t, ctx, store, "usr_alice", "alice", "Alice")
	mustCreateUser(t, ctx, store, "usr_bob", "bob", "Bob")
	mustCreateConversation(t, ctx, store, memory.ConversationRecord{
		ConversationID: "conv_1",
		Type:           "direct",
		MemberIDs:      []string{"usr_alice", "usr_bob"},
		CreatedAt:      time.Now().UTC(),
	})

	_, err := service.SendText(ctx, "usr_alice", "conv_1", model.SendTextMessageRequest{ClientMsgID: "client-1", Text: "hello"})
	if err == nil || err.Error() != "publish message event: boom" {
		t.Fatalf("SendText() error = %v, want publish message event: boom", err)
	}
}

func TestServiceMarkReadPublishesEvent(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.NewStore()
	ids := id.NewGenerator()
	notifier := &stubNotifier{}
	service := NewService(store, ids, notifier)

	mustCreateUser(t, ctx, store, "usr_alice", "alice", "Alice")
	mustCreateUser(t, ctx, store, "usr_bob", "bob", "Bob")
	mustCreateConversation(t, ctx, store, memory.ConversationRecord{
		ConversationID: "conv_1",
		Type:           "direct",
		MemberIDs:      []string{"usr_alice", "usr_bob"},
		CreatedAt:      time.Now().UTC(),
	})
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

	if err := service.MarkRead(ctx, "usr_alice", "conv_1", 1); err != nil {
		t.Fatalf("MarkRead() error = %v", err)
	}
	if len(notifier.calls) != 1 {
		t.Fatalf("PublishToUsers() calls = %d, want 1", len(notifier.calls))
	}
	if notifier.calls[0].eventType != "message.read" {
		t.Fatalf("PublishToUsers() eventType = %q, want message.read", notifier.calls[0].eventType)
	}
}

func mustCreateUser(t *testing.T, ctx context.Context, store *memory.Store, userID, username, displayName string) {
	t.Helper()

	if err := store.CreateUser(ctx, model.UserProfile{
		UserID:      userID,
		Username:    username,
		DisplayName: displayName,
	}, "hash"); err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
}

func mustCreateConversation(t *testing.T, ctx context.Context, store *memory.Store, record memory.ConversationRecord) {
	t.Helper()

	if err := store.SaveConversation(ctx, record); err != nil {
		t.Fatalf("SaveConversation() error = %v", err)
	}
}
