package memory

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"worldchannel/apps/server/internal/domain/model"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

type UserRecord struct {
	Profile      model.UserProfile
	PasswordHash string
}

type SessionRecord struct {
	SessionID     string
	FamilyID      string
	UserID        string
	Device        model.DeviceSession
	RefreshToken  string
	RefreshExpiry time.Time
	Revoked       bool
	CreatedAt     time.Time
}

type ConversationRecord struct {
	ConversationID string
	Type           string
	Title          string
	MemberIDs      []string
	DirectKey      string
	CreatedAt      time.Time
}

type Store struct {
	mu                  sync.RWMutex
	users               map[string]UserRecord
	usersByUsername     map[string]string
	sessions            map[string]SessionRecord
	sessionsByRefresh   map[string]string
	sessionsByFamily    map[string]map[string]struct{}
	conversations       map[string]ConversationRecord
	directConversations map[string]string
	messages            map[string][]model.Message
	messagesByClient    map[string]map[string]map[string]model.Message
	readCursors         map[string]map[string]int64
	settings            map[string]model.UserSettings
	contactRequests     map[string][]model.ContactRequest
	groups              map[string][]model.Group
	notifications       map[string][]model.Notification
}

func NewStore() *Store {
	return &Store{
		users:               make(map[string]UserRecord),
		usersByUsername:     make(map[string]string),
		sessions:            make(map[string]SessionRecord),
		sessionsByRefresh:   make(map[string]string),
		sessionsByFamily:    make(map[string]map[string]struct{}),
		conversations:       make(map[string]ConversationRecord),
		directConversations: make(map[string]string),
		messages:            make(map[string][]model.Message),
		messagesByClient:    make(map[string]map[string]map[string]model.Message),
		readCursors:         make(map[string]map[string]int64),
		settings:            make(map[string]model.UserSettings),
		contactRequests:     make(map[string][]model.ContactRequest),
		groups:              make(map[string][]model.Group),
		notifications:       make(map[string][]model.Notification),
	}
}

