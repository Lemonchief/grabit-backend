package http

import (
	"log/slog"
	"net/http"
)

func NewRouter(log *slog.Logger, ssoH *SSOHandler, ssoM *SSOMiddleware) http.Handler {
	mux := http.NewServeMux()

	// Публичные эндпоинты авторизации
	// --- WEB ---
	mux.HandleFunc("GET /api/v1/web/sso/login", ssoH.Login)
	mux.HandleFunc("GET /api/v1/web/sso/callback", ssoH.Callback)
	mux.HandleFunc("POST /api/v1/web/sso/logout", ssoH.Logout)

	// --- MOBILE ---
	mux.HandleFunc("GET /api/v1/mobile/sso/login", ssoH.Login)
	mux.HandleFunc("POST /api/v1/mobile/sso/exchange", ssoH.Exchange)
	mux.HandleFunc("POST /api/v1/mobile/sso/logout", ssoH.Logout)

	// Пример защищенного маршрута (через Middleware)
	// mux.Handle("GET /api/v1/web/users/me", ssoM.Auth(http.HandlerFunc(userHandler)))

	return mux
}
