package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	client "github.com/GrabIt-org/grabit-backend/services/bff/internal/client/keycloak"
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/service"
	"golang.org/x/oauth2"
)

type SSOService interface {
	Authorize(ctx context.Context, code, clientType string) (service.AuthorizeResult, error)
	Logout(ctx context.Context, sessionID string) error
	GetValidToken(ctx context.Context, sessionID, clientType string) (*oauth2.Token, error)
	GenerateState(ctx context.Context) (string, error)
	VerifyAndDeleteState(ctx context.Context, state string) error
}

type KeycloakProvider interface {
	GetAuthURL(state, clientType string) (string, error)
}

type SSOHandler struct {
	log *slog.Logger
	svc SSOService
	kc  KeycloakProvider
}

func NewSSOHandler(log *slog.Logger, svc *service.SSOService, kc *client.KeycloakClient) *SSOHandler {
	return &SSOHandler{log: log, svc: svc, kc: kc}
}

// Login godoc
// @Summary      SSO Login
// @Description  Перенаправляет пользователя на страницу входа Keycloak. Работает для web и mobile клиентов в зависимости от пути запроса.
// @Tags         SSO
// @Success      307  {string}  string  "Redirect to Keycloak"
// @Failure      500  {string}  string  "Internal server error"
// @Router       /web/sso/login [get]
// @Router       /mobile/sso/login [get]
func (h *SSOHandler) Login(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))
	clientType := h.detectClient(r.URL.Path)

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	state, err := h.svc.GenerateState(ctx)
	if err != nil {
		log.Error("failed to generate oauth state", "error", err, "client", clientType)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	url, err := h.kc.GetAuthURL(state, clientType)
	if err != nil {
		log.Error("failed to build auth url", "error", err, "client", clientType)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, url, http.StatusTemporaryRedirect)
}

// Callback godoc
// @Summary      SSO Callback (Web)
// @Description  Принимает код авторизации от Keycloak, создаёт сессию и устанавливает cookie session_id. Только для web-клиента.
// @Tags         SSO
// @Param        code   query  string  true  "Authorization code from Keycloak"
// @Param        state  query  string  true  "CSRF state token"
// @Success      302    {string}  string  "Redirect to /"
// @Failure      400    {string}  string  "Invalid state or missing code"
// @Failure      401    {string}  string  "Unauthorized"
// @Router       /web/sso/callback [get]
func (h *SSOHandler) Callback(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))

	state := r.URL.Query().Get("state")
	if state == "" {
		log.Warn("callback missing state parameter")
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	if err := h.svc.VerifyAndDeleteState(ctx, state); err != nil {
		log.Warn("invalid or expired oauth state", "error", err)
		http.Error(w, "invalid state", http.StatusBadRequest)
		return
	}

	code := r.URL.Query().Get("code")
	result, err := h.svc.Authorize(ctx, code, "web")
	if err != nil {
		log.Error("auth failed", "error", err)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "session_id",
		Value:    result.SessionID,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(10 * time.Hour.Seconds()),
	})

	redirectURL := "/"
	if !result.ProfileComplete {
		redirectURL = "/?profile_complete=false"
	}
	http.Redirect(w, r, redirectURL, http.StatusFound)
}

// Exchange godoc
// @Summary      SSO Token Exchange (Mobile)
// @Description  Принимает код авторизации от мобильного приложения и возвращает session_id. Только для mobile-клиента.
// @Tags         SSO
// @Accept       json
// @Produce      json
// @Param        body  body  object{code=string}  true  "Authorization code"
// @Success      200   {object}  object{session_id=string}
// @Failure      400   {string}  string  "Invalid request"
// @Failure      401   {string}  string  "Unauthorized"
// @Router       /mobile/sso/exchange [post]
func (h *SSOHandler) Exchange(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))

	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Warn("failed to decode exchange request", "error", err)
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	result, err := h.svc.Authorize(ctx, req.Code, "mobile")
	if err != nil {
		log.Error("auth failed", "error", err, "client", "mobile")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	data, err := json.Marshal(map[string]any{
		"session_id":       result.SessionID,
		"profile_complete": result.ProfileComplete,
	})
	if err != nil {
		log.Error("failed to marshal response", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if _, err = w.Write(data); err != nil {
		log.Error("failed to write response", "error", err)
	}
}

// Logout godoc
// @Summary      SSO Logout
// @Description  Удаляет сессию. Web: читает session_id из cookie, сбрасывает cookie. Mobile: читает session_id из Bearer-токена.
// @Tags         SSO
// @Security     BearerAuth
// @Success      204  {string}  string  "No content"
// @Failure      400  {string}  string  "No active session"
// @Failure      500  {string}  string  "Internal server error"
// @Router       /web/sso/logout [post]
// @Router       /mobile/sso/logout [post]
func (h *SSOHandler) Logout(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))
	clientType := h.detectClient(r.URL.Path)

	var sessionID string
	if clientType == "web" {
		cookie, err := r.Cookie("session_id")
		if err != nil {
			log.Warn("logout failed: no session cookie found", "error", err)
			http.Error(w, "no active session", http.StatusBadRequest)
			return
		}
		sessionID = cookie.Value
	} else {
		authHeader := r.Header.Get("Authorization")
		sessionID = strings.TrimPrefix(authHeader, "Bearer ")
	}

	if sessionID == "" {
		log.Warn("logout failed: empty session id", "client", clientType)
		http.Error(w, "empty session id", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if err := h.svc.Logout(ctx, sessionID); err != nil {
		log.Error("failed to delete session from redis", "error", err, "session_id", sessionID)
		http.Error(w, "failed to logout", http.StatusInternalServerError)
		return
	}

	if clientType == "web" {
		http.SetCookie(w, &http.Cookie{
			Name:     "session_id",
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			Secure:   true,
			SameSite: http.SameSiteStrictMode,
			MaxAge:   -1,
		})
	}

	log.Info("user logged out successfully", "session_id", sessionID, "client", clientType)
	w.WriteHeader(http.StatusNoContent)
}

func (h *SSOHandler) detectClient(path string) string {
	if strings.Contains(path, "/mobile/") {
		return "mobile"
	}
	return "web"
}
