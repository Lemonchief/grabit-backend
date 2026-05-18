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

const ContextKeyKeycloakID contextKey = "keycloak_id"

// publicMethods — методы, не требующие авторизации.
var publicMethods = map[string]bool{
	"/rent.v1.RentService/GetCategories":     true,
	"/rent.v1.RentService/GetListing":        true,
	"/rent.v1.RentService/SearchListings":    true,
	"/rent.v1.RentService/GetAvailableSlots": true,
	"/rent.v1.RentService/GetListingReviews": true,
	"/rent.v1.RentService/GetUserReviews":    true,
}

// AuthInterceptor валидирует JWT для защищённых методов.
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
		if tokenStr == values[0] {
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

		ctx = context.WithValue(ctx, ContextKeyKeycloakID, keycloakID)
		return handler(ctx, req)
	}
}

func keycloakIDFromCtx(ctx context.Context) (string, bool) {
	v, ok := ctx.Value(ContextKeyKeycloakID).(string)
	return v, ok && v != ""
}
