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
	Authorize(ctx context.Context, code, clientType string) (string, error)
	Logout(ctx context.Context, sessionID string) error
	GetValidToken(ctx context.Context, sessionID, clientType string) (*oauth2.Token, error)
}

type KeycloakProvider interface {
	GetAuthURL(state, clientType string) string
}

type SSOHandler struct {
	log *slog.Logger
	svc SSOService
	kc  KeycloakProvider
}

func NewSSOHandler(log *slog.Logger, svc *service.SSOService, kc *client.KeycloakClient) *SSOHandler {
	return &SSOHandler{log: log, svc: svc, kc: kc}
}

func (h *SSOHandler) Login(w http.ResponseWriter, r *http.Request) {
	clientType := h.detectClient(r.URL.Path)
	url := h.kc.GetAuthURL("state", clientType)
	http.Redirect(w, r, url, http.StatusTemporaryRedirect)
}

func (h *SSOHandler) Callback(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")

	sessionID, err := h.svc.Authorize(r.Context(), code, "web")
	if err != nil {
		h.log.Error("auth failed", "err", err)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "session_id",
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(10 * time.Hour.Seconds())})
	http.Redirect(w, r, "/", http.StatusFound)

}

func (h *SSOHandler) Exchange(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	sessionID, err := h.svc.Authorize(r.Context(), req.Code, "mobile")
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	data, err := json.Marshal(map[string]string{"session_id": sessionID})
	if err != nil {
		h.log.Error("failed to marshal response", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if _, err = w.Write(data); err != nil {
		h.log.Error("failed to write response", "err", err)
	}
}

func (h *SSOHandler) Logout(w http.ResponseWriter, r *http.Request) {
	var sessionID string
	clientType := h.detectClient(r.URL.Path)

	if clientType == "web" {
		cookie, err := r.Cookie("session_id")
		if err != nil {
			h.log.Warn("logout failed: no session cookie found", "err", err)
			http.Error(w, "no active session", http.StatusBadRequest)
			return
		}
		sessionID = cookie.Value
	} else {
		authHeader := r.Header.Get("Authorization")
		sessionID = strings.TrimPrefix(authHeader, "Bearer ")
	}

	if sessionID == "" {
		h.log.Warn("logout failed: empty session id", "client", clientType)
		http.Error(w, "empty session id", http.StatusBadRequest)
		return
	}

	if err := h.svc.Logout(r.Context(), sessionID); err != nil {
		h.log.Error("failed to delete session from redis", "error", err, "session_id", sessionID)
		http.Error(w, "failed to logout", http.StatusInternalServerError)
		return
	}

	if clientType == "web" {
		http.SetCookie(w, &http.Cookie{
			Name:     "session_id",
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			MaxAge:   -1,
		})
	}

	h.log.Info("user logged out successfully", "session_id", sessionID, "client", clientType)
	w.WriteHeader(http.StatusNoContent)
}

func (h *SSOHandler) detectClient(path string) string {
	if strings.Contains(path, "/mobile/") {
		return "mobile"
	}
	return "web"
}
