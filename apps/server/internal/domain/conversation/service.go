package conversation

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"worldchannel/apps/server/internal/domain/model"
	"worldchannel/apps/server/internal/platform/id"
	"worldchannel/apps/server/internal/platform/store/memory"
)

type Service struct {
	store *memory.Store
	ids   *id.Generator
}

func NewService(store *memory.Store, ids *id.Generator) *Service {
	return &Service{store: store, ids: ids}
}

func (s *Service) List(ctx context.Context, userID, cursor string, limit int) (model.ListConversationsResponse, error) {
	items, hasMore, err := s.store.ListConversations(ctx, userID, limit)
	if err != nil {
		return model.ListConversationsResponse{}, fmt.Errorf("list conversations: %w", err)
	}

	var nextCursor *string
	if hasMore && len(items) > 0 {
		value := items[len(items)-1].ConversationID
		nextCursor = &value
	}

	return model.ListConversationsResponse{
		Items: items,
		Page: model.PageInfo{
			NextCursor: nextCursor,
			HasMore:    hasMore,
		},
	}, nil
}

func (s *Service) CreateOrGetDirect(ctx context.Context, userID string, req model.CreateDirectConversationRequest) (model.Conversation, int, error) {
	if strings.TrimSpace(req.PeerUserID) == "" || req.PeerUserID == userID {
		return model.Conversation{}, 0, fmt.Errorf("validate peer_user_id: %w", model.ErrInvalidInput)
	}
	if _, err := s.store.GetUserByID(ctx, req.PeerUserID); err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			return model.Conversation{}, 0, fmt.Errorf("get peer user: %w", model.ErrNotFound)
		}
		return model.Conversation{}, 0, fmt.Errorf("get peer user: %w", err)
	}

	directKey := directKey(userID, req.PeerUserID)
	record, err := s.store.GetDirectConversationByKey(ctx, directKey)
	if err == nil {
		conversation, err := s.store.ViewConversation(ctx, userID, record.ConversationID)
		if err != nil {
			return model.Conversation{}, 0, fmt.Errorf("view conversation: %w", err)
		}
		return conversation, 200, nil
	}
	if !errors.Is(err, memory.ErrNotFound) {
		return model.Conversation{}, 0, fmt.Errorf("lookup direct conversation: %w", err)
	}

	record = memory.ConversationRecord{
		ConversationID: s.ids.New("conv"),
		Type:           "direct",
		Title:          "",
		MemberIDs:      []string{userID, req.PeerUserID},
		DirectKey:      directKey,
		CreatedAt:      time.Now().UTC(),
	}
	if err := s.store.SaveConversation(ctx, record); err != nil {
		return model.Conversation{}, 0, fmt.Errorf("save conversation: %w", err)
	}

	conversation, err := s.store.ViewConversation(ctx, userID, record.ConversationID)
	if err != nil {
		return model.Conversation{}, 0, fmt.Errorf("view conversation: %w", err)
	}

	return conversation, 201, nil
}

func directKey(userID, peerUserID string) string {
	members := []string{userID, peerUserID}
	sort.Strings(members)
	return strings.Join(members, ":")
}
