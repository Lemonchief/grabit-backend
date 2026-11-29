package chat

import (
	"context"
	"fmt"

	pb "github.com/GrabIt-org/grabit-backend/gen/chat"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/emptypb"
)

// Client — gRPC-клиент Chat Service для использования в BFF.
type Client struct {
	conn   *grpc.ClientConn
	client pb.ChatServiceClient
}

func New(addr string) (*Client, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("grpc.NewClient %s: %w", addr, err)
	}
	return &Client{conn: conn, client: pb.NewChatServiceClient(conn)}, nil
}

func (c *Client) Close() error { return c.conn.Close() }

// ─── Conversations ────────────────────────────────────────────────────────────

func (c *Client) GetOrCreateConversation(ctx context.Context, token string, req *pb.GetOrCreateConversationRequest) (*pb.ConversationResponse, error) {
	resp, err := c.client.GetOrCreateConversation(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("ChatService.GetOrCreateConversation: %w", err)
	}
	return resp, nil
}

func (c *Client) AttachBooking(ctx context.Context, token string, req *pb.AttachBookingRequest) (*pb.ConversationResponse, error) {
	resp, err := c.client.AttachBooking(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("ChatService.AttachBooking: %w", err)
	}
	return resp, nil
}

func (c *Client) GetConversations(ctx context.Context, token string, req *pb.GetConversationsRequest) (*pb.GetConversationsResponse, error) {
	resp, err := c.client.GetConversations(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("ChatService.GetConversations: %w", err)
	}
	return resp, nil
}

func (c *Client) GetUnreadCount(ctx context.Context, token string) (*pb.GetUnreadCountResponse, error) {
	resp, err := c.client.GetUnreadCount(withToken(ctx, token), &emptypb.Empty{})
	if err != nil {
		return nil, fmt.Errorf("ChatService.GetUnreadCount: %w", err)
	}
	return resp, nil
}

// ─── Messages ─────────────────────────────────────────────────────────────────

func (c *Client) GetMessages(ctx context.Context, token string, req *pb.GetMessagesRequest) (*pb.GetMessagesResponse, error) {
	resp, err := c.client.GetMessages(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("ChatService.GetMessages: %w", err)
	}
	return resp, nil
}

func (c *Client) SendMessage(ctx context.Context, token string, req *pb.SendMessageRequest) (*pb.MessageResponse, error) {
	resp, err := c.client.SendMessage(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("ChatService.SendMessage: %w", err)
	}
	return resp, nil
}

// StreamMessages открывает gRPC server-side stream. Caller закрывает через возвращённый cancel.
func (c *Client) StreamMessages(ctx context.Context, token string, req *pb.StreamMessagesRequest) (pb.ChatService_StreamMessagesClient, error) {
	stream, err := c.client.StreamMessages(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("ChatService.StreamMessages: %w", err)
	}
	return stream, nil
}

func (c *Client) MarkRead(ctx context.Context, token string, req *pb.MarkReadRequest) (*pb.MarkReadResponse, error) {
	resp, err := c.client.MarkRead(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("ChatService.MarkRead: %w", err)
	}
	return resp, nil
}

func (c *Client) DeleteMessage(ctx context.Context, token string, req *pb.DeleteMessageRequest) error {
	_, err := c.client.DeleteMessage(withToken(ctx, token), req)
	if err != nil {
		return fmt.Errorf("ChatService.DeleteMessage: %w", err)
	}
	return nil
}

func (c *Client) EditMessage(ctx context.Context, token string, req *pb.EditMessageRequest) (*pb.MessageResponse, error) {
	resp, err := c.client.EditMessage(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("ChatService.EditMessage: %w", err)
	}
	return resp, nil
}

func (c *Client) NotifyTyping(ctx context.Context, token string, req *pb.NotifyTypingRequest) error {
	_, err := c.client.NotifyTyping(withToken(ctx, token), req)
	return err
}

// ─── Block / Mute ─────────────────────────────────────────────────────────────

func (c *Client) BlockUser(ctx context.Context, token string, req *pb.BlockUserRequest) error {
	_, err := c.client.BlockUser(withToken(ctx, token), req)
	return err
}

func (c *Client) UnblockUser(ctx context.Context, token string, req *pb.UnblockUserRequest) error {
	_, err := c.client.UnblockUser(withToken(ctx, token), req)
	return err
}

func (c *Client) GetBlockedUsers(ctx context.Context, token string) (*pb.GetBlockedUsersResponse, error) {
	return c.client.GetBlockedUsers(withToken(ctx, token), &emptypb.Empty{})
}

func (c *Client) MuteConversation(ctx context.Context, token string, req *pb.MuteConversationRequest) error {
	_, err := c.client.MuteConversation(withToken(ctx, token), req)
	return err
}

func (c *Client) UnmuteConversation(ctx context.Context, token string, req *pb.UnmuteConversationRequest) error {
	_, err := c.client.UnmuteConversation(withToken(ctx, token), req)
	return err
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func withToken(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
}
