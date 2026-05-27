package grpc

import (
	"context"
	"log/slog"

	pb "github.com/GrabIt-org/grabit-backend/gen/notification"
	"github.com/GrabIt-org/grabit-backend/services/notification/internal/repository/postgres"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type NotificationService interface {
	GetNotifications(ctx context.Context, userID uuid.UUID, onlyUnread bool, limit, offset int32) ([]*postgres.Notification, int64, error)
	MarkAsRead(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) error
	MarkAllAsRead(ctx context.Context, userID uuid.UUID) error
	GetUnreadCount(ctx context.Context, userID uuid.UUID) (int64, error)

	RegisterDeviceToken(ctx context.Context, userID uuid.UUID, token, platform string) error
	UnregisterDeviceToken(ctx context.Context, userID uuid.UUID, token string) error

	RegisterWebPushSubscription(ctx context.Context, userID uuid.UUID, endpoint, p256dh, auth string, userAgent *string) (*postgres.WebPushSubscription, error)
	UnregisterWebPushSubscription(ctx context.Context, userID uuid.UUID, subscriptionID uuid.UUID) error

	GetPreferences(ctx context.Context, userID uuid.UUID) (*postgres.NotificationPreferences, error)
	UpdatePreferences(ctx context.Context, userID uuid.UUID, emailEnabled, mobilePushEnabled, browserPushEnabled, inboxEnabled *bool) (*postgres.NotificationPreferences, error)
}

type VAPIDKeyProvider interface {
	PublicKey() string
}

type Handler struct {
	pb.UnimplementedNotificationServiceServer
	log   *slog.Logger
	svc   NotificationService
	vapid VAPIDKeyProvider
}

func NewHandler(log *slog.Logger, svc NotificationService, vapid VAPIDKeyProvider) *Handler {
	return &Handler{log: log, svc: svc, vapid: vapid}
}

func (h *Handler) GetNotifications(ctx context.Context, req *pb.GetNotificationsRequest) (*pb.GetNotificationsResponse, error) {
	callerID, ok := callerIDFromCtx(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing caller id")
	}

	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	page := req.Page
	if page <= 0 {
		page = 1
	}

	onlyUnread := req.Filter != nil && *req.Filter == "unread"
	offset := (page - 1) * pageSize

	items, total, err := h.svc.GetNotifications(ctx, callerID, onlyUnread, pageSize, offset)
	if err != nil {
		h.log.Error("GetNotifications failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	pbItems := make([]*pb.NotificationItem, 0, len(items))
	for _, n := range items {
		pbItems = append(pbItems, toProtoNotification(n))
	}
	return &pb.GetNotificationsResponse{Items: pbItems, Total: total}, nil
}

func (h *Handler) MarkAsRead(ctx context.Context, req *pb.MarkAsReadRequest) (*emptypb.Empty, error) {
	callerID, ok := callerIDFromCtx(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing caller id")
	}

	ids := make([]uuid.UUID, 0, len(req.NotificationIds))
	for _, raw := range req.NotificationIds {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid notification_id: %s", raw)
		}
		ids = append(ids, id)
	}

	if err := h.svc.MarkAsRead(ctx, callerID, ids); err != nil {
		h.log.Error("MarkAsRead failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) MarkAllAsRead(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	callerID, ok := callerIDFromCtx(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing caller id")
	}

	if err := h.svc.MarkAllAsRead(ctx, callerID); err != nil {
		h.log.Error("MarkAllAsRead failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) GetUnreadCount(ctx context.Context, _ *emptypb.Empty) (*pb.GetUnreadCountResponse, error) {
	callerID, ok := callerIDFromCtx(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing caller id")
	}

	count, err := h.svc.GetUnreadCount(ctx, callerID)
	if err != nil {
		h.log.Error("GetUnreadCount failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return &pb.GetUnreadCountResponse{Count: count}, nil
}

func (h *Handler) RegisterDeviceToken(ctx context.Context, req *pb.RegisterDeviceTokenRequest) (*emptypb.Empty, error) {
	callerID, ok := callerIDFromCtx(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing caller id")
	}

	if err := h.svc.RegisterDeviceToken(ctx, callerID, req.Token, req.Platform); err != nil {
		h.log.Error("RegisterDeviceToken failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) UnregisterDeviceToken(ctx context.Context, req *pb.UnregisterDeviceTokenRequest) (*emptypb.Empty, error) {
	callerID, ok := callerIDFromCtx(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing caller id")
	}

	if err := h.svc.UnregisterDeviceToken(ctx, callerID, req.Token); err != nil {
		h.log.Error("UnregisterDeviceToken failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) RegisterWebPushSubscription(ctx context.Context, req *pb.RegisterWebPushSubscriptionRequest) (*pb.RegisterWebPushSubscriptionResponse, error) {
	callerID, ok := callerIDFromCtx(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing caller id")
	}

	sub, err := h.svc.RegisterWebPushSubscription(ctx, callerID, req.Endpoint, req.P256Dh, req.Auth, req.UserAgent)
	if err != nil {
		h.log.Error("RegisterWebPushSubscription failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return &pb.RegisterWebPushSubscriptionResponse{SubscriptionId: sub.ID.String()}, nil
}

func (h *Handler) UnregisterWebPushSubscription(ctx context.Context, req *pb.UnregisterWebPushSubscriptionRequest) (*emptypb.Empty, error) {
	callerID, ok := callerIDFromCtx(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing caller id")
	}

	subID, err := uuid.Parse(req.SubscriptionId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid subscription_id")
	}

	if err := h.svc.UnregisterWebPushSubscription(ctx, callerID, subID); err != nil {
		h.log.Error("UnregisterWebPushSubscription failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) GetVapidPublicKey(_ context.Context, _ *emptypb.Empty) (*pb.GetVapidPublicKeyResponse, error) {
	return &pb.GetVapidPublicKeyResponse{PublicKey: h.vapid.PublicKey()}, nil
}

func (h *Handler) GetPreferences(ctx context.Context, _ *emptypb.Empty) (*pb.NotificationPreferences, error) {
	callerID, ok := callerIDFromCtx(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing caller id")
	}

	prefs, err := h.svc.GetPreferences(ctx, callerID)
	if err != nil {
		h.log.Error("GetPreferences failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return toProtoPreferences(prefs), nil
}

func (h *Handler) UpdatePreferences(ctx context.Context, req *pb.UpdatePreferencesRequest) (*pb.NotificationPreferences, error) {
	callerID, ok := callerIDFromCtx(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing caller id")
	}

	prefs, err := h.svc.UpdatePreferences(ctx, callerID, req.EmailEnabled, req.MobilePushEnabled, req.BrowserPushEnabled, req.InboxEnabled)
	if err != nil {
		h.log.Error("UpdatePreferences failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return toProtoPreferences(prefs), nil
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func toProtoNotification(n *postgres.Notification) *pb.NotificationItem {
	item := &pb.NotificationItem{
		NotificationId: n.ID.String(),
		EventType:      n.EventType,
		Title:          n.Title,
		Body:           n.Body,
		Data:           n.Data,
		IsRead:         n.IsRead,
		CreatedAt:      timestamppb.New(n.CreatedAt),
	}
	if n.ReadAt != nil {
		item.ReadAt = timestamppb.New(*n.ReadAt)
	}
	return item
}

func toProtoPreferences(p *postgres.NotificationPreferences) *pb.NotificationPreferences {
	return &pb.NotificationPreferences{
		EmailEnabled:       p.EmailEnabled,
		MobilePushEnabled:  p.MobilePushEnabled,
		BrowserPushEnabled: p.BrowserPushEnabled,
		InboxEnabled:       p.InboxEnabled,
	}
}

// Compile-time check.
var _ pb.NotificationServiceServer = (*Handler)(nil)
