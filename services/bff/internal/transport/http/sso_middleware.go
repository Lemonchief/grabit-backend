package http

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/GrabIt-org/grabit-backend/services/bff/internal/service"
	"google.golang.org/grpc/metadata"
)

type sessionIDKeyType struct{}
type internalUserIDKeyType struct{}

var sessionIDKey = sessionIDKeyType{}
var internalUserIDKey = internalUserIDKeyType{}

// InternalUserIDFromCtx возвращает internal user_id из контекста (устанавливается SSO middleware).
func InternalUserIDFromCtx(ctx context.Context) string {
	v, _ := ctx.Value(internalUserIDKey).(string)
	return v
}

type SSOMiddleware struct {
	log *slog.Logger
	svc SSOService
}

func NewSSOMiddleware(log *slog.Logger, svc *service.SSOService) *SSOMiddleware {
	return &SSOMiddleware{log: log, svc: svc}
}

func (m *SSOMiddleware) VerifySession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sessionID string
		clientType := m.detectClient(r.URL.Path)

		if clientType == "web" {
			cookie, err := r.Cookie("session_id")
			if err != nil {
				m.log.Warn("session verification failed: no cookie found", "error", err)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			sessionID = cookie.Value
		} else {
			authHeader := r.Header.Get("Authorization")
			sessionID = strings.TrimPrefix(authHeader, "Bearer ")
		}

		if sessionID == "" || sessionID == r.Header.Get("Authorization") {
			m.log.Warn("session verification failed: empty session id", "client", clientType)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		sessionData, err := m.svc.GetValidSession(r.Context(), sessionID, clientType)
		if err != nil {
			m.log.Warn("session verification failed: token error", "error", err)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		// Кладём session_id в контекст — нужен DeleteUser для отзыва сессии.
		// Нельзя читать из хедера/куки позже: хедер будет перезаписан access token-ом.
		ctx := context.WithValue(r.Context(), sessionIDKey, sessionID)
		if sessionData.UserID != "" {
			// x-internal-user-id: в gRPC-метаданных для всех downstream вызовов.
			ctx = metadata.AppendToOutgoingContext(ctx, "x-internal-user-id", sessionData.UserID)
			// Также как context.Value для HTTP хендлеров (например, обогащение ответов).
			ctx = context.WithValue(ctx, internalUserIDKey, sessionData.UserID)
		}
		r.Header.Set("Authorization", "Bearer "+sessionData.Token.AccessToken)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (m *SSOMiddleware) detectClient(path string) string {
	if strings.Contains(path, "/mobile/") {
		return "mobile"
	}
	return "web"
}
