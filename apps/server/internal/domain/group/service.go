package group

import (
	"context"
	"fmt"
	"strings"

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

func (s *Service) List(ctx context.Context, userID string) (model.ListGroupsResponse, error) {
	items, err := s.store.ListGroups(ctx, userID)
	if err != nil {
		return model.ListGroupsResponse{}, fmt.Errorf("list groups: %w", err)
	}
	return model.ListGroupsResponse{Items: items}, nil
}

func (s *Service) Create(ctx context.Context, userID string, req model.CreateGroupRequest) (model.Group, error) {
	if strings.TrimSpace(req.Name) == "" || len(req.MemberUserIDs) == 0 {
		return model.Group{}, fmt.Errorf("validate create group request: %w", model.ErrInvalidInput)
	}

	members := make([]string, 0, len(req.MemberUserIDs)+1)
	members = append(members, userID)
	members = append(members, req.MemberUserIDs...)

	item := model.Group{
		GroupID:     s.ids.New("grp"),
		Name:        strings.TrimSpace(req.Name),
		MemberCount: len(members),
	}

	item, err := s.store.SaveGroup(ctx, members, item)
	if err != nil {
		return model.Group{}, fmt.Errorf("save group: %w", err)
	}
	return item, nil
}
