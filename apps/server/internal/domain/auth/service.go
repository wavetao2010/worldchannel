package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"worldchannel/apps/server/internal/domain/model"
	"worldchannel/apps/server/internal/platform/id"
	"worldchannel/apps/server/internal/platform/store/memory"
)

type SessionRevoker interface {
	RevokeSession(userID, sessionID string)
	RevokeSessions(userID string, sessionIDs []string)
}

type Service struct {
	store      *memory.Store
	ids        *id.Generator
	secret     []byte
	revoker    SessionRevoker
	accessTTL  time.Duration
	refreshTTL time.Duration
}

func NewService(store *memory.Store, ids *id.Generator, jwtSecret string, revokers ...SessionRevoker) *Service {
	var revoker SessionRevoker
	if len(revokers) > 0 {
		revoker = revokers[0]
	}

	return &Service{
		store:      store,
		ids:        ids,
		secret:     []byte(jwtSecret),
		revoker:    revoker,
		accessTTL:  15 * time.Minute,
		refreshTTL: 7 * 24 * time.Hour,
	}
}

func (s *Service) Register(ctx context.Context, req model.RegisterRequest) (model.AuthSession, error) {
	if len(strings.TrimSpace(req.Username)) < 3 {
		return model.AuthSession{}, fmt.Errorf("validate username: %w", model.ErrInvalidInput)
	}
	if len(req.Password) < 8 {
		return model.AuthSession{}, fmt.Errorf("validate password: %w", model.ErrInvalidInput)
	}
	if strings.TrimSpace(req.DisplayName) == "" || strings.TrimSpace(req.DeviceName) == "" {
		return model.AuthSession{}, fmt.Errorf("validate register request: %w", model.ErrInvalidInput)
	}

	profile := model.UserProfile{
		UserID:      s.ids.New("usr"),
		Username:    strings.TrimSpace(req.Username),
		DisplayName: strings.TrimSpace(req.DisplayName),
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return model.AuthSession{}, fmt.Errorf("hash password: %w", err)
	}

	if err := s.store.CreateUser(ctx, profile, string(hash)); err != nil {
		if errors.Is(err, memory.ErrConflict) {
			return model.AuthSession{}, fmt.Errorf("create user: %w", model.ErrConflict)
		}
		return model.AuthSession{}, fmt.Errorf("create user: %w", err)
	}

	session, err := s.newSession(ctx, profile, req.DeviceName)
	if err != nil {
		return model.AuthSession{}, fmt.Errorf("create session: %w", err)
	}

	return session, nil
}

func (s *Service) Login(ctx context.Context, req model.LoginRequest) (model.AuthSession, error) {
	req.Login = strings.TrimSpace(req.Login)
	if req.Login == "" || req.Password == "" || strings.TrimSpace(req.DeviceName) == "" {
		return model.AuthSession{}, fmt.Errorf("validate login request: %w", model.ErrInvalidInput)
	}

	record, err := s.store.GetUserByUsername(ctx, req.Login)
	if err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			return model.AuthSession{}, fmt.Errorf("lookup user: %w", model.ErrUnauthorized)
		}
		return model.AuthSession{}, fmt.Errorf("lookup user: %w", err)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(record.PasswordHash), []byte(req.Password)); err != nil {
		return model.AuthSession{}, fmt.Errorf("compare password: %w", model.ErrUnauthorized)
	}

	session, err := s.newSession(ctx, record.Profile, req.DeviceName)
	if err != nil {
		return model.AuthSession{}, fmt.Errorf("create session: %w", err)
	}

	return session, nil
}

