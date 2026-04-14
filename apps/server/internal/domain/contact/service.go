package contact

import (
	"context"
	"fmt"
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

func (s *Service) List(ctx context.Context, userID string) (model.ListContactsResponse, error) {
	items, err := s.store.ListContacts(ctx, userID)
	if err != nil {
		return model.ListContactsResponse{}, fmt.Errorf("list contacts: %w", err)
	}
	return model.ListContactsResponse{Items: items}, nil
}

func (s *Service) ListRequests(ctx context.Context, userID string) (model.ListContactRequestsResponse, error) {
	items, err := s.store.ListContactRequests(ctx, userID)
	if err != nil {
		return model.ListContactRequestsResponse{}, fmt.Errorf("list contact requests: %w", err)
	}
	return model.ListContactRequestsResponse{Items: items}, nil
}

func (s *Service) CreateRequest(ctx context.Context, userID string, req model.CreateContactRequest) (model.ContactRequest, error) {
	if strings.TrimSpace(req.ToUserID) == "" || req.ToUserID == userID {
		return model.ContactRequest{}, fmt.Errorf("validate contact request: %w", model.ErrInvalidInput)
	}

	item := model.ContactRequest{
		RequestID:  s.ids.New("creq"),
		FromUserID: userID,
		ToUserID:   req.ToUserID,
		Message:    req.Message,
		Status:     "pending",
		CreatedAt:  time.Now().UTC(),
	}

	item, err := s.store.CreateContactRequest(ctx, userID, item)
	if err != nil {
		return model.ContactRequest{}, fmt.Errorf("create contact request: %w", err)
	}
	return item, nil
}
