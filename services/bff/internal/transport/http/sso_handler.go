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
)

type SSOService interface {
	Authorize(ctx context.Context, code, clientType string) (service.AuthorizeResult, error)
	Logout(ctx context.Context, sessionID, clientType string) error
	GetValidSession(ctx context.Context, sessionID, clientType string) (*service.SessionData, error)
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

// ExchangeCodeReq — тело запроса /mobile/sso/exchange.
type ExchangeCodeReq struct {
	Code string `json:"code" example:"abc123"`
}

// ExchangeResp — ответ /mobile/sso/exchange.
type ExchangeResp struct {
	SessionID       string `json:"session_id"       example:"550e8400-e29b-41d4-a716-446655440000"`
	ProfileComplete bool   `json:"profile_complete" example:"false"`
}

func NewSSOHandler(log *slog.Logger, svc *service.SSOService, kc *client.KeycloakClient) *SSOHandler {
	return &SSOHandler{log: log, svc: svc, kc: kc}
}

// Login godoc
// @Summary      SSO Login
// @Description  Перенаправляет пользователя на страницу входа Keycloak. Работает для web и mobile клиентов в зависимости от пути запроса.
// @Tags         SSO
// @Produce      json
// @Success      307  "Redirect to Keycloak"
// @Failure      500  {object}   ErrorResponse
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
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	url, err := h.kc.GetAuthURL(state, clientType)
	if err != nil {
		log.Error("failed to build auth url", "error", err, "client", clientType)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	http.Redirect(w, r, url, http.StatusTemporaryRedirect)
}

// Callback godoc
// @Summary      SSO Callback (Web)
// @Description  Принимает код авторизации от Keycloak, создаёт сессию и устанавливает cookie session_id. Только для web-клиента.
// @Tags         SSO
// @Produce      json
// @Param        code   query  string  true  "Authorization code from Keycloak"
// @Param        state  query  string  true  "CSRF state token"
// @Success      302    "Redirect to /"
// @Failure      400    {object}   ErrorResponse
// @Failure      401    {object}   ErrorResponse
// @Router       /web/sso/callback [get]
func (h *SSOHandler) Callback(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))

	state := r.URL.Query().Get("state")
	if state == "" {
		log.Warn("callback missing state parameter")
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	if err := h.svc.VerifyAndDeleteState(ctx, state); err != nil {
		log.Warn("invalid or expired oauth state", "error", err)
		writeError(w, http.StatusBadRequest, "invalid state")
		return
	}

	code := r.URL.Query().Get("code")
	result, err := h.svc.Authorize(ctx, code, "web")
	if err != nil {
		log.Error("auth failed", "error", err)
		writeError(w, http.StatusUnauthorized, "unauthorized")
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
// @Param        body  body      ExchangeCodeReq  true  "Authorization code"
// @Success      200   {object}  APIResponse{data=ExchangeResp}
// @Failure      400   {object}  ErrorResponse
// @Failure      401   {object}  ErrorResponse
// @Failure      500   {object}  ErrorResponse
// @Router       /mobile/sso/exchange [post]
func (h *SSOHandler) Exchange(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))

	var req ExchangeCodeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Warn("failed to decode exchange request", "error", err)
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	result, err := h.svc.Authorize(ctx, req.Code, "mobile")
	if err != nil {
		log.Error("auth failed", "error", err, "client", "mobile")
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	writeSuccess(w, http.StatusOK, ExchangeResp{
		SessionID:       result.SessionID,
		ProfileComplete: result.ProfileComplete,
	})
}

// Logout godoc
// @Summary      SSO Logout
// @Description  Удаляет сессию. Web: читает session_id из cookie, сбрасывает cookie. Mobile: читает session_id из Bearer-токена.
// @Tags         SSO
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  OKResponse
// @Failure      400  {object}  ErrorResponse
// @Failure      500  {object}  ErrorResponse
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
			writeError(w, http.StatusBadRequest, "no active session")
			return
		}
		sessionID = cookie.Value
	} else {
		authHeader := r.Header.Get("Authorization")
		sessionID = strings.TrimPrefix(authHeader, "Bearer ")
	}

	if sessionID == "" {
		log.Warn("logout failed: empty session id", "client", clientType)
		writeError(w, http.StatusBadRequest, "empty session id")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if err := h.svc.Logout(ctx, sessionID, clientType); err != nil {
		log.Error("failed to delete session from redis", "error", err, "session_id", sessionID)
		writeError(w, http.StatusInternalServerError, "failed to logout")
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
	writeSuccess(w, http.StatusOK, nil)
}

func (h *SSOHandler) detectClient(path string) string {
	if strings.Contains(path, "/mobile/") {
		return "mobile"
	}
	return "web"
}