func (s *Store) CreateUser(ctx context.Context, profile model.UserProfile, passwordHash string) error {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	usernameKey := strings.ToLower(profile.Username)
	if _, exists := s.usersByUsername[usernameKey]; exists {
		return fmt.Errorf("username %s already exists: %w", profile.Username, ErrConflict)
	}

	s.users[profile.UserID] = UserRecord{Profile: profile, PasswordHash: passwordHash}
	s.usersByUsername[usernameKey] = profile.UserID
	s.settings[profile.UserID] = model.UserSettings{
		MessageNotificationsEnabled: true,
		DesktopNotificationsEnabled: true,
	}

	return nil
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (UserRecord, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	userID, ok := s.usersByUsername[strings.ToLower(username)]
	if !ok {
		return UserRecord{}, ErrNotFound
	}

	record, ok := s.users[userID]
	if !ok {
		return UserRecord{}, ErrNotFound
	}

	return record, nil
}

func (s *Store) GetUserByID(ctx context.Context, userID string) (model.UserProfile, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	record, ok := s.users[userID]
	if !ok {
		return model.UserProfile{}, ErrNotFound
	}

	return record.Profile, nil
}

func (s *Store) UpdateUserProfile(ctx context.Context, userID string, patch model.PatchMyProfileRequest) (model.UserProfile, error) {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.users[userID]
	if !ok {
		return model.UserProfile{}, ErrNotFound
	}

	if patch.DisplayName != nil {
		record.Profile.DisplayName = *patch.DisplayName
	}
	if patch.AvatarURL != nil {
		record.Profile.AvatarURL = patch.AvatarURL
	}
	if patch.Bio != nil {
		record.Profile.Bio = patch.Bio
	}

	s.users[userID] = record
	return record.Profile, nil
}

func (s *Store) SaveSession(ctx context.Context, session SessionRecord) error {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	s.sessions[session.SessionID] = session
	s.sessionsByRefresh[session.RefreshToken] = session.SessionID
	if _, ok := s.sessionsByFamily[session.FamilyID]; !ok {
		s.sessionsByFamily[session.FamilyID] = make(map[string]struct{})
	}
	s.sessionsByFamily[session.FamilyID][session.SessionID] = struct{}{}
	return nil
}

func (s *Store) GetSessionByID(ctx context.Context, sessionID string) (SessionRecord, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	session, ok := s.sessions[sessionID]
	if !ok {
		return SessionRecord{}, ErrNotFound
	}

	return session, nil
}

func (s *Store) GetSessionByRefreshToken(ctx context.Context, refreshToken string) (SessionRecord, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	sessionID, ok := s.sessionsByRefresh[refreshToken]
	if !ok {
		return SessionRecord{}, ErrNotFound
	}

	session, ok := s.sessions[sessionID]
	if !ok {
		return SessionRecord{}, ErrNotFound
	}

	return session, nil
}

func (s *Store) RotateSessionByRefreshToken(ctx context.Context, refreshToken string, newSession SessionRecord) (SessionRecord, error) {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	sessionID, ok := s.sessionsByRefresh[refreshToken]
	if !ok {
		return SessionRecord{}, ErrNotFound
	}
	oldSession, ok := s.sessions[sessionID]
	if !ok {
		return SessionRecord{}, ErrNotFound
	}

	delete(s.sessionsByRefresh, oldSession.RefreshToken)
	delete(s.sessions, oldSession.SessionID)
	familySessions, ok := s.sessionsByFamily[oldSession.FamilyID]
	if !ok {
		familySessions = make(map[string]struct{})
		s.sessionsByFamily[oldSession.FamilyID] = familySessions
	}
	delete(familySessions, oldSession.SessionID)

	s.sessions[newSession.SessionID] = newSession
	s.sessionsByRefresh[newSession.RefreshToken] = newSession.SessionID
	familySessions[newSession.SessionID] = struct{}{}
	return oldSession, nil
}

func (s *Store) ReplaceSession(ctx context.Context, oldSessionID string, newSession SessionRecord) (SessionRecord, error) {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	oldSession, ok := s.sessions[oldSessionID]
	if !ok {
		return SessionRecord{}, ErrNotFound
	}

	delete(s.sessionsByRefresh, oldSession.RefreshToken)
	delete(s.sessions, oldSessionID)
	familySessions, ok := s.sessionsByFamily[oldSession.FamilyID]
	if !ok {
		familySessions = make(map[string]struct{})
		s.sessionsByFamily[oldSession.FamilyID] = familySessions
	}
	delete(familySessions, oldSessionID)
	s.sessions[newSession.SessionID] = newSession
	s.sessionsByRefresh[newSession.RefreshToken] = newSession.SessionID
	familySessions[newSession.SessionID] = struct{}{}
	return oldSession, nil
}

func (s *Store) DeleteSession(ctx context.Context, sessionID string) error {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[sessionID]
	if !ok {
		return ErrNotFound
	}

	delete(s.sessionsByRefresh, session.RefreshToken)
	delete(s.sessions, sessionID)
	if familySessions, ok := s.sessionsByFamily[session.FamilyID]; ok {
		delete(familySessions, sessionID)
		if len(familySessions) == 0 {
			delete(s.sessionsByFamily, session.FamilyID)
		}
	}
	return nil
}

func (s *Store) RevokeSessionFamily(ctx context.Context, familyID string) ([]SessionRecord, error) {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	familySessions, ok := s.sessionsByFamily[familyID]
	if !ok {
		return nil, ErrNotFound
	}

	revoked := make([]SessionRecord, 0, len(familySessions))
	for sessionID := range familySessions {
		session, ok := s.sessions[sessionID]
		if !ok {
			continue
		}
		revoked = append(revoked, session)
		delete(s.sessionsByRefresh, session.RefreshToken)
		delete(s.sessions, sessionID)
	}
	delete(s.sessionsByFamily, familyID)
	return revoked, nil
}

func (s *Store) HasSession(ctx context.Context, sessionID string) bool {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	_, ok := s.sessions[sessionID]
	return ok
}

func (s *Store) SaveConversation(ctx context.Context, record ConversationRecord) error {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	s.conversations[record.ConversationID] = record
	if record.DirectKey != "" {
		s.directConversations[record.DirectKey] = record.ConversationID
	}
	for _, userID := range record.MemberIDs {
		if _, ok := s.readCursors[userID]; !ok {
			s.readCursors[userID] = make(map[string]int64)
		}
		if _, ok := s.readCursors[userID][record.ConversationID]; !ok {
			s.readCursors[userID][record.ConversationID] = 0
		}
	}
	return nil
}

func (s *Store) GetDirectConversationByKey(ctx context.Context, directKey string) (ConversationRecord, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	conversationID, ok := s.directConversations[directKey]
	if !ok {
		return ConversationRecord{}, ErrNotFound
	}

	record, ok := s.conversations[conversationID]
	if !ok {
		return ConversationRecord{}, ErrNotFound
	}

	return record, nil
}

func (s *Store) GetConversation(ctx context.Context, conversationID string) (ConversationRecord, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	record, ok := s.conversations[conversationID]
	if !ok {
		return ConversationRecord{}, ErrNotFound
	}

	return record, nil
}

func (s *Store) IsConversationMember(ctx context.Context, userID, conversationID string) (bool, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	record, ok := s.conversations[conversationID]
	if !ok {
		return false, ErrNotFound
	}

	for _, memberID := range record.MemberIDs {
		if memberID == userID {
			return true, nil
		}
	}

	return false, nil
}

func (s *Store) ConversationMembers(ctx context.Context, conversationID string) ([]string, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	record, ok := s.conversations[conversationID]
	if !ok {
		return nil, ErrNotFound
	}

	members := append([]string(nil), record.MemberIDs...)
	return members, nil
}

func (s *Store) ListConversations(ctx context.Context, userID string, limit int) ([]model.Conversation, bool, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit <= 0 {
		limit = 50
	}

	items := make([]model.Conversation, 0)
	for _, record := range s.conversations {
		if !contains(record.MemberIDs, userID) {
			continue
		}
		conversation, err := s.viewConversationLocked(userID, record)
		if err != nil {
			return nil, false, fmt.Errorf("build conversation view: %w", err)
		}
		items = append(items, conversation)
	}

	sort.Slice(items, func(i, j int) bool {
		var left time.Time
		if items[i].LastMessage != nil {
			left = items[i].LastMessage.SentAt
		}
		var right time.Time
		if items[j].LastMessage != nil {
			right = items[j].LastMessage.SentAt
		}
		return left.After(right)
	})

	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}

	return items, hasMore, nil
}

