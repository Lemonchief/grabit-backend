package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	client "github.com/GrabIt-org/grabit-backend/services/bff/internal/client/keycloak"
	"golang.org/x/oauth2"
)

// SessionData хранит токен и внутренний user_id вместе в одной записи Redis.
type SessionData struct {
	Token  *oauth2.Token `json:"token"`
	UserID string        `json:"user_id"` // internal UUID из User Service (users.id)
}

type SessionRepository interface {
	Save(ctx context.Context, sessionID string, data *SessionData, ttl time.Duration) error
	Get(ctx context.Context, sessionID string) (*SessionData, error)
	Delete(ctx context.Context, sessionID string) error
	SaveState(ctx context.Context, state string, ttl time.Duration) error
	DeleteState(ctx context.Context, state string) error
	AddUserSession(ctx context.Context, userID, sessionID string) error
	RemoveUserSession(ctx context.Context, userID, sessionID string) error
	DeleteAllUserSessions(ctx context.Context, userID string) error
}

// UserServiceClient — интерфейс для вызова User Service из SSO.
// Позволяет тестировать SSOService без реального gRPC-клиента.
type UserServiceClient interface {
	CreateUser(ctx context.Context, accessToken string) (userID string, profileComplete bool, err error)
}

type SSOService struct {
	log      *slog.Logger
	keycloak *client.KeycloakClient
	repo     SessionRepository
	userSvc  UserServiceClient // nil если User Service не настроен
}

func NewSsoService(l *slog.Logger, k *client.KeycloakClient, r SessionRepository, u UserServiceClient) *SSOService {
	return &SSOService{log: l, keycloak: k, repo: r, userSvc: u}
}

// AuthorizeResult содержит результат Authorize.
type AuthorizeResult struct {
	SessionID       string
	ProfileComplete bool
}

// Authorize обменивает OAuth2 code на сессию.
// Вызывает User Service для upsert пользователя и получения profile_complete.
func (s *SSOService) Authorize(ctx context.Context, code, clientType string) (AuthorizeResult, error) {
	const op = "service.SSOService.Authorize"

	token, err := s.keycloak.ExchangeCode(ctx, code, clientType)
	if err != nil {
		s.log.Error("failed to exchange code", "op", op, "error", err, "client", clientType)
		return AuthorizeResult{}, fmt.Errorf("%s: keycloak exchange failed: %w", op, err)
	}

	sessionID, err := generateSecureID(32)
	if err != nil {
		return AuthorizeResult{}, fmt.Errorf("%s: %w", op, err)
	}

	// Вызываем User Service — upsert пользователя, получаем userID и profile_complete.
	// JWT валидируется в User Service через JWKS Keycloak.
	// userID нужен для передачи x-internal-user-id в Rent Service.
	var userID string
	profileComplete := true
	if s.userSvc != nil {
		userID, profileComplete, err = s.userSvc.CreateUser(ctx, token.AccessToken)
		if err != nil {
			// Не прерываем авторизацию — пользователь залогинен, но profile_complete неизвестен.
			// Логируем ошибку, возвращаем false (клиент покажет форму дозаполнения).
			s.log.Error("user service CreateUser failed", "op", op, "error", err)
			profileComplete = false
		}
	}

	ttl := s.calculateTTL(token, clientType)

	if err = s.repo.Save(ctx, sessionID, &SessionData{Token: token, UserID: userID}, ttl); err != nil {
		s.log.Error("failed to save session to redis", "op", op, "error", err, "session_id", sessionID)
		return AuthorizeResult{}, fmt.Errorf("%s: repository save failed: %w", op, err)
	}

	if userID != "" {
		if err = s.repo.AddUserSession(ctx, userID, sessionID); err != nil {
			s.log.Warn("failed to add session to user set", "op", op, "error", err, "user_id", userID)
		}
	}

	s.log.Info("user authorized", "session_id", sessionID, "client", clientType, "profile_complete", profileComplete)
	return AuthorizeResult{SessionID: sessionID, ProfileComplete: profileComplete}, nil
}