func (s *Service) Refresh(ctx context.Context, refreshToken string) (model.RefreshTokenResponse, error) {
	token, err := s.parseToken(refreshToken, "refresh")
	if err != nil {
		return model.RefreshTokenResponse{}, fmt.Errorf("parse refresh token: %w", model.ErrUnauthorized)
	}

	session, err := s.store.GetSessionByRefreshToken(ctx, refreshToken)
	if err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			if revokeErr := s.revokeSessionFamily(ctx, token.FamilyID); revokeErr != nil && !errors.Is(revokeErr, memory.ErrNotFound) {
				return model.RefreshTokenResponse{}, fmt.Errorf("revoke rotated session family: %w", revokeErr)
			}
			return model.RefreshTokenResponse{}, fmt.Errorf("lookup session: %w", model.ErrUnauthorized)
		}
		return model.RefreshTokenResponse{}, fmt.Errorf("lookup session: %w", err)
	}
	if session.SessionID != token.SessionID || session.FamilyID != token.FamilyID || session.Revoked {
		if revokeErr := s.revokeSessionFamily(ctx, session.FamilyID); revokeErr != nil && !errors.Is(revokeErr, memory.ErrNotFound) {
			return model.RefreshTokenResponse{}, fmt.Errorf("revoke compromised session family: %w", revokeErr)
		}
		return model.RefreshTokenResponse{}, fmt.Errorf("validate session: %w", model.ErrUnauthorized)
	}
	if time.Now().UTC().After(session.RefreshExpiry) {
		return model.RefreshTokenResponse{}, fmt.Errorf("validate session: %w", model.ErrUnauthorized)
	}

	rotatedSession, rotatedTokens, err := s.buildRotatedSession(session)
	if err != nil {
		return model.RefreshTokenResponse{}, fmt.Errorf("create rotated session: %w", err)
	}
	if _, err := s.store.RotateSessionByRefreshToken(ctx, refreshToken, rotatedSession); err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			if revokeErr := s.revokeSessionFamily(ctx, token.FamilyID); revokeErr != nil && !errors.Is(revokeErr, memory.ErrNotFound) {
				return model.RefreshTokenResponse{}, fmt.Errorf("revoke compromised session family: %w", revokeErr)
			}
			return model.RefreshTokenResponse{}, fmt.Errorf("replace session: %w", model.ErrUnauthorized)
		}
		return model.RefreshTokenResponse{}, fmt.Errorf("replace session: %w", err)
	}
	if s.revoker != nil {
		s.revoker.RevokeSession(session.UserID, session.SessionID)
	}

	return model.RefreshTokenResponse{Tokens: rotatedTokens}, nil
}

func (s *Service) Authenticate(ctx context.Context, bearerToken string) (string, string, error) {
	token, err := s.parseToken(bearerToken, "access")
	if err != nil {
		return "", "", fmt.Errorf("parse access token: %w", model.ErrUnauthorized)
	}

	session, err := s.store.GetSessionByID(ctx, token.SessionID)
	if err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			return "", "", fmt.Errorf("lookup session: %w", model.ErrUnauthorized)
		}
		return "", "", fmt.Errorf("lookup session: %w", err)
	}
	if session.Revoked || session.FamilyID != token.FamilyID {
		return "", "", fmt.Errorf("validate session: %w", model.ErrUnauthorized)
	}

	return session.UserID, session.SessionID, nil
}

func (s *Service) AccessTokenExpiresAt(bearerToken string) (time.Time, error) {
	token, err := s.parseToken(bearerToken, "access")
	if err != nil {
		return time.Time{}, fmt.Errorf("parse access token expiry: %w", model.ErrUnauthorized)
	}
	return token.ExpiresAt, nil
}

func (s *Service) Logout(ctx context.Context, bearerToken string) error {
	token, err := s.parseToken(bearerToken, "access")
	if err != nil {
		return fmt.Errorf("parse access token: %w", model.ErrUnauthorized)
	}

	session, err := s.store.GetSessionByID(ctx, token.SessionID)
	if err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			return fmt.Errorf("lookup session: %w", model.ErrUnauthorized)
		}
		return fmt.Errorf("lookup session: %w", err)
	}
	if session.Revoked || session.FamilyID != token.FamilyID {
		return fmt.Errorf("validate session: %w", model.ErrUnauthorized)
	}

	if err := s.revokeSessionFamily(ctx, session.FamilyID); err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			return fmt.Errorf("revoke session family: %w", model.ErrUnauthorized)
		}
		return fmt.Errorf("revoke session family: %w", err)
	}

	return nil
}

func (s *Service) revokeSessionFamily(ctx context.Context, familyID string) error {
	revokedSessions, err := s.store.RevokeSessionFamily(ctx, familyID)
	if err != nil {
		return err
	}
	if s.revoker != nil && len(revokedSessions) > 0 {
		sessionIDs := make([]string, 0, len(revokedSessions))
		for _, session := range revokedSessions {
			sessionIDs = append(sessionIDs, session.SessionID)
		}
		s.revoker.RevokeSessions(revokedSessions[0].UserID, sessionIDs)
	}
	return nil
}

func (s *Service) newSession(ctx context.Context, profile model.UserProfile, deviceName string) (model.AuthSession, error) {
	sessionRecord, authSession, err := s.buildSession(profile, deviceName, "")
	if err != nil {
		return model.AuthSession{}, err
	}

	if err := s.store.SaveSession(ctx, sessionRecord); err != nil {
		return model.AuthSession{}, fmt.Errorf("save session: %w", err)
	}

	return authSession, nil
}