func (s *Store) ViewConversation(ctx context.Context, userID string, conversationID string) (model.Conversation, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	record, ok := s.conversations[conversationID]
	if !ok {
		return model.Conversation{}, ErrNotFound
	}

	conversation, err := s.viewConversationLocked(userID, record)
	if err != nil {
		return model.Conversation{}, fmt.Errorf("build conversation view: %w", err)
	}

	return conversation, nil
}

func (s *Store) viewConversationLocked(userID string, record ConversationRecord) (model.Conversation, error) {
	conversation := model.Conversation{
		ConversationID: record.ConversationID,
		Type:           record.Type,
		Title:          record.Title,
		ReadSeq:        s.readCursors[userID][record.ConversationID],
	}

	if msgs := s.messages[record.ConversationID]; len(msgs) > 0 {
		last := msgs[len(msgs)-1]
		conversation.LastMessage = &last
		for _, msg := range msgs {
			if msg.Seq > conversation.ReadSeq && msg.SenderID != userID {
				conversation.UnreadCount++
			}
		}
	}

	if record.Type == "direct" {
		peerID := ""
		for _, memberID := range record.MemberIDs {
			if memberID != userID {
				peerID = memberID
				break
			}
		}
		if peerID != "" {
			peer, ok := s.users[peerID]
			if !ok {
				return model.Conversation{}, ErrNotFound
			}
			conversation.Title = peer.Profile.DisplayName
			conversation.Peer = &model.ConversationPeer{
				UserID:      peer.Profile.UserID,
				DisplayName: peer.Profile.DisplayName,
				AvatarURL:   peer.Profile.AvatarURL,
			}
		}
	}

	return conversation, nil
}

func (s *Store) GetMessageByClientID(ctx context.Context, conversationID, senderID, clientMsgID string) (model.Message, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	sendersByClient, ok := s.messagesByClient[conversationID]
	if !ok {
		return model.Message{}, ErrNotFound
	}

	messagesByClient, ok := sendersByClient[senderID]
	if !ok {
		return model.Message{}, ErrNotFound
	}

	msg, ok := messagesByClient[clientMsgID]
	if !ok {
		return model.Message{}, ErrNotFound
	}

	return msg, nil
}

func (s *Store) AppendMessage(ctx context.Context, conversationID string, message model.Message) (model.Message, error) {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.conversations[conversationID]; !ok {
		return model.Message{}, ErrNotFound
	}

	message.Seq = int64(len(s.messages[conversationID]) + 1)
	s.messages[conversationID] = append(s.messages[conversationID], message)
	if _, ok := s.messagesByClient[conversationID]; !ok {
		s.messagesByClient[conversationID] = make(map[string]map[string]model.Message)
	}
	if _, ok := s.messagesByClient[conversationID][message.SenderID]; !ok {
		s.messagesByClient[conversationID][message.SenderID] = make(map[string]model.Message)
	}
	s.messagesByClient[conversationID][message.SenderID][message.ClientMsgID] = message
	return message, nil
}

