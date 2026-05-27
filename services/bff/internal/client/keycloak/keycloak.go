package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/GrabIt-org/grabit-backend/services/bff/internal/config"
	"golang.org/x/oauth2"
)

type KeycloakClient struct {
	configs     map[string]*oauth2.Config
	publicHosts map[string]string // clientType → hostname used during login (e.g. "keycloak.localhost")
}

func NewKeycloakClient(cfg config.KeycloakConfig) *KeycloakClient {
	tokenURL := cfg.InternalURL + "/protocol/openid-connect/token"

	mobileAuthBase := cfg.BaseURL
	if cfg.MobileBaseURL != "" {
		mobileAuthBase = cfg.MobileBaseURL
	}

	// Extract hostnames so we can inject X-Forwarded-Host on token endpoint calls.
	// Keycloak derives the issuer URL from the effective hostname of the incoming request.
	// When BFF calls http://keycloak:8080 directly (no Traefik), Keycloak sees "keycloak:8080"
	// as the hostname and expects iss=http://keycloak:8080/realms/grabit, but the token was
	// issued via the public URL → invalid_grant.
	// With KC_HOSTNAME_URL set (production), Keycloak ignores X-Forwarded-Host anyway.
	webHost := hostFrom(cfg.BaseURL)
	mobileHost := hostFrom(mobileAuthBase)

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
		publicHosts: map[string]string{
			"web":    webHost,
			"mobile": mobileHost,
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

// ctxWithForwardedHost injects a custom HTTP client into ctx that adds X-Forwarded-Host
// and X-Forwarded-Proto on every request to Keycloak's token endpoint.
func (k *KeycloakClient) ctxWithForwardedHost(ctx context.Context, clientType string) context.Context {
	host, ok := k.publicHosts[clientType]
	if !ok || host == "" {
		return ctx
	}
	t := &forwardedHostTransport{base: http.DefaultTransport, host: host}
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
	return c.Exchange(k.ctxWithForwardedHost(ctx, clientType), code)
}

// RefreshToken получает новые токены, если Access истёк
func (k *KeycloakClient) RefreshToken(ctx context.Context, refreshToken string, clientType string) (*oauth2.Token, error) {
	c, err := k.cfg(clientType)
	if err != nil {
		return nil, err
	}
	return c.TokenSource(k.ctxWithForwardedHost(ctx, clientType), &oauth2.Token{RefreshToken: refreshToken}).Token()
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

func hostFrom(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Host
}
