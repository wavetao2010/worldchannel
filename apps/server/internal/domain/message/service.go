package message

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"worldchannel/apps/server/internal/domain/model"
	"worldchannel/apps/server/internal/platform/id"
	"worldchannel/apps/server/internal/platform/store/memory"
)

type Notifier interface {
	PublishToUsers(ctx context.Context, userIDs []string, eventType string, data map[string]any) error
}

type Service struct {
	store    *memory.Store
	ids      *id.Generator
	notifier Notifier
}

func NewService(store *memory.Store, ids *id.Generator, notifier Notifier) *Service {
	return &Service{store: store, ids: ids, notifier: notifier}
}

func (s *Service) List(ctx context.Context, userID, conversationID string, beforeSeq int64, limit int) (model.ListMessagesResponse, error) {
	items, hasMore, err := s.store.ListMessages(ctx, userID, conversationID, beforeSeq, limit)
	if err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			return model.ListMessagesResponse{}, fmt.Errorf("list messages: %w", model.ErrNotFound)
		}
		return model.ListMessagesResponse{}, fmt.Errorf("list messages: %w", err)
	}

	var nextCursor *string
	if hasMore && len(items) > 0 {
		value := fmt.Sprintf("%d", items[len(items)-1].Seq)
		nextCursor = &value
	}

	return model.ListMessagesResponse{
		Items: items,
		Page: model.PageInfo{NextCursor: nextCursor, HasMore: hasMore},
	}, nil
}

func (s *Service) SendText(ctx context.Context, userID, conversationID string, req model.SendTextMessageRequest) (model.Message, error) {
	if strings.TrimSpace(req.ClientMsgID) == "" || strings.TrimSpace(req.Text) == "" {
		return model.Message{}, fmt.Errorf("validate send text request: %w", model.ErrInvalidInput)
	}

	isMember, err := s.store.IsConversationMember(ctx, userID, conversationID)
	if err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			return model.Message{}, fmt.Errorf("check membership: %w", model.ErrNotFound)
		}
		return model.Message{}, fmt.Errorf("check membership: %w", err)
	}
	if !isMember {
		return model.Message{}, fmt.Errorf("check membership: %w", model.ErrUnauthorized)
	}

	existing, err := s.store.GetMessageByClientID(ctx, conversationID, userID, req.ClientMsgID)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, memory.ErrNotFound) {
		return model.Message{}, fmt.Errorf("check idempotency: %w", err)
	}

	text := strings.TrimSpace(req.Text)
	message := model.Message{
		MessageID:      s.ids.New("msg"),
		ClientMsgID:    req.ClientMsgID,
		ConversationID: conversationID,
		SenderID:       userID,
		Kind:           "text",
		Text:           &text,
		SentAt:         time.Now().UTC(),
		DeliveryStatus: "persisted",
	}

	message, err = s.store.AppendMessage(ctx, conversationID, message)
	if err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			return model.Message{}, fmt.Errorf("append message: %w", model.ErrNotFound)
		}
		return model.Message{}, fmt.Errorf("append message: %w", err)
	}

	members, err := s.store.ConversationMembers(ctx, conversationID)
	if err != nil {
		return model.Message{}, fmt.Errorf("list conversation members: %w", err)
	}
	if s.notifier != nil {
		if err := s.notifier.PublishToUsers(ctx, members, "message.created", map[string]any{
			"conversation_id": conversationID,
			"message":         message,
		}); err != nil {
			return model.Message{}, fmt.Errorf("publish message event: %w", err)
		}
	}

	return message, nil
}

func (s *Service) MarkRead(ctx context.Context, userID, conversationID string, readSeq int64) error {
	if readSeq < 0 {
		return fmt.Errorf("validate read_seq: %w", model.ErrInvalidInput)
	}

	if err := s.store.MarkRead(ctx, userID, conversationID, readSeq); err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			return fmt.Errorf("mark read: %w", model.ErrNotFound)
		}
		return fmt.Errorf("mark read: %w", err)
	}

	members, err := s.store.ConversationMembers(ctx, conversationID)
	if err != nil {
		return fmt.Errorf("list conversation members: %w", err)
	}
	if s.notifier != nil {
		if err := s.notifier.PublishToUsers(ctx, members, "message.read", map[string]any{
			"conversation_id": conversationID,
			"user_id":         userID,
			"read_seq":        readSeq,
		}); err != nil {
			return fmt.Errorf("publish read event: %w", err)
		}
	}

	return nil
}
