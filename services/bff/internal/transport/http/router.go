package http

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	httpSwagger "github.com/swaggo/http-swagger"
	"github.com/swaggo/swag"
)

func NewRouter(log *slog.Logger, ssoH *SSOHandler, ssoM *SSOMiddleware, userH *UserHandler) http.Handler {
	mux := http.NewServeMux()

	// Healthcheck
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Swagger — отдельный UI для web и mobile.
	// doc.json регистрируется раньше, чтобы перехватить запрос до WrapHandler.
	mux.HandleFunc("GET /api/v1/web/swagger/doc.json", swaggerSpec("web"))
	mux.HandleFunc("GET /api/v1/mobile/swagger/doc.json", swaggerSpec("mobile"))
	mux.Handle("/api/v1/web/swagger/", httpSwagger.Handler(
		httpSwagger.URL("/api/v1/web/swagger/doc.json"),
	))
	mux.Handle("/api/v1/mobile/swagger/", httpSwagger.Handler(
		httpSwagger.URL("/api/v1/mobile/swagger/doc.json"),
	))

	// --- SSO: WEB ---
	mux.HandleFunc("GET /api/v1/web/sso/login", ssoH.Login)
	mux.HandleFunc("GET /api/v1/web/sso/callback", ssoH.Callback)
	mux.HandleFunc("POST /api/v1/web/sso/logout", ssoH.Logout)

	// --- SSO: MOBILE ---
	mux.HandleFunc("GET /api/v1/mobile/sso/login", ssoH.Login)
	mux.HandleFunc("POST /api/v1/mobile/sso/exchange", ssoH.Exchange)
	mux.HandleFunc("POST /api/v1/mobile/sso/logout", ssoH.Logout)

	// --- USERS: public (no auth) ---
	for _, prefix := range []string{"web", "mobile"} {
		p := "/api/v1/" + prefix
		mux.HandleFunc("GET "+p+"/users/username-check", userH.CheckUsername)
		mux.HandleFunc("GET "+p+"/users/{username}", userH.GetUserProfile)
	}

	// --- USERS: protected (VerifySession middleware) ---
	for _, prefix := range []string{"web", "mobile"} {
		p := "/api/v1/" + prefix
		mux.Handle("POST "+p+"/users/me/profile/complete", ssoM.VerifySession(http.HandlerFunc(userH.CompleteProfile)))
		mux.Handle("PUT "+p+"/users/me/profile", ssoM.VerifySession(http.HandlerFunc(userH.UpdateProfile)))
		mux.Handle("GET "+p+"/users/me", ssoM.VerifySession(http.HandlerFunc(userH.GetMe)))
		mux.Handle("DELETE "+p+"/users/me", ssoM.VerifySession(http.HandlerFunc(userH.DeleteUser)))
		mux.Handle("POST "+p+"/users/me/avatar", ssoM.VerifySession(http.HandlerFunc(userH.UploadAvatar)))
		mux.Handle("DELETE "+p+"/users/me/avatar", ssoM.VerifySession(http.HandlerFunc(userH.RemoveAvatar)))
	}

	var handler http.Handler = mux
	handler = RequestLog(log)(handler)
	handler = RequestID(handler)
	return handler
}

// swaggerSpec возвращает handler, отдающий OpenAPI-спецификацию,
// отфильтрованную по клиентскому префиксу (/api/v1/web/ или /api/v1/mobile/).
func swaggerSpec(clientType string) http.HandlerFunc {
	// Swag хранит пути относительно basePath, т.е. без /api/v1
	prefix := "/" + clientType + "/"

	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := swag.ReadDoc()
		if err != nil {
			http.Error(w, "swagger spec not available", http.StatusNotFound)
			return
		}

		var spec map[string]any
		if err = json.Unmarshal([]byte(raw), &spec); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		// Оставляем только пути для данного клиента
		if paths, ok := spec["paths"].(map[string]any); ok {
			filtered := make(map[string]any, len(paths))
			for path, val := range paths {
				if strings.HasPrefix(path, prefix) {
					filtered[path] = val
				}
			}
			spec["paths"] = filtered
		}

		// Меняем title, чтобы в UI было понятно какой клиент открыт
		if info, ok := spec["info"].(map[string]any); ok {
			clientLabel := "Web"
			if clientType == "mobile" {
				clientLabel = "Mobile"
			}
			info["title"] = info["title"].(string) + " · " + clientLabel
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(spec)
	}
}