func (s *Store) ListMessages(ctx context.Context, userID, conversationID string, beforeSeq int64, limit int) ([]model.Message, bool, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	record, ok := s.conversations[conversationID]
	if !ok {
		return nil, false, ErrNotFound
	}
	if !contains(record.MemberIDs, userID) {
		return nil, false, ErrNotFound
	}
	if limit <= 0 {
		limit = 50
	}

	all := s.messages[conversationID]
	selected := make([]model.Message, 0, limit)
	for i := len(all) - 1; i >= 0; i-- {
		msg := all[i]
		if beforeSeq > 0 && msg.Seq >= beforeSeq {
			continue
		}
		selected = append(selected, msg)
		if len(selected) == limit+1 {
			break
		}
	}

	hasMore := len(selected) > limit
	if hasMore {
		selected = selected[:limit]
	}

	return selected, hasMore, nil
}

func (s *Store) MarkRead(ctx context.Context, userID, conversationID string, readSeq int64) error {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.conversations[conversationID]
	if !ok {
		return ErrNotFound
	}
	if !contains(record.MemberIDs, userID) {
		return ErrNotFound
	}
	if _, ok := s.readCursors[userID]; !ok {
		s.readCursors[userID] = make(map[string]int64)
	}
	if current := s.readCursors[userID][conversationID]; readSeq > current {
		s.readCursors[userID][conversationID] = readSeq
	}
	return nil
}

func (s *Store) GetSettings(ctx context.Context, userID string) (model.UserSettings, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	settings, ok := s.settings[userID]
	if !ok {
		return model.UserSettings{}, ErrNotFound
	}
	return settings, nil
}

func (s *Store) PatchSettings(ctx context.Context, userID string, patch model.PatchUserSettingsRequest) (model.UserSettings, error) {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	settings, ok := s.settings[userID]
	if !ok {
		return model.UserSettings{}, ErrNotFound
	}
	if patch.MessageNotificationsEnabled != nil {
		settings.MessageNotificationsEnabled = *patch.MessageNotificationsEnabled
	}
	if patch.DesktopNotificationsEnabled != nil {
		settings.DesktopNotificationsEnabled = *patch.DesktopNotificationsEnabled
	}
	if patch.DownloadDirectory != nil {
		settings.DownloadDirectory = patch.DownloadDirectory
	}

	s.settings[userID] = settings
	return settings, nil
}

func (s *Store) ListContacts(ctx context.Context, userID string) ([]model.Contact, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	contacts := make([]model.Contact, 0)
	seen := make(map[string]struct{})
	for _, record := range s.conversations {
		if record.Type != "direct" || !contains(record.MemberIDs, userID) {
			continue
		}
		for _, memberID := range record.MemberIDs {
			if memberID == userID {
				continue
			}
			if _, ok := seen[memberID]; ok {
				continue
			}
			userRecord, ok := s.users[memberID]
			if !ok {
				continue
			}
			contacts = append(contacts, model.Contact{
				UserID:      userRecord.Profile.UserID,
				DisplayName: userRecord.Profile.DisplayName,
				AvatarURL:   userRecord.Profile.AvatarURL,
			})
			seen[memberID] = struct{}{}
		}
	}
	return contacts, nil
}

func (s *Store) ListContactRequests(ctx context.Context, userID string) ([]model.ContactRequest, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	items := append([]model.ContactRequest{}, s.contactRequests[userID]...)
	return items, nil
}

func (s *Store) CreateContactRequest(ctx context.Context, userID string, request model.ContactRequest) (model.ContactRequest, error) {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	s.contactRequests[userID] = append(s.contactRequests[userID], request)
	s.contactRequests[request.ToUserID] = append(s.contactRequests[request.ToUserID], request)
	return request, nil
}

func (s *Store) ListGroups(ctx context.Context, userID string) ([]model.Group, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	items := append([]model.Group{}, s.groups[userID]...)
	return items, nil
}

func (s *Store) SaveGroup(ctx context.Context, userIDs []string, group model.Group) (model.Group, error) {
	_ = ctx

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, userID := range userIDs {
		s.groups[userID] = append(s.groups[userID], group)
	}
	return group, nil
}

func (s *Store) ListNotifications(ctx context.Context, userID string) ([]model.Notification, error) {
	_ = ctx

	s.mu.RLock()
	defer s.mu.RUnlock()

	items := append([]model.Notification{}, s.notifications[userID]...)
	return items, nil
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
