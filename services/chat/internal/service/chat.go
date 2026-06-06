package service

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	pb "github.com/GrabIt-org/grabit-backend/gen/chat"
	"github.com/GrabIt-org/grabit-backend/services/chat/internal/client/rabbitmq"
	"github.com/GrabIt-org/grabit-backend/services/chat/internal/repository/postgres"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	rateLimitWindow  = time.Minute
	rateLimitMax     = 30
	editDeleteWindow = 5 * time.Minute
)

type Service struct {
	log       *slog.Logger
	repo      *postgres.Repository
	publisher *rabbitmq.Publisher

	subsMu sync.RWMutex
	subs   map[string][]chan *pb.MessageEvent // conv_id -> subscribers
}

func New(log *slog.Logger, repo *postgres.Repository, publisher *rabbitmq.Publisher) *Service {
	return &Service{
		log:       log,
		repo:      repo,
		publisher: publisher,
		subs:      make(map[string][]chan *pb.MessageEvent),
	}
}

// ── Conversations ─────────────────────────────────────────────────────────────

func (s *Service) GetOrCreateConversation(ctx context.Context, callerID uuid.UUID, listingID, ownerID uuid.UUID, listingTitle string) (*postgres.Conversation, error) {
	if callerID == ownerID {
		return nil, status.Error(codes.InvalidArgument, "cannot start conversation with your own listing")
	}
	conv, err := s.repo.GetOrCreateConversation(ctx, listingID, ownerID, callerID, listingTitle)
	if err != nil {
		return nil, fmt.Errorf("GetOrCreateConversation: %w", err)
	}
	if err = s.repo.EnrichConversationBlockMute(ctx, conv, callerID); err != nil {
		s.log.Warn("enrich conversation failed", "error", err)
	}
	return conv, nil
}

func (s *Service) AttachBooking(ctx context.Context, listingID, renterID, ownerID, bookingID uuid.UUID, listingTitle string) (*postgres.Conversation, error) {
	conv, err := s.repo.AttachBooking(ctx, listingID, renterID, ownerID, listingTitle, bookingID)
	if err != nil {
		return nil, fmt.Errorf("AttachBooking: %w", err)
	}
	return conv, nil
}

func (s *Service) GetConversations(ctx context.Context, callerID uuid.UUID, listingID *uuid.UUID, page, pageSize int32) ([]*postgres.Conversation, bool, error) {
	if pageSize <= 0 {
		pageSize = 20
	}
	if page <= 0 {
		page = 1
	}
	offset := int((page - 1) * pageSize)
	convs, err := s.repo.GetConversations(ctx, callerID, listingID, int(pageSize)+1, offset)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(convs) > int(pageSize)
	if hasMore {
		convs = convs[:pageSize]
	}
	return convs, hasMore, nil
}

func (s *Service) GetUnreadCount(ctx context.Context, callerID uuid.UUID) (int64, error) {
	return s.repo.GetUnreadCount(ctx, callerID)
}

// ── Messages ──────────────────────────────────────────────────────────────────

func (s *Service) GetMessages(ctx context.Context, callerID, conversationID uuid.UUID, limit int32, beforeID, afterID *uuid.UUID) ([]*postgres.Message, bool, error) {
	if err := s.assertParticipant(ctx, callerID, conversationID); err != nil {
		return nil, false, err
	}
	if limit <= 0 {
		limit = 50
	}
	msgs, err := s.repo.GetMessages(ctx, conversationID, int(limit)+1, beforeID, afterID)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(msgs) > int(limit)
	if hasMore {
		msgs = msgs[:limit]
	}
	return msgs, hasMore, nil
}

func (s *Service) SendMessage(ctx context.Context, callerID, conversationID uuid.UUID, content string) (*postgres.Message, error) {
	conv, err := s.repo.GetConversation(ctx, conversationID)
	if err != nil || conv == nil {
		return nil, status.Error(codes.NotFound, "conversation not found")
	}
	if !isParticipant(conv, callerID) {
		return nil, status.Error(codes.PermissionDenied, "not a participant")
	}

	recipient := otherParticipant(conv, callerID)
	blocked, err := s.repo.IsBlocked(ctx, recipient, callerID)
	if err != nil {
		return nil, err
	}
	if blocked {
		return nil, status.Error(codes.PermissionDenied, "you are blocked by the recipient")
	}

	count, err := s.repo.CountRecentMessages(ctx, conversationID, callerID, rateLimitWindow)
	if err != nil {
		return nil, err
	}
	if count >= rateLimitMax {
		return nil, status.Error(codes.ResourceExhausted, "rate limit exceeded")
	}

	msg, err := s.repo.InsertMessage(ctx, &postgres.Message{
		ConversationID: conversationID,
		SenderID:       callerID,
		MessageType:    0,
		Content:        content,
	})
	if err != nil {
		return nil, fmt.Errorf("InsertMessage: %w", err)
	}

	muted, _ := s.repo.IsMuted(ctx, conversationID, recipient)
	s.publishMessage(msg, conv.ListingTitle, recipient, muted)

	return msg, nil
}

