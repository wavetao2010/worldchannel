package model

import "time"

type ErrorResponse struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

type PageInfo struct {
	NextCursor *string `json:"next_cursor,omitempty"`
	HasMore    bool    `json:"has_more"`
}

type AuthTokens struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresInSeconds int64  `json:"expires_in_seconds"`
}

type DeviceSession struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"`
}

type UserProfile struct {
	UserID      string  `json:"user_id"`
	Username    string  `json:"username"`
	DisplayName string  `json:"display_name"`
	AvatarURL   *string `json:"avatar_url,omitempty"`
	Bio         *string `json:"bio,omitempty"`
}

type AuthSession struct {
	User   UserProfile   `json:"user"`
	Tokens AuthTokens    `json:"tokens"`
	Device DeviceSession `json:"device"`
}

type RegisterRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
	DeviceName  string `json:"device_name"`
}

type LoginRequest struct {
	Login      string `json:"login"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name"`
}

type RefreshTokenRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type RefreshTokenResponse struct {
	Tokens AuthTokens `json:"tokens"`
}

type PatchMyProfileRequest struct {
	DisplayName *string `json:"display_name,omitempty"`
	AvatarURL   *string `json:"avatar_url,omitempty"`
	Bio         *string `json:"bio,omitempty"`
}

type ConversationPeer struct {
	UserID      string  `json:"user_id"`
	DisplayName string  `json:"display_name"`
	AvatarURL   *string `json:"avatar_url,omitempty"`
}

type Message struct {
	MessageID      string    `json:"message_id"`
	ClientMsgID    string    `json:"client_msg_id"`
	ConversationID string    `json:"conversation_id"`
	SenderID       string    `json:"sender_id"`
	Kind           string    `json:"kind"`
	Text           *string   `json:"text,omitempty"`
	Seq            int64     `json:"seq"`
	SentAt         time.Time `json:"sent_at"`
	DeliveryStatus string    `json:"delivery_status"`
}

type Conversation struct {
	ConversationID string            `json:"conversation_id"`
	Type           string            `json:"type"`
	Title          string            `json:"title"`
	Peer           *ConversationPeer `json:"peer,omitempty"`
	LastMessage    *Message          `json:"last_message,omitempty"`
	UnreadCount    int               `json:"unread_count"`
	ReadSeq        int64             `json:"read_seq"`
}

type ListConversationsResponse struct {
	Items []Conversation `json:"items"`
	Page  PageInfo       `json:"page"`
}

type CreateDirectConversationRequest struct {
	PeerUserID string `json:"peer_user_id"`
}

type ListMessagesResponse struct {
	Items []Message `json:"items"`
	Page  PageInfo  `json:"page"`
}

type SendTextMessageRequest struct {
	ClientMsgID string `json:"client_msg_id"`
	Text        string `json:"text"`
}

type SendTextMessageResponse struct {
	Message Message `json:"message"`
}

type MarkReadRequest struct {
	ReadSeq int64 `json:"read_seq"`
}

type Contact struct {
	UserID      string  `json:"user_id"`
	DisplayName string  `json:"display_name"`
	AvatarURL   *string `json:"avatar_url,omitempty"`
	Remark      *string `json:"remark,omitempty"`
}

type ListContactsResponse struct {
	Items []Contact `json:"items"`
}

type ContactRequest struct {
	RequestID   string     `json:"request_id"`
	FromUserID  string     `json:"from_user_id"`
	ToUserID    string     `json:"to_user_id"`
	Message     *string    `json:"message,omitempty"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
}

type CreateContactRequest struct {
	ToUserID string  `json:"to_user_id"`
	Message  *string `json:"message,omitempty"`
}

type ListContactRequestsResponse struct {
	Items []ContactRequest `json:"items"`
}

type Group struct {
	GroupID     string  `json:"group_id"`
	Name        string  `json:"name"`
	AvatarURL   *string `json:"avatar_url,omitempty"`
	MemberCount int     `json:"member_count"`
}

type CreateGroupRequest struct {
	Name          string   `json:"name"`
	MemberUserIDs []string `json:"member_user_ids"`
}

type ListGroupsResponse struct {
	Items []Group `json:"items"`
}

type PresignUploadRequest struct {
	FileName    string `json:"file_name"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
}

type PresignUploadResponse struct {
	FileID    string            `json:"file_id"`
	UploadURL string            `json:"upload_url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers,omitempty"`
}

type Notification struct {
	NotificationID string    `json:"notification_id"`
	Type           string    `json:"type"`
	Title          string    `json:"title"`
	Body           string    `json:"body"`
	CreatedAt      time.Time `json:"created_at"`
	Read           bool      `json:"read"`
}

type ListNotificationsResponse struct {
	Items []Notification `json:"items"`
}

type UserSettings struct {
	MessageNotificationsEnabled bool    `json:"message_notifications_enabled"`
	DesktopNotificationsEnabled bool    `json:"desktop_notifications_enabled"`
	DownloadDirectory           *string `json:"download_directory,omitempty"`
}

type PatchUserSettingsRequest struct {
	MessageNotificationsEnabled *bool   `json:"message_notifications_enabled,omitempty"`
	DesktopNotificationsEnabled *bool   `json:"desktop_notifications_enabled,omitempty"`
	DownloadDirectory           *string `json:"download_directory,omitempty"`
}
