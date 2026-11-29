package grpc

import (
	"context"
	"log/slog"

	pb "github.com/GrabIt-org/grabit-backend/gen/chat"
	"github.com/GrabIt-org/grabit-backend/services/chat/internal/service"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Handler struct {
	pb.UnimplementedChatServiceServer
	log *slog.Logger
	svc *service.Service
}

func NewHandler(log *slog.Logger, svc *service.Service) *Handler {
	return &Handler{log: log, svc: svc}
}

func (h *Handler) callerID(ctx context.Context) (uuid.UUID, error) {
	id, ok := callerIDFromCtx(ctx)
	if !ok {
		return uuid.Nil, status.Error(codes.Unauthenticated, "missing caller id")
	}
	return id, nil
}

// ── Conversations ─────────────────────────────────────────────────────────────

func (h *Handler) GetOrCreateConversation(ctx context.Context, req *pb.GetOrCreateConversationRequest) (*pb.ConversationResponse, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	ownerID, err := uuid.Parse(req.OwnerId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid owner_id")
	}

	conv, err := h.svc.GetOrCreateConversation(ctx, callerID, listingID, ownerID, req.ListingTitle)
	if err != nil {
		return nil, err
	}
	return service.ConvToProto(conv), nil
}

func (h *Handler) AttachBooking(ctx context.Context, req *pb.AttachBookingRequest) (*pb.ConversationResponse, error) {
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	renterID, err := uuid.Parse(req.RenterId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid renter_id")
	}
	ownerID, err := uuid.Parse(req.OwnerId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid owner_id")
	}
	bookingID, err := uuid.Parse(req.BookingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid booking_id")
	}

	conv, err := h.svc.AttachBooking(ctx, listingID, renterID, ownerID, bookingID, req.ListingTitle)
	if err != nil {
		return nil, err
	}
	return service.ConvToProto(conv), nil
}

func (h *Handler) GetConversations(ctx context.Context, req *pb.GetConversationsRequest) (*pb.GetConversationsResponse, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}

	var listingID *uuid.UUID
	if req.ListingId != nil && *req.ListingId != "" {
		id, err := uuid.Parse(*req.ListingId)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
		}
		listingID = &id
	}

	convs, hasMore, err := h.svc.GetConversations(ctx, callerID, listingID, req.Page, req.PageSize)
	if err != nil {
		return nil, err
	}

	items := make([]*pb.ConversationResponse, 0, len(convs))
	for _, c := range convs {
		items = append(items, service.ConvToProto(c))
	}
	return &pb.GetConversationsResponse{Items: items, HasMore: hasMore}, nil
}

func (h *Handler) GetUnreadCount(ctx context.Context, _ *emptypb.Empty) (*pb.GetUnreadCountResponse, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	count, err := h.svc.GetUnreadCount(ctx, callerID)
	if err != nil {
		return nil, err
	}
	return &pb.GetUnreadCountResponse{Count: count}, nil
}

// ── Messages ──────────────────────────────────────────────────────────────────

func (h *Handler) GetMessages(ctx context.Context, req *pb.GetMessagesRequest) (*pb.GetMessagesResponse, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	convID, err := uuid.Parse(req.ConversationId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid conversation_id")
	}

	var beforeID, afterID *uuid.UUID
	if req.BeforeMessageId != nil && *req.BeforeMessageId != "" {
		id, _ := uuid.Parse(*req.BeforeMessageId)
		beforeID = &id
	}
	if req.AfterMessageId != nil && *req.AfterMessageId != "" {
		id, _ := uuid.Parse(*req.AfterMessageId)
		afterID = &id
	}

	msgs, hasMore, err := h.svc.GetMessages(ctx, callerID, convID, req.Limit, beforeID, afterID)
	if err != nil {
		return nil, err
	}

	items := make([]*pb.MessageResponse, 0, len(msgs))
	for _, m := range msgs {
		items = append(items, service.MsgToProto(m))
	}
	return &pb.GetMessagesResponse{Items: items, HasMore: hasMore}, nil
}

