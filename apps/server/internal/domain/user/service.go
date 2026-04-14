package user

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"worldchannel/apps/server/internal/domain/model"
	"worldchannel/apps/server/internal/platform/store/memory"
)

type Service struct {
	store *memory.Store
}

func NewService(store *memory.Store) *Service {
	return &Service{store: store}
}

func (s *Service) GetMe(ctx context.Context, userID string) (model.UserProfile, error) {
	profile, err := s.store.GetUserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			return model.UserProfile{}, fmt.Errorf("get user: %w", model.ErrNotFound)
		}
		return model.UserProfile{}, fmt.Errorf("get user: %w", err)
	}
	return profile, nil
}

func (s *Service) PatchMe(ctx context.Context, userID string, patch model.PatchMyProfileRequest) (model.UserProfile, error) {
	if patch.DisplayName != nil && strings.TrimSpace(*patch.DisplayName) == "" {
		return model.UserProfile{}, fmt.Errorf("validate display_name: %w", model.ErrInvalidInput)
	}

	profile, err := s.store.UpdateUserProfile(ctx, userID, patch)
	if err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			return model.UserProfile{}, fmt.Errorf("update user: %w", model.ErrNotFound)
		}
		return model.UserProfile{}, fmt.Errorf("update user: %w", err)
	}
	return profile, nil
}
