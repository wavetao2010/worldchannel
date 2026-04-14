package notification

import (
	"context"
	"fmt"

	"worldchannel/apps/server/internal/domain/model"
	"worldchannel/apps/server/internal/platform/store/memory"
)

type Service struct {
	store *memory.Store
}

func NewService(store *memory.Store) *Service {
	return &Service{store: store}
}

func (s *Service) List(ctx context.Context, userID string) (model.ListNotificationsResponse, error) {
	items, err := s.store.ListNotifications(ctx, userID)
	if err != nil {
		return model.ListNotificationsResponse{}, fmt.Errorf("list notifications: %w", err)
	}
	return model.ListNotificationsResponse{Items: items}, nil
}
