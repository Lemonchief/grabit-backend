package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"time"

	client "github.com/GrabIt-org/grabit-backend/services/bff/internal/client/keycloak"
	"golang.org/x/oauth2"
)

type SessionRepository interface {
	Save(ctx context.Context, sessionID string, token *oauth2.Token, ttl time.Duration) error
	Get(ctx context.Context, sessionID string) (*oauth2.Token, error)
	Delete(ctx context.Context, sessionID string) error
	SaveState(ctx context.Context, state string, ttl time.Duration) error
	DeleteState(ctx context.Context, state string) error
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

	ttl := s.calculateTTL(token, clientType)

	if err = s.repo.Save(ctx, sessionID, token, ttl); err != nil {
		s.log.Error("failed to save session to redis", "op", op, "error", err, "session_id", sessionID)
		return AuthorizeResult{}, fmt.Errorf("%s: repository save failed: %w", op, err)
	}

	// Вызываем User Service — upsert пользователя, получаем profile_complete.
	// JWT валидируется в User Service через JWKS Keycloak.
	profileComplete := true
	if s.userSvc != nil {
		_, profileComplete, err = s.userSvc.CreateUser(ctx, token.AccessToken)
		if err != nil {
			// Не прерываем авторизацию — пользователь залогинен, но profile_complete неизвестен.
			// Логируем ошибку, возвращаем false (клиент покажет форму дозаполнения).
			s.log.Error("user service CreateUser failed", "op", op, "error", err)
			profileComplete = false
		}
	}

	s.log.Info("user authorized", "session_id", sessionID, "client", clientType, "profile_complete", profileComplete)
	return AuthorizeResult{SessionID: sessionID, ProfileComplete: profileComplete}, nil
}

func (s *SSOService) GetValidToken(ctx context.Context, sessionID, clientType string) (*oauth2.Token, error) {
	const op = "service.SSOService.GetValidToken"

	token, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		s.log.Info("session not found in redis", "op", op, "session_id", sessionID, "error", err)
		return nil, fmt.Errorf("%s: session not found: %w", op, err)
	}

	if !token.Valid() {
		s.log.Info("token expired, attempting refresh", "session_id", sessionID, "client", clientType)
		newToken, err := s.refreshSession(ctx, sessionID, clientType, token)
		if err != nil {
			s.log.Error("failed to refresh session", "op", op, "session_id", sessionID, "error", err)
			return nil, fmt.Errorf("%s: refresh failed: %w", op, err)
		}
		return newToken, nil
	}

	return token, nil
}

func (s *SSOService) refreshSession(ctx context.Context, sessionID, clientType string, oldToken *oauth2.Token) (*oauth2.Token, error) {
	const op = "service.SSOService.refreshSession"

	newToken, err := s.keycloak.RefreshToken(ctx, oldToken.RefreshToken, clientType)
	if err != nil {
		s.log.Warn("refresh token expired or invalid", "session_id", sessionID, "error", err)
		if delErr := s.repo.Delete(ctx, sessionID); delErr != nil {
			s.log.Warn("failed to delete expired session from redis", "op", op, "session_id", sessionID, "error", delErr)
		}
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	ttl := s.calculateTTL(newToken, clientType)
	if err = s.repo.Save(ctx, sessionID, newToken, ttl); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	s.log.Info("session refreshed", "session_id", sessionID)
	return newToken, nil
}

func (s *SSOService) Logout(ctx context.Context, sessionID string) error {
	const op = "service.SSOService.Logout"
	if err := s.repo.Delete(ctx, sessionID); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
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
