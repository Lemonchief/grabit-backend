package grpc

import (
	"context"
	"strings"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type contextKey string

const ContextKeyCallerID contextKey = "caller_id"

// publicMethods — методы, не требующие авторизации.
var publicMethods = map[string]bool{
	"/rent.v1.RentService/GetCategories":      true,
	"/rent.v1.RentService/GetListing":         true,
	"/rent.v1.RentService/SearchListings":     true,
	"/rent.v1.RentService/GetAvailableSlots":  true,
	"/rent.v1.RentService/GetListingCalendar": true,
	"/rent.v1.RentService/GetListingReviews":  true,
	"/rent.v1.RentService/GetUserReviews":     true,
	// Admin методы — авторизация проверяется в BFF (роль grabit-admin в JWT).
	"/rent.v1.RentService/AdminGetListing":               true,
	"/rent.v1.RentService/AdminListListings":             true,
	"/rent.v1.RentService/AdminGetBooking":               true,
	"/rent.v1.RentService/AdminListBookings":             true,
	"/rent.v1.RentService/AdminGetCategoriesWithCount":   true,
	"/rent.v1.RentService/AdminCreateCategory":           true,
	"/rent.v1.RentService/AdminUpdateCategory":           true,
	"/rent.v1.RentService/AdminMigrateAndDeleteCategory": true,
	"/rent.v1.RentService/AdminGetRentStats":             true,
	"/rent.v1.RentService/AdminDeleteListing":            true,
	"/rent.v1.RentService/AdminPauseUserListings":        true,
	"/rent.v1.RentService/AdminCancelUserBookings":       true,
	"/rent.v1.RentService/AdminListReviews":              true,
	"/rent.v1.RentService/AdminDeleteReview":             true,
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

		if _, ok := claims["sub"].(string); !ok {
			return nil, status.Error(codes.Unauthenticated, "missing sub claim")
		}

		vals := md.Get("x-internal-user-id")
		if len(vals) == 0 || vals[0] == "" {
			return nil, status.Error(codes.Unauthenticated, "missing internal user id")
		}
		callerID, err := uuid.Parse(vals[0])
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "invalid internal user id")
		}

		ctx = context.WithValue(ctx, ContextKeyCallerID, callerID)
		return handler(ctx, req)
	}
}

func callerIDFromCtx(ctx context.Context) (uuid.UUID, bool) {
	v, ok := ctx.Value(ContextKeyCallerID).(uuid.UUID)
	return v, ok && v != uuid.Nil
}
