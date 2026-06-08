package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/GrabIt-org/grabit-backend/services/bff/internal/config"
	"golang.org/x/oauth2"
)

type KeycloakClient struct {
	configs       map[string]*oauth2.Config
	publicHost    string // hostname injected as X-Forwarded-Host on token endpoint calls
	logoutURL     string // http://keycloak:8080/realms/grabit/protocol/openid-connect/logout
	adminBaseURL  string // http://keycloak:8080 — prefix for Admin REST API
	adminUsername string
	adminPassword string
}

func NewKeycloakClient(cfg config.KeycloakConfig) (*KeycloakClient, error) {
	tokenURL := cfg.InternalURL + "/protocol/openid-connect/token"
	logoutURL := cfg.InternalURL + "/protocol/openid-connect/revoke"

	baseURL, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid keycloak base_url: %w", err)
	}

	authURL := cfg.BaseURL + "/protocol/openid-connect/auth"

	// adminBaseURL: из "http://keycloak:8080/realms/grabit" → "http://keycloak:8080"
	adminBase := cfg.InternalURL
	if idx := strings.Index(adminBase, "/realms/"); idx != -1 {
		adminBase = adminBase[:idx]
	}

	return &KeycloakClient{
		configs: map[string]*oauth2.Config{
			"web": {
				ClientID:     cfg.Web.ClientID,
				ClientSecret: cfg.Web.ClientSecret,
				RedirectURL:  cfg.Web.RedirectURL,
				Endpoint:     oauth2.Endpoint{AuthURL: authURL, TokenURL: tokenURL},
				Scopes:       []string{"openid", "profile", "email"},
			},
			"mobile": {
				ClientID:     cfg.Mobile.ClientID,
				ClientSecret: cfg.Mobile.ClientSecret,
				RedirectURL:  cfg.Mobile.RedirectURL,
				Endpoint:     oauth2.Endpoint{AuthURL: authURL, TokenURL: tokenURL},
				Scopes:       []string{"openid", "profile", "email", "offline_access"},
			},
		},
		publicHost:    baseURL.Host,
		logoutURL:     logoutURL,
		adminBaseURL:  adminBase,
		adminUsername: cfg.Admin.Username,
		adminPassword: cfg.Admin.Password,
	}, nil
}

func (k *KeycloakClient) cfg(clientType string) (*oauth2.Config, error) {
	c, ok := k.configs[clientType]
	if !ok {
		return nil, fmt.Errorf("unknown client type: %s", clientType)
	}
	return c, nil
}

// ctxWithForwardedHost injects a custom HTTP client into ctx that adds X-Forwarded-Host
// and X-Forwarded-Proto on every request to Keycloak's token endpoint.
func (k *KeycloakClient) ctxWithForwardedHost(ctx context.Context) context.Context {
	if k.publicHost == "" {
		return ctx
	}
	t := &forwardedHostTransport{base: http.DefaultTransport, host: k.publicHost}
	return context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Transport: t})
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
	return c.Exchange(k.ctxWithForwardedHost(ctx), code)
}

// RefreshToken получает новые токены, если Access истёк
func (k *KeycloakClient) RefreshToken(ctx context.Context, refreshToken string, clientType string) (*oauth2.Token, error) {
	c, err := k.cfg(clientType)
	if err != nil {
		return nil, err
	}
	return c.TokenSource(k.ctxWithForwardedHost(ctx), &oauth2.Token{RefreshToken: refreshToken}).Token()
}

// LogoutSession завершает SSO-сессию Keycloak через backchannel logout.
// Ошибка не критична — Redis-сессия удаляется в любом случае.
func (k *KeycloakClient) LogoutSession(ctx context.Context, refreshToken, clientType string) error {
	c, err := k.cfg(clientType)
	if err != nil {
		return err
	}
	body := url.Values{
		"client_id":     {c.ClientID},
		"client_secret": {c.ClientSecret},
		"token":         {refreshToken},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.logoutURL, strings.NewReader(body.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("keycloak logout returned status %d", resp.StatusCode)
	}
	return nil
}

// DisableUser отключает пользователя в Keycloak через Admin REST API.
func (k *KeycloakClient) DisableUser(ctx context.Context, keycloakUserID string) error {
	return k.setUserEnabled(ctx, keycloakUserID, false)
}

// EnableUser включает пользователя в Keycloak через Admin REST API.
func (k *KeycloakClient) EnableUser(ctx context.Context, keycloakUserID string) error {
	return k.setUserEnabled(ctx, keycloakUserID, true)
}

func (k *KeycloakClient) setUserEnabled(ctx context.Context, keycloakUserID string, enabled bool) error {
	adminToken, err := k.getAdminToken(ctx)
	if err != nil {
		return fmt.Errorf("keycloak admin token: %w", err)
	}

	body, _ := json.Marshal(map[string]bool{"enabled": enabled})
	reqURL := fmt.Sprintf("%s/admin/realms/grabit/users/%s", k.adminBaseURL, keycloakUserID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, reqURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+adminToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("keycloak set enabled=%v returned %d: %s", enabled, resp.StatusCode, b)
	}
	return nil
}

// getAdminToken получает кратковременный admin-токен из master realm.
func (k *KeycloakClient) getAdminToken(ctx context.Context) (string, error) {
	tokenURL := k.adminBaseURL + "/realms/master/protocol/openid-connect/token"
	body := url.Values{
		"grant_type": {"password"},
		"client_id":  {"admin-cli"},
		"username":   {k.adminUsername},
		"password":   {k.adminPassword},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(body.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("keycloak admin token returned %d: %s", resp.StatusCode, b)
	}

	var result struct {
		AccessToken string `json:"access_token"`
	}
	if err = json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode admin token: %w", err)
	}
	return result.AccessToken, nil
}

// forwardedHostTransport добавляет X-Forwarded-Host и X-Forwarded-Proto к каждому запросу.
type forwardedHostTransport struct {
	base http.RoundTripper
	host string
}

func (t *forwardedHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("X-Forwarded-Host", t.host)
	req.Header.Set("X-Forwarded-Proto", "https")
	return t.base.RoundTrip(req)
}
