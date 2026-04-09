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
	endpoint := oauth2.Endpoint{
		AuthURL:  cfg.BaseURL + "/protocol/openid-connect/auth",
		TokenURL: cfg.InternalURL + "/protocol/openid-connect/token",
	}

	return &KeycloakClient{
		configs: map[string]*oauth2.Config{
			"web": {
				ClientID:     cfg.Web.ClientID,
				ClientSecret: cfg.Web.ClientSecret,
				RedirectURL:  cfg.Web.RedirectURL,
				Endpoint:     endpoint,
				Scopes:       []string{"openid", "profile", "email"},
			},
			"mobile": {
				ClientID:     cfg.Mobile.ClientID,
				ClientSecret: cfg.Mobile.ClientSecret,
				RedirectURL:  cfg.Mobile.RedirectURL,
				Endpoint:     endpoint,
				Scopes:       []string{"openid", "profile", "email", "offline_access"},
			},
		},
	}
}

// GetAuthURL генерирует ссылку, на которую перенаправляется пользователь
func (k *KeycloakClient) GetAuthURL(state string, clientType string) string {
	return k.configs[clientType].AuthCodeURL(state)
}

// ExchangeCode меняет временный код на реальные токены (JWT)
func (k *KeycloakClient) ExchangeCode(ctx context.Context, code string, clientType string) (*oauth2.Token, error) {
	fmt.Println("ClientID= " + k.configs[clientType].ClientID)
	fmt.Println("ClientSecret= " + k.configs[clientType].ClientSecret)
	fmt.Println("RedirectURL= " + k.configs[clientType].RedirectURL)

	return k.configs[clientType].Exchange(ctx, code)
}

// RefreshToken получает новые токены, если Access истёк
func (k *KeycloakClient) RefreshToken(ctx context.Context, refreshToken string, clientType string) (*oauth2.Token, error) {
	return k.configs[clientType].TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken}).Token()
}
