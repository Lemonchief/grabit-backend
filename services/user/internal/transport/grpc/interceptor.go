package grpc

import (
	"context"
	"strings"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type contextKey string

const (
	ContextKeyKeycloakID contextKey = "keycloak_id"
	ContextKeyEmail      contextKey = "email"
	ContextKeyLocale     contextKey = "locale"
)

// publicMethods — методы, не требующие авторизации.
var publicMethods = map[string]bool{
	"/user.v1.UserService/GetUserProfile":     true,
	"/user.v1.UserService/CheckUsername":      true,
	"/user.v1.UserService/GetUserProfileByID": true,
	"/user.v1.UserService/GetContactByUserID": true,
	// Admin методы — авторизация проверяется в BFF (роль grabit-admin в JWT).
	"/user.v1.UserService/AdminListUsers":     true,
	"/user.v1.UserService/AdminGetUserRecord": true,
	"/user.v1.UserService/AdminBlockUser":     true,
	"/user.v1.UserService/AdminUnblockUser":   true,
	"/user.v1.UserService/AdminGetUserStats":  true,
	"/user.v1.UserService/AdminSetPremium":    true,
	// Internal: вызывается Rent Service без JWT.
	"/user.v1.UserService/GetUserPhone": true,
}

// AuthInterceptor валидирует JWT через JWKS Keycloak для защищённых методов.
// Кладёт keycloak_id и email в контекст запроса.
func AuthInterceptor(jwks keyfunc.Keyfunc) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if publicMethods[info.FullMethod] {
			return handler(ctx, req)
		}

		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			return nil, status.Error(codes.Unauthenticated, "missing metadata")
		}

		values := md.Get("authorization")
		if len(values) == 0 {
			return nil, status.Error(codes.Unauthenticated, "missing authorization token")
		}

		tokenStr := strings.TrimPrefix(values[0], "Bearer ")
		if tokenStr == values[0] { // "Bearer " не было
			return nil, status.Error(codes.Unauthenticated, "invalid authorization format")
		}

		token, err := jwt.Parse(tokenStr, jwks.Keyfunc)
		if err != nil || !token.Valid {
			return nil, status.Error(codes.Unauthenticated, "invalid or expired token")
		}

		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			return nil, status.Error(codes.Unauthenticated, "invalid token claims")
		}

		keycloakID, ok := claims["sub"].(string)
		if !ok || keycloakID == "" {
			return nil, status.Error(codes.Unauthenticated, "missing sub claim")
		}

		email, _ := claims["email"].(string)
		locale, _ := claims["locale"].(string)

		ctx = context.WithValue(ctx, ContextKeyKeycloakID, keycloakID)
		ctx = context.WithValue(ctx, ContextKeyEmail, email)
		ctx = context.WithValue(ctx, ContextKeyLocale, locale)

		return handler(ctx, req)
	}
}

// keycloakIDFromCtx извлекает keycloak_id из контекста (установлен интерцептором).
func keycloakIDFromCtx(ctx context.Context) (string, bool) {
	v, ok := ctx.Value(ContextKeyKeycloakID).(string)
	return v, ok && v != ""
}

// emailFromCtx извлекает email из контекста.
func emailFromCtx(ctx context.Context) string {
	v, _ := ctx.Value(ContextKeyEmail).(string)
	return v
}

// localeFromCtx извлекает нормализованный язык из контекста ("en" или "ru").
func localeFromCtx(ctx context.Context) string {
	v, _ := ctx.Value(ContextKeyLocale).(string)
	return normalizeLocale(v)
}

func normalizeLocale(raw string) string {
	if len(raw) >= 2 && (raw[:2] == "en" || raw[:2] == "EN") {
		return "en"
	}
	return "ru"
}
