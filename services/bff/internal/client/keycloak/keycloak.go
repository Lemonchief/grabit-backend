package client

import (
	"context"
	"fmt"

	"github.com/GrabIt-org/grabit-backend/services/bff/internal/config"
	"golang.org/x/oauth2"
)

type KeycloakClient struct {
	configs map[string]*oauth2.Config
}

func NewKeycloakClient(cfg config.KeycloakConfig) *KeycloakClient {
	tokenURL := cfg.InternalURL + "/protocol/openid-connect/token"

	mobileAuthBase := cfg.BaseURL
	if cfg.MobileBaseURL != "" {
		mobileAuthBase = cfg.MobileBaseURL
	}

	return &KeycloakClient{
		configs: map[string]*oauth2.Config{
			"web": {
				ClientID:     cfg.Web.ClientID,
				ClientSecret: cfg.Web.ClientSecret,
				RedirectURL:  cfg.Web.RedirectURL,
				Endpoint: oauth2.Endpoint{
					AuthURL:  cfg.BaseURL + "/protocol/openid-connect/auth",
					TokenURL: tokenURL,
				},
				Scopes: []string{"openid", "profile", "email"},
			},
			"mobile": {
				ClientID:     cfg.Mobile.ClientID,
				ClientSecret: cfg.Mobile.ClientSecret,
				RedirectURL:  cfg.Mobile.RedirectURL,
				Endpoint: oauth2.Endpoint{
					AuthURL:  mobileAuthBase + "/protocol/openid-connect/auth",
					TokenURL: tokenURL,
				},
				Scopes: []string{"openid", "profile", "email", "offline_access"},
			},
		},
	}
}

func (k *KeycloakClient) cfg(clientType string) (*oauth2.Config, error) {
	c, ok := k.configs[clientType]
	if !ok {
		return nil, fmt.Errorf("unknown client type: %s", clientType)
	}
	return c, nil
}

// GetAuthURL генерирует ссылку, на которую перенаправляется пользователь
func (k *KeycloakClient) GetAuthURL(state string, clientType string) (string, error) {
	c, err := k.cfg(clientType)
	if err != nil {
		return "", err
	}
	return c.AuthCodeURL(state), nil
}

// ExchangeCode меняет временный код на реальные токены (JWT)
func (k *KeycloakClient) ExchangeCode(ctx context.Context, code string, clientType string) (*oauth2.Token, error) {
	c, err := k.cfg(clientType)
	if err != nil {
		return nil, err
	}
	return c.Exchange(ctx, code)
}

// RefreshToken получает новые токены, если Access истёк
func (k *KeycloakClient) RefreshToken(ctx context.Context, refreshToken string, clientType string) (*oauth2.Token, error) {
	c, err := k.cfg(clientType)
	if err != nil {
		return nil, err
	}
	return c.TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken}).Token()
}
