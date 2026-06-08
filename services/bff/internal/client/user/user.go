package user

import (
	"context"
	"fmt"

	pb "github.com/GrabIt-org/grabit-backend/gen/user"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/emptypb"
)

// Client — gRPC-клиент User Service для использования в BFF.
// При каждом вызове пробрасывает access_token в gRPC-метаданных,
// чтобы User Service мог провалидировать JWT самостоятельно.
type Client struct {
	conn   *grpc.ClientConn
	client pb.UserServiceClient
}

func New(addr string) (*Client, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("grpc.NewClient %s: %w", addr, err)
	}
	return &Client{conn: conn, client: pb.NewUserServiceClient(conn)}, nil
}

func (c *Client) Close() error {
	return c.conn.Close()
}

// CreateUser вызывается после SSO login. Возвращает внутренний user_id и profile_complete.
func (c *Client) CreateUser(ctx context.Context, accessToken string) (userID string, profileComplete bool, err error) {
	ctx = withToken(ctx, accessToken)
	resp, err := c.client.CreateUser(ctx, &emptypb.Empty{})
	if err != nil {
		return "", false, fmt.Errorf("UserService.CreateUser: %w", err)
	}
	return resp.UserId, resp.ProfileComplete, nil
}

// CompleteProfile заполняет профиль впервые.
func (c *Client) CompleteProfile(ctx context.Context, accessToken string, req *pb.CompleteProfileRequest) (*pb.UserResponse, error) {
	ctx = withToken(ctx, accessToken)
	resp, err := c.client.CompleteProfile(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("UserService.CompleteProfile: %w", err)
	}
	return resp, nil
}

// UpdateProfile обновляет профиль.
func (c *Client) UpdateProfile(ctx context.Context, accessToken string, req *pb.UpdateProfileRequest) (*pb.UserResponse, error) {
	ctx = withToken(ctx, accessToken)
	resp, err := c.client.UpdateProfile(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("UserService.UpdateProfile: %w", err)
	}
	return resp, nil
}

// GetMe возвращает полный профиль текущего пользователя.
func (c *Client) GetMe(ctx context.Context, accessToken string) (*pb.UserResponse, error) {
	ctx = withToken(ctx, accessToken)
	resp, err := c.client.GetMe(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, fmt.Errorf("UserService.GetMe: %w", err)
	}
	return resp, nil
}

// GetUserProfile возвращает публичный профиль по username (без авторизации).
func (c *Client) GetUserProfile(ctx context.Context, username string) (*pb.PublicUserResponse, error) {
	resp, err := c.client.GetUserProfile(ctx, &pb.GetUserProfileRequest{Username: username})
	if err != nil {
		return nil, fmt.Errorf("UserService.GetUserProfile: %w", err)
	}
	return resp, nil
}

// UploadAvatar загружает аватар.
func (c *Client) UploadAvatar(ctx context.Context, accessToken string, data []byte) (string, error) {
	ctx = withToken(ctx, accessToken)
	resp, err := c.client.UploadAvatar(ctx, &pb.UploadAvatarRequest{
		Data: data,
	})
	if err != nil {
		return "", fmt.Errorf("UserService.UploadAvatar: %w", err)
	}
	return resp.AvatarUrl, nil
}

// RemoveAvatar удаляет аватар.
func (c *Client) RemoveAvatar(ctx context.Context, accessToken string) error {
	ctx = withToken(ctx, accessToken)
	_, err := c.client.RemoveAvatar(ctx, &emptypb.Empty{})
	if err != nil {
		return fmt.Errorf("UserService.RemoveAvatar: %w", err)
	}
	return nil
}

// DeleteUser мягко удаляет аккаунт.
func (c *Client) DeleteUser(ctx context.Context, accessToken string) error {
	ctx = withToken(ctx, accessToken)
	_, err := c.client.DeleteUser(ctx, &emptypb.Empty{})
	if err != nil {
		return fmt.Errorf("UserService.DeleteUser: %w", err)
	}
	return nil
}

// UpdateLanguage обновляет язык интерфейса пользователя.
func (c *Client) UpdateLanguage(ctx context.Context, accessToken, language string) (*pb.UserResponse, error) {
	ctx = withToken(ctx, accessToken)
	resp, err := c.client.UpdateLanguage(ctx, &pb.UpdateLanguageRequest{Language: language})
	if err != nil {
		return nil, fmt.Errorf("UserService.UpdateLanguage: %w", err)
	}
	return resp, nil
}

// GetUserProfileByID возвращает публичный профиль по внутреннему user_id (без авторизации).
func (c *Client) GetUserProfileByID(ctx context.Context, userID string) (*pb.PublicUserResponse, error) {
	resp, err := c.client.GetUserProfileByID(ctx, &pb.GetUserProfileByIDRequest{UserId: userID})
	if err != nil {
		return nil, fmt.Errorf("UserService.GetUserProfileByID: %w", err)
	}
	return resp, nil
}

// CheckUsername проверяет доступность username (без авторизации).
func (c *Client) CheckUsername(ctx context.Context, username string) (bool, error) {
	resp, err := c.client.CheckUsername(ctx, &pb.CheckUsernameRequest{Username: username})
	if err != nil {
		return false, fmt.Errorf("UserService.CheckUsername: %w", err)
	}
	return resp.Available, nil
}

// ActivateSubscription активирует premium-подписку пользователя.
func (c *Client) ActivateSubscription(ctx context.Context, accessToken, plan string) (*pb.SubscriptionResponse, error) {
	ctx = withToken(ctx, accessToken)
	resp, err := c.client.ActivateSubscription(ctx, &pb.ActivateSubscriptionRequest{Plan: plan})
	if err != nil {
		return nil, fmt.Errorf("UserService.ActivateSubscription: %w", err)
	}
	return resp, nil
}

// withToken добавляет Bearer токен в gRPC-метаданные запроса.
func withToken(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
}
