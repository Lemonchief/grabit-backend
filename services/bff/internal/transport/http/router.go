package http

import (
	"log/slog"
	"net/http"

	httpSwagger "github.com/swaggo/http-swagger"
)

func NewRouter(log *slog.Logger, ssoH *SSOHandler, ssoM *SSOMiddleware) http.Handler {
	mux := http.NewServeMux()

	// Healthcheck — используется Docker и будущими оркестраторами
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Swagger UI — доступен по https://grabit.localhost/api/v1/swagger/
	mux.Handle("/api/v1/swagger/", httpSwagger.WrapHandler)

	// Публичные эндпоинты авторизации
	// --- WEB ---
	mux.HandleFunc("GET /api/v1/web/sso/login", ssoH.Login)
	mux.HandleFunc("GET /api/v1/web/sso/callback", ssoH.Callback)
	mux.HandleFunc("POST /api/v1/web/sso/logout", ssoH.Logout)

	// --- MOBILE ---
	mux.HandleFunc("GET /api/v1/mobile/sso/login", ssoH.Login)
	mux.HandleFunc("POST /api/v1/mobile/sso/exchange", ssoH.Exchange)
	mux.HandleFunc("POST /api/v1/mobile/sso/logout", ssoH.Logout)

	// Защищённые маршруты подключаются через ssoM.VerifySession:
	// mux.Handle("GET /api/v1/web/users/me", ssoM.VerifySession(http.HandlerFunc(userH.GetMe)))

	_ = ssoM // будет использован при добавлении защищённых роутов

	var handler http.Handler = mux
	handler = RequestLog(log)(handler)
	handler = RequestID(handler)
	return handler
}