func (s *Service) DeleteMessage(ctx context.Context, callerID, conversationID, messageID uuid.UUID) error {
	if err := s.assertParticipant(ctx, callerID, conversationID); err != nil {
		return err
	}
	msg, err := s.repo.GetMessage(ctx, messageID)
	if err != nil || msg == nil {
		return status.Error(codes.NotFound, "message not found")
	}
	if msg.SenderID == postgres.SystemSenderID {
		return status.Error(codes.PermissionDenied, "system messages cannot be deleted")
	}
	if msg.SenderID != callerID {
		return status.Error(codes.PermissionDenied, "can only delete own messages")
	}
	if msg.ReadAt != nil {
		return status.Error(codes.PermissionDenied, "message already read")
	}
	if time.Since(msg.SentAt) > editDeleteWindow {
		return status.Error(codes.PermissionDenied, "delete window expired")
	}
	return s.repo.SoftDeleteMessage(ctx, messageID)
}

func (s *Service) EditMessage(ctx context.Context, callerID, conversationID, messageID uuid.UUID, content string) (*postgres.Message, error) {
	if err := s.assertParticipant(ctx, callerID, conversationID); err != nil {
		return nil, err
	}
	msg, err := s.repo.GetMessage(ctx, messageID)
	if err != nil || msg == nil {
		return nil, status.Error(codes.NotFound, "message not found")
	}
	if msg.SenderID == postgres.SystemSenderID {
		return nil, status.Error(codes.PermissionDenied, "system messages cannot be edited")
	}
	if msg.SenderID != callerID {
		return nil, status.Error(codes.PermissionDenied, "can only edit own messages")
	}
	if time.Since(msg.SentAt) > editDeleteWindow {
		return nil, status.Error(codes.PermissionDenied, "edit window expired")
	}
	return s.repo.EditMessage(ctx, messageID, content)
}

func (s *Service) MarkRead(ctx context.Context, callerID, conversationID, lastMessageID uuid.UUID) (int64, error) {
	if err := s.assertParticipant(ctx, callerID, conversationID); err != nil {
		return 0, err
	}
	return s.repo.MarkRead(ctx, conversationID, callerID, lastMessageID)
}

// ── Streaming ─────────────────────────────────────────────────────────────────