func (s *SSOService) GetValidSession(ctx context.Context, sessionID, clientType string) (*SessionData, error) {
	const op = "service.SSOService.GetValidSession"

	data, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		s.log.Info("session not found in redis", "op", op, "session_id", sessionID, "error", err)
		return nil, fmt.Errorf("%s: session not found: %w", op, err)
	}

	if !data.Token.Valid() {
		s.log.Info("token expired, attempting refresh", "session_id", sessionID, "client", clientType, "expiry", data.Token.Expiry)
		newData, err := s.refreshSession(ctx, sessionID, clientType, data)
		if err != nil {
			s.log.Error("failed to refresh session", "op", op, "session_id", sessionID, "error", err)
			return nil, fmt.Errorf("%s: refresh failed: %w", op, err)
		}
		data = newData
	}

	// Если при логине User Service был недоступен, user_id в сессии пустой.
	// Пробуем восстановить — иначе Rent Service отклонит запрос из-за отсутствия x-internal-user-id.
	if data.UserID == "" && s.userSvc != nil {
		userID, _, healErr := s.userSvc.CreateUser(ctx, data.Token.AccessToken)
		if healErr == nil && userID != "" {
			data.UserID = userID
			ttl := s.calculateTTL(data.Token, clientType)
			if saveErr := s.repo.Save(ctx, sessionID, data, ttl); saveErr != nil {
				s.log.Warn("session heal: failed to persist user_id", "op", op, "session_id", sessionID, "error", saveErr)
			} else {
				s.log.Info("session healed: user_id populated", "op", op, "session_id", sessionID)
			}
		} else if healErr != nil {
			s.log.Warn("session heal: user service unavailable", "op", op, "session_id", sessionID, "error", healErr)
		}
	}

	return data, nil
}

func (s *SSOService) refreshSession(ctx context.Context, sessionID, clientType string, old *SessionData) (*SessionData, error) {
	const op = "service.SSOService.refreshSession"

	newToken, err := s.keycloak.RefreshToken(ctx, old.Token.RefreshToken, clientType)
	if err != nil {
		// Удаляем сессию только если Keycloak явно отклонил refresh token (HTTP 400 invalid_grant).
		// При сетевых ошибках или временной недоступности Keycloak сессию сохраняем.
		var retrieveErr *oauth2.RetrieveError
		if errors.As(err, &retrieveErr) && retrieveErr.Response != nil && retrieveErr.Response.StatusCode == 400 {
			s.log.Warn("refresh token rejected by Keycloak, deleting session", "session_id", sessionID, "error", err)
			if delErr := s.repo.Delete(ctx, sessionID); delErr != nil {
				s.log.Warn("failed to delete rejected session from redis", "op", op, "session_id", sessionID, "error", delErr)
			}
		} else {
			s.log.Warn("transient error refreshing token, session preserved", "session_id", sessionID, "error", err)
		}
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	newData := &SessionData{Token: newToken, UserID: old.UserID}
	ttl := s.calculateTTL(newToken, clientType)
	if err = s.repo.Save(ctx, sessionID, newData, ttl); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	s.log.Info("session refreshed", "session_id", sessionID)
	return newData, nil
}

func (s *SSOService) Logout(ctx context.Context, sessionID, clientType string) error {
	const op = "service.SSOService.Logout"

	if data, err := s.repo.Get(ctx, sessionID); err == nil && data.Token != nil {
		if err := s.keycloak.LogoutSession(ctx, data.Token.RefreshToken, clientType); err != nil {
			s.log.Warn("keycloak backchannel logout failed", "op", op, "session_id", sessionID, "error", err)
		}
		if data.UserID != "" {
			if err := s.repo.RemoveUserSession(ctx, data.UserID, sessionID); err != nil {
				s.log.Warn("failed to remove session from user set", "op", op, "error", err)
			}
		}
	}

	if err := s.repo.Delete(ctx, sessionID); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// DeleteUserSessions удаляет все активные сессии пользователя из Redis (при блокировке).
func (s *SSOService) DeleteUserSessions(ctx context.Context, userID string) error {
	return s.repo.DeleteAllUserSessions(ctx, userID)
}

func (s *SSOService) GenerateState(ctx context.Context) (string, error) {
	const op = "service.SSOService.GenerateState"
	state, err := generateSecureID(16)
	if err != nil {
		return "", fmt.Errorf("%s: %w", op, err)
	}
	if err = s.repo.SaveState(ctx, state, 10*time.Minute); err != nil {
		return "", fmt.Errorf("%s: failed to save oauth state: %w", op, err)
	}
	return state, nil
}

func (s *SSOService) VerifyAndDeleteState(ctx context.Context, state string) error {
	const op = "service.SSOService.VerifyAndDeleteState"
	if err := s.repo.DeleteState(ctx, state); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (s *SSOService) calculateTTL(token *oauth2.Token, clientType string) time.Duration {
	if clientType != "mobile" {
		if ri := token.Extra("refresh_expires_in"); ri != nil {
			if v, ok := ri.(float64); ok && v > 0 {
				return time.Duration(v) * time.Second
			}
		}
	}
	if clientType == "mobile" {
		return 30 * 24 * time.Hour
	}
	return 10 * time.Hour
}

func generateSecureID(length int) (string, error) {
	b := make([]byte, length)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
