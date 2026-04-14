package settings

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

func (s *Service) Get(ctx context.Context, userID string) (model.UserSettings, error) {
	item, err := s.store.GetSettings(ctx, userID)
	if err != nil {
		return model.UserSettings{}, fmt.Errorf("get settings: %w", err)
	}
	return item, nil
}

func (s *Service) Patch(ctx context.Context, userID string, req model.PatchUserSettingsRequest) (model.UserSettings, error) {
	item, err := s.store.PatchSettings(ctx, userID, req)
	if err != nil {
		return model.UserSettings{}, fmt.Errorf("patch settings: %w", err)
	}
	return item, nil
}