// Subscribe открывает подписку на события диалога (новые сообщения + typing).
// Возвращает канал событий и функцию отмены. Канал закрывается при отмене контекста.
func (s *Service) Subscribe(ctx context.Context, callerID, conversationID uuid.UUID) (<-chan *pb.MessageEvent, func(), error) {
	if err := s.assertParticipant(ctx, callerID, conversationID); err != nil {
		return nil, nil, err
	}

	notifCh, cancelListen, err := s.repo.ListenConversation(ctx, conversationID)
	if err != nil {
		return nil, nil, fmt.Errorf("ListenConversation: %w", err)
	}

	out := make(chan *pb.MessageEvent, 32)
	convKey := conversationID.String()

	s.subsMu.Lock()
	s.subs[convKey] = append(s.subs[convKey], out)
	s.subsMu.Unlock()

	go func() {
		defer func() {
			s.subsMu.Lock()
			subs := s.subs[convKey]
			for i, ch := range subs {
				if ch == out {
					s.subs[convKey] = append(subs[:i], subs[i+1:]...)
					break
				}
			}
			if len(s.subs[convKey]) == 0 {
				delete(s.subs, convKey)
			}
			s.subsMu.Unlock()
			close(out)
		}()

		for {
			select {
			case msgID, ok := <-notifCh:
				if !ok {
					return
				}
				id, err := uuid.Parse(msgID)
				if err != nil {
					continue
				}
				msg, err := s.repo.GetMessage(ctx, id)
				if err != nil || msg == nil {
					continue
				}
				event := &pb.MessageEvent{
					Kind:    pb.MessageEvent_KIND_MESSAGE,
					Message: messageToProto(msg),
				}
				if msg.MessageType == 1 {
					event.Kind = pb.MessageEvent_KIND_SYSTEM
				}
				select {
				case out <- event:
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	cancel := func() {
		cancelListen()
	}
	return out, cancel, nil
}

func (s *Service) NotifyTyping(ctx context.Context, callerID, conversationID uuid.UUID) error {
	if err := s.assertParticipant(ctx, callerID, conversationID); err != nil {
		return err
	}
	event := &pb.MessageEvent{
		Kind:    pb.MessageEvent_KIND_TYPING,
		Message: &pb.MessageResponse{SenderId: callerID.String()},
	}
	s.broadcastTyping(conversationID.String(), callerID.String(), event)
	return nil
}

func (s *Service) broadcastTyping(convKey, senderID string, event *pb.MessageEvent) {
	s.subsMu.RLock()
	defer s.subsMu.RUnlock()
	for _, ch := range s.subs[convKey] {
		select {
		case ch <- event:
		default:
		}
	}
}

// ── Block / Mute ──────────────────────────────────────────────────────────────

func (s *Service) BlockUser(ctx context.Context, callerID, targetID uuid.UUID) error {
	return s.repo.BlockUser(ctx, callerID, targetID)
}

func (s *Service) UnblockUser(ctx context.Context, callerID, targetID uuid.UUID) error {
	return s.repo.UnblockUser(ctx, callerID, targetID)
}

func (s *Service) GetBlockedUsers(ctx context.Context, callerID uuid.UUID) ([]uuid.UUID, error) {
	return s.repo.GetBlockedUsers(ctx, callerID)
}

func (s *Service) MuteConversation(ctx context.Context, callerID, conversationID uuid.UUID, muted bool) error {
	if err := s.assertParticipant(ctx, callerID, conversationID); err != nil {
		return err
	}
	return s.repo.UpsertMute(ctx, conversationID, callerID, muted)
}

// ── System messages ───────────────────────────────────────────────────────────

func (s *Service) InsertSystemMessage(ctx context.Context, listingID, renterID uuid.UUID, eventType, content string, referenceID *uuid.UUID) error {
	conv, err := s.repo.GetConversationByParticipants(ctx, listingID, renterID)
	if err != nil || conv == nil {
		return nil // диалога нет — ничего не делаем
	}
	_, err = s.repo.InsertMessage(ctx, &postgres.Message{
		ConversationID: conv.ID,
		SenderID:       postgres.SystemSenderID,
		MessageType:    1,
		EventType:      eventType,
		Content:        content,
		ReferenceID:    referenceID,
	})
	return err
}

// ── Booking system messages ───────────────────────────────────────────────────

var bookingEventTexts = map[string]func(start, end string) string{
	"booking.created":             func(s, e string) string { return "Бронь создана: " + s + " — " + e },
	"booking.confirmed":           func(_, _ string) string { return "Бронь подтверждена" },
	"booking.rejected":            func(_, _ string) string { return "Бронь отклонена" },
	"booking.cancelled":           func(_, _ string) string { return "Бронь отменена" },
	"booking.expired":             func(_, _ string) string { return "Заявка автоматически отменена" },
	"booking.active":              func(_, _ string) string { return "Аренда началась" },
	"booking.completed":           func(_, _ string) string { return "Аренда завершена" },
	"booking.no_show":             func(_, _ string) string { return "Владелец отметил неявку" },
	"booking.extension_requested": func(_, _ string) string { return "Запрос на продление аренды" },
	"booking.extended":            func(_, _ string) string { return "Аренда продлена" },
	"booking.extension_rejected":  func(_, _ string) string { return "Продление аренды отклонено" },
}

var bookingEventTypes = map[string]string{
	"booking.created":             "booking_created",
	"booking.confirmed":           "booking_confirmed",
	"booking.rejected":            "booking_rejected",
	"booking.cancelled":           "booking_cancelled",
	"booking.expired":             "booking_expired",
	"booking.active":              "booking_active",
	"booking.completed":           "booking_completed",
	"booking.no_show":             "booking_no_show",
	"booking.extension_requested": "booking_extension_requested",
	"booking.extended":            "booking_extended",
	"booking.extension_rejected":  "booking_extension_rejected",
}

func (s *Service) HandleBookingEvent(ctx context.Context, event rabbitmq.BookingEvent) error {
	textFn, ok := bookingEventTexts[event.EventType]
	if !ok {
		return nil
	}
	listingID, err := uuid.Parse(event.ListingID)
	if err != nil {
		return nil
	}
	renterID, err := rabbitmq.RenterIDFromEvent(event)
	if err != nil {
		return nil
	}
	bookingID, _ := uuid.Parse(event.BookingID)
	var refID *uuid.UUID
	if bookingID != uuid.Nil {
		refID = &bookingID
	}

	content := textFn(event.StartTime, event.EndTime)
	eventType := bookingEventTypes[event.EventType]
	return s.InsertSystemMessage(ctx, listingID, renterID, eventType, content, refID)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func (s *Service) assertParticipant(ctx context.Context, callerID, conversationID uuid.UUID) error {
	conv, err := s.repo.GetConversation(ctx, conversationID)
	if err != nil || conv == nil {
		return status.Error(codes.NotFound, "conversation not found")
	}
	if !isParticipant(conv, callerID) {
		return status.Error(codes.PermissionDenied, "not a participant")
	}
	return nil
}

func isParticipant(c *postgres.Conversation, id uuid.UUID) bool {
	return c.RenterID == id || c.OwnerID == id
}

func otherParticipant(c *postgres.Conversation, callerID uuid.UUID) uuid.UUID {
	if c.RenterID == callerID {
		return c.OwnerID
	}
	return c.RenterID
}

func (s *Service) publishMessage(msg *postgres.Message, listingTitle string, recipientID uuid.UUID, recipientMuted bool) {
	if s.publisher == nil {
		return
	}
	preview := msg.Content
	if len(preview) > 100 {
		preview = preview[:100]
	}
	event := rabbitmq.MessageCreatedEvent{
		ConversationID: msg.ConversationID.String(),
		MessageID:      msg.ID.String(),
		SenderID:       msg.SenderID.String(),
		RecipientID:    recipientID.String(),
		RecipientMuted: recipientMuted,
		ListingTitle:   listingTitle,
		ContentPreview: preview,
	}
	if err := s.publisher.PublishMessageCreated(context.Background(), event); err != nil {
		s.log.Warn("failed to publish message.created", "error", err)
	}
}

// ── Proto conversion ──────────────────────────────────────────────────────────

func MsgToProto(m *postgres.Message) *pb.MessageResponse { return messageToProto(m) }

func messageToProto(m *postgres.Message) *pb.MessageResponse {
	resp := &pb.MessageResponse{
		MessageId:      m.ID.String(),
		ConversationId: m.ConversationID.String(),
		SenderId:       m.SenderID.String(),
		MessageType:    pb.MessageType(m.MessageType),
		EventType:      m.EventType,
		Content:        m.Content,
		IsDeleted:      m.IsDeleted,
		IsEdited:       m.IsEdited,
		SentAt:         timestamppb.New(m.SentAt),
	}
	if m.IsDeleted {
		resp.Content = ""
	}
	if m.ReferenceID != nil {
		resp.ReferenceId = m.ReferenceID.String()
	}
	if m.ReadAt != nil {
		resp.ReadAt = timestamppb.New(*m.ReadAt)
	}
	if m.EditedAt != nil {
		resp.EditedAt = timestamppb.New(*m.EditedAt)
	}
	return resp
}

func ConvToProto(c *postgres.Conversation) *pb.ConversationResponse {
	resp := &pb.ConversationResponse{
		ConversationId: c.ID.String(),
		ListingId:      c.ListingID.String(),
		ListingTitle:   c.ListingTitle,
		RenterId:       c.RenterID.String(),
		OwnerId:        c.OwnerID.String(),
		UnreadCount:    c.UnreadCount,
		IsMuted:        c.IsMuted,
		BlockedByMe:    c.BlockedByMe,
		BlockedByThem:  c.BlockedByThem,
		CreatedAt:      timestamppb.New(c.CreatedAt),
	}
	if c.BookingID != nil {
		resp.BookingId = c.BookingID.String()
	}
	if c.LastMessageAt != nil {
		resp.LastMessageAt = timestamppb.New(*c.LastMessageAt)
	}
	if c.LastMessage != nil {
		resp.LastMessage = messageToProto(c.LastMessage)
	}
	return resp
}
