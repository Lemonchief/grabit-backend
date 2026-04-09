package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	client "github.com/GrabIt-org/grabit-backend/services/bff/internal/client/keycloak"
	"golang.org/x/oauth2"
	"log/slog"
	"time"
)

type SessionRepository interface {
	Save(ctx context.Context, sessionID string, token *oauth2.Token, ttl time.Duration) error
	Get(ctx context.Context, sessionID string) (*oauth2.Token, error)
	Delete(ctx context.Context, sessionID string) error
}

type SSOService struct {
	log      *slog.Logger
	keycloak *client.KeycloakClient
	repo     SessionRepository
}

func NewSsoService(l *slog.Logger, k *client.KeycloakClient, r SessionRepository) *SSOService {
	return &SSOService{log: l, keycloak: k, repo: r}
}

// Authorize — основной метод обмена кода на сессию
func (s *SSOService) Authorize(ctx context.Context, code, clientType string) (string, error) {
	token, err := s.keycloak.ExchangeCode(ctx, code, clientType)
	if err != nil {
		s.log.Error("failed to exchange code", "error", err, "client", clientType)
		return "", fmt.Errorf("keycloak exchange failed: %w", err)
	}

	sessionID, err := generateSecureID(32)
	if err != nil {
		return "", err
	}

	ttl := s.calculateTTL(clientType)

	if err = s.repo.Save(ctx, sessionID, token, ttl); err != nil {
		s.log.Error("failed to save session to redis", "error", err, "sessionID", sessionID)
		return "", fmt.Errorf("repository save failed: %w", err)
	}
	s.log.Info("user authorized", "session_id", sessionID, "client", clientType)
	return sessionID, nil
}

func (s *SSOService) GetValidToken(ctx context.Context, sessionID, clientType string) (*oauth2.Token, error) {
	token, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		s.log.Debug("session not found in redis", "session_id", sessionID, "error", err)
		return nil, fmt.Errorf("session not found: %w", err)
	}

	if !token.Valid() {
		s.log.Info("token expired, attempting refresh", "session_id", sessionID, "client", clientType)

		newToken, err := s.refreshSession(ctx, sessionID, clientType, token)
		if err != nil {
			s.log.Error("failed to refresh session", "session_id", sessionID, "error", err)
			return nil, fmt.Errorf("refresh failed: %w", err)
		}

		return newToken, nil
	}

	return token, nil
}

// RefreshSession — обновление токена через Refresh Token
func (s *SSOService) refreshSession(ctx context.Context, sessionID, clientType string, oldToken *oauth2.Token) (*oauth2.Token, error) {
	newToken, err := s.keycloak.RefreshToken(ctx, oldToken.RefreshToken, clientType)
	if err != nil {
		s.log.Warn("refresh token expired or invalid", "session_id", sessionID, "error", err)
		_ = s.repo.Delete(ctx, sessionID) // Чистим Redis, если Keycloak отказал
		return nil, err
	}

	ttl := s.calculateTTL(clientType)

	if err = s.repo.Save(ctx, sessionID, newToken, ttl); err != nil {
		return nil, err
	}

	s.log.Debug("session refreshed", "session_id", sessionID)
	return newToken, nil
}

// Logout — удаление сессии
func (s *SSOService) Logout(ctx context.Context, sessionID string) error {
	return s.repo.Delete(ctx, sessionID)
}

// Вспомогательный метод для расчета TTL на основе твоих настроек
func (s *SSOService) calculateTTL(clientType string) time.Duration {
	if clientType == "mobile" {
		return 60 * 24 * time.Hour // SSO Session Max Remember Me / Offline Max
	}
	return 10 * time.Hour // SSO Session Max
}

// Вспомогательная функция для криптостойкого ID
func generateSecureID(length int) (string, error) {
	b := make([]byte, length)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
