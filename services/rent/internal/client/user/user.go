package user

import (
	"context"
	"fmt"

	pb "github.com/GrabIt-org/grabit-backend/gen/user"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Client — gRPC-клиент User Service.
// GetUserProfileByID — публичный метод, JWT не нужен.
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

// GetUserProfileByID возвращает публичный профиль по internal UUID.
func (c *Client) GetUserProfileByID(ctx context.Context, userID string) (*pb.PublicUserResponse, error) {
	resp, err := c.client.GetUserProfileByID(ctx, &pb.GetUserProfileByIDRequest{UserId: userID})
	if err != nil {
		return nil, fmt.Errorf("UserService.GetUserProfileByID: %w", err)
	}
	return resp, nil
}

// GetUserPhone возвращает номер телефона пользователя по internal UUID.
func (c *Client) GetUserPhone(ctx context.Context, userID string) (string, error) {
	resp, err := c.client.GetUserPhone(ctx, &pb.GetUserPhoneRequest{Id: userID})
	if err != nil {
		return "", fmt.Errorf("UserService.GetUserPhone: %w", err)
	}
	return resp.Phone, nil
}