func (s *Service) buildRotatedSession(previous memory.SessionRecord) (memory.SessionRecord, model.AuthTokens, error) {
	sessionRecord, authSession, err := s.buildSession(model.UserProfile{UserID: previous.UserID}, previous.Device.DeviceName, previous.FamilyID)
	if err != nil {
		return memory.SessionRecord{}, model.AuthTokens{}, err
	}

	sessionRecord.Device = previous.Device
	authSession.Device = previous.Device
	return sessionRecord, authSession.Tokens, nil
}

func (s *Service) buildSession(profile model.UserProfile, deviceName, familyID string) (memory.SessionRecord, model.AuthSession, error) {
	now := time.Now().UTC()
	sessionID := s.ids.New("sess")
	if familyID == "" {
		familyID = s.ids.New("fam")
	}
	device := model.DeviceSession{
		DeviceID:   s.ids.New("dev"),
		DeviceName: strings.TrimSpace(deviceName),
		Platform:   runtime.GOOS,
	}

	accessToken, err := s.signToken("access", sessionID, familyID, s.accessTTL)
	if err != nil {
		return memory.SessionRecord{}, model.AuthSession{}, fmt.Errorf("sign access token: %w", err)
	}
	refreshToken, err := s.signToken("refresh", sessionID, familyID, s.refreshTTL)
	if err != nil {
		return memory.SessionRecord{}, model.AuthSession{}, fmt.Errorf("sign refresh token: %w", err)
	}

	sessionRecord := memory.SessionRecord{
		SessionID:     sessionID,
		FamilyID:      familyID,
		UserID:        profile.UserID,
		Device:        device,
		RefreshToken:  refreshToken,
		RefreshExpiry: now.Add(s.refreshTTL),
		CreatedAt:     now,
	}
	authSession := model.AuthSession{
		User: profile,
		Tokens: model.AuthTokens{
			AccessToken:      accessToken,
			RefreshToken:     refreshToken,
			ExpiresInSeconds: int64(s.accessTTL.Seconds()),
		},
		Device: device,
	}
	return sessionRecord, authSession, nil
}

type signedToken struct {
	Kind      string
	SessionID string
	FamilyID  string
	TokenID   string
	ExpiresAt time.Time
}

func (s *Service) signToken(kind, sessionID, familyID string, ttl time.Duration) (string, error) {
	expiresAt := time.Now().UTC().Add(ttl)
	payload := fmt.Sprintf("%s|%s|%s|%d|%s", kind, sessionID, familyID, expiresAt.Unix(), s.ids.New("tok"))
	mac := hmac.New(sha256.New, s.secret)
	if _, err := mac.Write([]byte(payload)); err != nil {
		return "", fmt.Errorf("sign payload: %w", err)
	}
	signature := mac.Sum(nil)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func (s *Service) parseToken(raw, wantKind string) (signedToken, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 2 {
		return signedToken{}, model.ErrUnauthorized
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return signedToken{}, fmt.Errorf("decode payload: %w", err)
	}
	signatureBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return signedToken{}, fmt.Errorf("decode signature: %w", err)
	}

	mac := hmac.New(sha256.New, s.secret)
	if _, err := mac.Write(payloadBytes); err != nil {
		return signedToken{}, fmt.Errorf("re-sign payload: %w", err)
	}
	if !hmac.Equal(signatureBytes, mac.Sum(nil)) {
		return signedToken{}, model.ErrUnauthorized
	}

	segments := strings.Split(string(payloadBytes), "|")
	if len(segments) != 5 {
		return signedToken{}, model.ErrUnauthorized
	}
	if segments[0] != wantKind {
		return signedToken{}, model.ErrUnauthorized
	}

	var unixSeconds int64
	if _, err := fmt.Sscanf(segments[3], "%d", &unixSeconds); err != nil {
		return signedToken{}, fmt.Errorf("parse expires_at: %w", err)
	}

	token := signedToken{
		Kind:      segments[0],
		SessionID: segments[1],
		FamilyID:  segments[2],
		TokenID:   segments[4],
		ExpiresAt: time.Unix(unixSeconds, 0).UTC(),
	}
	if time.Now().UTC().After(token.ExpiresAt) {
		return signedToken{}, model.ErrUnauthorized
	}
	return token, nil
}
