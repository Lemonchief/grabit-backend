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

// publicMethods — методы без авторизации.
var publicMethods = map[string]bool{}

func AuthInterceptor(jwks keyfunc.Keyfunc) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if publicMethods[info.FullMethod] {
			return handler(ctx, req)
		}
		ctx, err := authenticate(ctx, jwks)
		if err != nil {
			return nil, err
		}
		return handler(ctx, req)
	}
}

func AuthStreamInterceptor(jwks keyfunc.Keyfunc) grpc.StreamServerInterceptor {
	return func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		ctx, err := authenticate(stream.Context(), jwks)
		if err != nil {
			return err
		}
		return handler(srv, &wrappedStream{stream, ctx})
	}
}

func authenticate(ctx context.Context, jwks keyfunc.Keyfunc) (context.Context, error) {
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
	if _, ok = claims["sub"].(string); !ok {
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

	return context.WithValue(ctx, ContextKeyCallerID, callerID), nil
}

func callerIDFromCtx(ctx context.Context) (uuid.UUID, bool) {
	v, ok := ctx.Value(ContextKeyCallerID).(uuid.UUID)
	return v, ok && v != uuid.Nil
}

type wrappedStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (w *wrappedStream) Context() context.Context { return w.ctx }
