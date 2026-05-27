package notification

import (
	"context"
	"fmt"

	pb "github.com/GrabIt-org/grabit-backend/gen/notification"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/emptypb"
)

// Client — gRPC-клиент Notification Service для использования в BFF.
type Client struct {
	conn   *grpc.ClientConn
	client pb.NotificationServiceClient
}

func New(addr string) (*Client, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("grpc.NewClient %s: %w", addr, err)
	}
	return &Client{conn: conn, client: pb.NewNotificationServiceClient(conn)}, nil
}

func (c *Client) Close() error {
	return c.conn.Close()
}

// ─── Public (no auth) ────────────────────────────────────────────────────────

func (c *Client) GetVapidPublicKey(ctx context.Context) (*pb.GetVapidPublicKeyResponse, error) {
	resp, err := c.client.GetVapidPublicKey(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, fmt.Errorf("NotificationService.GetVapidPublicKey: %w", err)
	}
	return resp, nil
}

// ─── Protected (requires access_token) ───────────────────────────────────────

func (c *Client) GetNotifications(ctx context.Context, token string, req *pb.GetNotificationsRequest) (*pb.GetNotificationsResponse, error) {
	resp, err := c.client.GetNotifications(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("NotificationService.GetNotifications: %w", err)
	}
	return resp, nil
}

func (c *Client) MarkAsRead(ctx context.Context, token string, req *pb.MarkAsReadRequest) error {
	_, err := c.client.MarkAsRead(withToken(ctx, token), req)
	if err != nil {
		return fmt.Errorf("NotificationService.MarkAsRead: %w", err)
	}
	return nil
}

func (c *Client) MarkAllAsRead(ctx context.Context, token string) error {
	_, err := c.client.MarkAllAsRead(withToken(ctx, token), &emptypb.Empty{})
	if err != nil {
		return fmt.Errorf("NotificationService.MarkAllAsRead: %w", err)
	}
	return nil
}

func (c *Client) GetUnreadCount(ctx context.Context, token string) (*pb.GetUnreadCountResponse, error) {
	resp, err := c.client.GetUnreadCount(withToken(ctx, token), &emptypb.Empty{})
	if err != nil {
		return nil, fmt.Errorf("NotificationService.GetUnreadCount: %w", err)
	}
	return resp, nil
}

func (c *Client) RegisterDeviceToken(ctx context.Context, token string, req *pb.RegisterDeviceTokenRequest) error {
	_, err := c.client.RegisterDeviceToken(withToken(ctx, token), req)
	if err != nil {
		return fmt.Errorf("NotificationService.RegisterDeviceToken: %w", err)
	}
	return nil
}

func (c *Client) UnregisterDeviceToken(ctx context.Context, token string, req *pb.UnregisterDeviceTokenRequest) error {
	_, err := c.client.UnregisterDeviceToken(withToken(ctx, token), req)
	if err != nil {
		return fmt.Errorf("NotificationService.UnregisterDeviceToken: %w", err)
	}
	return nil
}

func (c *Client) RegisterWebPushSubscription(ctx context.Context, token string, req *pb.RegisterWebPushSubscriptionRequest) (*pb.RegisterWebPushSubscriptionResponse, error) {
	resp, err := c.client.RegisterWebPushSubscription(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("NotificationService.RegisterWebPushSubscription: %w", err)
	}
	return resp, nil
}

func (c *Client) UnregisterWebPushSubscription(ctx context.Context, token string, req *pb.UnregisterWebPushSubscriptionRequest) error {
	_, err := c.client.UnregisterWebPushSubscription(withToken(ctx, token), req)
	if err != nil {
		return fmt.Errorf("NotificationService.UnregisterWebPushSubscription: %w", err)
	}
	return nil
}

func (c *Client) GetPreferences(ctx context.Context, token string) (*pb.NotificationPreferences, error) {
	resp, err := c.client.GetPreferences(withToken(ctx, token), &emptypb.Empty{})
	if err != nil {
		return nil, fmt.Errorf("NotificationService.GetPreferences: %w", err)
	}
	return resp, nil
}

func (c *Client) UpdatePreferences(ctx context.Context, token string, req *pb.UpdatePreferencesRequest) (*pb.NotificationPreferences, error) {
	resp, err := c.client.UpdatePreferences(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("NotificationService.UpdatePreferences: %w", err)
	}
	return resp, nil
}

// withToken добавляет Bearer токен в gRPC-метаданные.
func withToken(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
}