func (h *Handler) SendMessage(ctx context.Context, req *pb.SendMessageRequest) (*pb.MessageResponse, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	convID, err := uuid.Parse(req.ConversationId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid conversation_id")
	}
	msg, err := h.svc.SendMessage(ctx, callerID, convID, req.Content)
	if err != nil {
		return nil, err
	}
	return service.MsgToProto(msg), nil
}

func (h *Handler) StreamMessages(req *pb.StreamMessagesRequest, stream pb.ChatService_StreamMessagesServer) error {
	callerID, err := h.callerID(stream.Context())
	if err != nil {
		return err
	}
	convID, err := uuid.Parse(req.ConversationId)
	if err != nil {
		return status.Error(codes.InvalidArgument, "invalid conversation_id")
	}

	eventCh, cancel, err := h.svc.Subscribe(stream.Context(), callerID, convID)
	if err != nil {
		return err
	}
	defer cancel()

	for {
		select {
		case event, ok := <-eventCh:
			if !ok {
				return nil
			}
			if err := stream.Send(event); err != nil {
				return err
			}
		case <-stream.Context().Done():
			return nil
		}
	}
}

func (h *Handler) MarkRead(ctx context.Context, req *pb.MarkReadRequest) (*pb.MarkReadResponse, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	convID, err := uuid.Parse(req.ConversationId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid conversation_id")
	}
	lastID, err := uuid.Parse(req.LastMessageId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid last_message_id")
	}
	newCount, err := h.svc.MarkRead(ctx, callerID, convID, lastID)
	if err != nil {
		return nil, err
	}
	return &pb.MarkReadResponse{NewUnreadCount: newCount}, nil
}

func (h *Handler) DeleteMessage(ctx context.Context, req *pb.DeleteMessageRequest) (*emptypb.Empty, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	convID, _ := uuid.Parse(req.ConversationId)
	msgID, err := uuid.Parse(req.MessageId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid message_id")
	}
	if err = h.svc.DeleteMessage(ctx, callerID, convID, msgID); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) EditMessage(ctx context.Context, req *pb.EditMessageRequest) (*pb.MessageResponse, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	convID, _ := uuid.Parse(req.ConversationId)
	msgID, err := uuid.Parse(req.MessageId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid message_id")
	}
	msg, err := h.svc.EditMessage(ctx, callerID, convID, msgID, req.Content)
	if err != nil {
		return nil, err
	}
	return service.MsgToProto(msg), nil
}

func (h *Handler) NotifyTyping(ctx context.Context, req *pb.NotifyTypingRequest) (*emptypb.Empty, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	convID, err := uuid.Parse(req.ConversationId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid conversation_id")
	}
	if err = h.svc.NotifyTyping(ctx, callerID, convID); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// ── Block / Mute ──────────────────────────────────────────────────────────────

func (h *Handler) BlockUser(ctx context.Context, req *pb.BlockUserRequest) (*emptypb.Empty, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	targetID, err := uuid.Parse(req.UserId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}
	if err = h.svc.BlockUser(ctx, callerID, targetID); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) UnblockUser(ctx context.Context, req *pb.UnblockUserRequest) (*emptypb.Empty, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	targetID, err := uuid.Parse(req.UserId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}
	if err = h.svc.UnblockUser(ctx, callerID, targetID); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) GetBlockedUsers(ctx context.Context, _ *emptypb.Empty) (*pb.GetBlockedUsersResponse, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := h.svc.GetBlockedUsers(ctx, callerID)
	if err != nil {
		return nil, err
	}
	strs := make([]string, len(ids))
	for i, id := range ids {
		strs[i] = id.String()
	}
	return &pb.GetBlockedUsersResponse{UserIds: strs}, nil
}

func (h *Handler) MuteConversation(ctx context.Context, req *pb.MuteConversationRequest) (*emptypb.Empty, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	convID, err := uuid.Parse(req.ConversationId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid conversation_id")
	}
	if err = h.svc.MuteConversation(ctx, callerID, convID, true); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) UnmuteConversation(ctx context.Context, req *pb.UnmuteConversationRequest) (*emptypb.Empty, error) {
	callerID, err := h.callerID(ctx)
	if err != nil {
		return nil, err
	}
	convID, err := uuid.Parse(req.ConversationId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid conversation_id")
	}
	if err = h.svc.MuteConversation(ctx, callerID, convID, false); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
