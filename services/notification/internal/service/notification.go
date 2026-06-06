package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/GrabIt-org/grabit-backend/services/notification/internal/client/rabbitmq"
	"github.com/GrabIt-org/grabit-backend/services/notification/internal/repository/postgres"
	"github.com/google/uuid"
)

type NotificationRepository interface {
	InsertNotification(ctx context.Context, n postgres.Notification) (*postgres.Notification, error)
	GetNotifications(ctx context.Context, userID uuid.UUID, onlyUnread bool, limit, offset int32) ([]*postgres.Notification, int64, error)
	MarkAsRead(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) error
	MarkAllAsRead(ctx context.Context, userID uuid.UUID) error
	GetUnreadCount(ctx context.Context, userID uuid.UUID) (int64, error)

	UpsertDeviceToken(ctx context.Context, userID uuid.UUID, token, platform string) error
	DeleteDeviceToken(ctx context.Context, userID uuid.UUID, token string) error
	DeleteDeviceTokenByToken(ctx context.Context, token string) error
	GetDeviceTokensByUserID(ctx context.Context, userID uuid.UUID) ([]*postgres.DeviceToken, error)

	InsertWebPushSubscription(ctx context.Context, userID uuid.UUID, endpoint, p256dh, auth string, userAgent *string) (*postgres.WebPushSubscription, error)
	DeleteWebPushSubscription(ctx context.Context, userID uuid.UUID, subscriptionID uuid.UUID) error
	DeleteWebPushSubscriptionByEndpoint(ctx context.Context, endpoint string) error
	GetWebPushSubscriptionsByUserID(ctx context.Context, userID uuid.UUID) ([]*postgres.WebPushSubscription, error)

	GetPreferencesOrDefault(ctx context.Context, userID uuid.UUID) (*postgres.NotificationPreferences, error)
	UpsertPreferences(ctx context.Context, userID uuid.UUID, emailEnabled, mobilePushEnabled, browserPushEnabled, inboxEnabled *bool) (*postgres.NotificationPreferences, error)
}

// Contact — данные пользователя для формирования текста уведомления.
type Contact struct {
	UserID    string
	Email     string
	FirstName string
	LastName  string
}

func (c Contact) FullName() string {
	name := strings.TrimSpace(c.FirstName + " " + c.LastName)
	if name == "" {
		return "Пользователь"
	}
	return name
}

// ContactGetter получает контактные данные пользователя по internal UUID.
type ContactGetter interface {
	GetContactByUserID(ctx context.Context, userID string) (Contact, error)
}

// EmailSender отправляет email.
type EmailSender interface {
	Send(ctx context.Context, to, subject, body string) error
}

// WebPushSender отправляет push в браузер через одну подписку.
// gone=true означает HTTP 410 — подписка более не действительна и должна быть удалена.
type WebPushSender interface {
	Send(ctx context.Context, endpoint, p256dh, auth, title, body string, data map[string]string) (gone bool, err error)
}

// FCMSender отправляет push на устройство Android/iOS.
type FCMSender interface {
	Send(ctx context.Context, token, title, body string, data map[string]string) error
	IsTokenExpired(err error) bool
}

type NotificationService struct {
	log      *slog.Logger
	repo     NotificationRepository
	contacts ContactGetter
	email    EmailSender
	webpush  WebPushSender
	fcm      FCMSender
}

func New(log *slog.Logger, repo NotificationRepository, contacts ContactGetter, email EmailSender, webpush WebPushSender, fcm FCMSender) *NotificationService {
	return &NotificationService{log: log, repo: repo, contacts: contacts, email: email, webpush: webpush, fcm: fcm}
}

// ── Inbox ─────────────────────────────────────────────────────────────────────

func (s *NotificationService) GetNotifications(ctx context.Context, userID uuid.UUID, onlyUnread bool, limit, offset int32) ([]*postgres.Notification, int64, error) {
	const op = "service.NotificationService.GetNotifications"

	items, total, err := s.repo.GetNotifications(ctx, userID, onlyUnread, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", op, err)
	}
	return items, total, nil
}

func (s *NotificationService) MarkAsRead(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) error {
	const op = "service.NotificationService.MarkAsRead"

	if err := s.repo.MarkAsRead(ctx, userID, ids); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (s *NotificationService) MarkAllAsRead(ctx context.Context, userID uuid.UUID) error {
	const op = "service.NotificationService.MarkAllAsRead"

	if err := s.repo.MarkAllAsRead(ctx, userID); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (s *NotificationService) GetUnreadCount(ctx context.Context, userID uuid.UUID) (int64, error) {
	const op = "service.NotificationService.GetUnreadCount"

	count, err := s.repo.GetUnreadCount(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return count, nil
}

// ── Device Tokens ─────────────────────────────────────────────────────────────

func (s *NotificationService) RegisterDeviceToken(ctx context.Context, userID uuid.UUID, token, platform string) error {
	const op = "service.NotificationService.RegisterDeviceToken"

	if platform != "android" && platform != "ios" {
		return fmt.Errorf("%s: invalid platform %q", op, platform)
	}
	if err := s.repo.UpsertDeviceToken(ctx, userID, token, platform); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (s *NotificationService) UnregisterDeviceToken(ctx context.Context, userID uuid.UUID, token string) error {
	const op = "service.NotificationService.UnregisterDeviceToken"

	if err := s.repo.DeleteDeviceToken(ctx, userID, token); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// ── Web Push ──────────────────────────────────────────────────────────────────

func (s *NotificationService) RegisterWebPushSubscription(ctx context.Context, userID uuid.UUID, endpoint, p256dh, auth string, userAgent *string) (*postgres.WebPushSubscription, error) {
	const op = "service.NotificationService.RegisterWebPushSubscription"

	sub, err := s.repo.InsertWebPushSubscription(ctx, userID, endpoint, p256dh, auth, userAgent)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return sub, nil
}

func (s *NotificationService) UnregisterWebPushSubscription(ctx context.Context, userID uuid.UUID, subscriptionID uuid.UUID) error {
	const op = "service.NotificationService.UnregisterWebPushSubscription"

	if err := s.repo.DeleteWebPushSubscription(ctx, userID, subscriptionID); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// ── Preferences ───────────────────────────────────────────────────────────────

func (s *NotificationService) GetPreferences(ctx context.Context, userID uuid.UUID) (*postgres.NotificationPreferences, error) {
	const op = "service.NotificationService.GetPreferences"

	prefs, err := s.repo.GetPreferencesOrDefault(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return prefs, nil
}

func (s *NotificationService) UpdatePreferences(ctx context.Context, userID uuid.UUID, emailEnabled, mobilePushEnabled, browserPushEnabled, inboxEnabled *bool) (*postgres.NotificationPreferences, error) {
	const op = "service.NotificationService.UpdatePreferences"

	prefs, err := s.repo.UpsertPreferences(ctx, userID, emailEnabled, mobilePushEnabled, browserPushEnabled, inboxEnabled)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return prefs, nil
}

// ── Event delivery ────────────────────────────────────────────────────────────

func (s *NotificationService) HandleBookingEvent(ctx context.Context, event rabbitmq.BookingEvent) error {
	recipientID, err := uuid.Parse(event.RecipientUserID)
	if err != nil {
		return fmt.Errorf("invalid recipient_user_id: %w", err)
	}

	recipient, err := s.contacts.GetContactByUserID(ctx, event.RecipientUserID)
	if err != nil {
		return fmt.Errorf("get recipient contact: %w", err)
	}

	actor, err := s.contacts.GetContactByUserID(ctx, event.ActorUserID)
	if err != nil {
		return fmt.Errorf("get actor contact: %w", err)
	}

	title, body := buildBookingText(event, actor.FullName())
	data := map[string]string{
		"booking_id": event.BookingID,
		"listing_id": event.ListingID,
		"role":       event.Role,
	}

	s.deliver(ctx, recipientID, event.EventType, title, body, recipient.Email, data)
	return nil
}

func (s *NotificationService) HandleReviewEvent(ctx context.Context, event rabbitmq.ReviewCreatedEvent) error {
	recipientID, err := uuid.Parse(event.UserID)
	if err != nil {
		return fmt.Errorf("invalid user_id: %w", err)
	}

	recipient, err := s.contacts.GetContactByUserID(ctx, event.UserID)
	if err != nil {
		return fmt.Errorf("get recipient contact: %w", err)
	}

	actor, err := s.contacts.GetContactByUserID(ctx, event.ActorUserID)
	if err != nil {
		return fmt.Errorf("get actor contact: %w", err)
	}

	title, body := buildReviewText(event, actor.FullName())
	data := map[string]string{
		"listing_id": event.ListingID,
	}

	s.deliver(ctx, recipientID, "review.created", title, body, recipient.Email, data)
	return nil
}

func (s *NotificationService) HandleMessageEvent(ctx context.Context, event rabbitmq.MessageCreatedEvent) error {
	recipientID, err := uuid.Parse(event.RecipientID)
	if err != nil {
		return fmt.Errorf("invalid recipient_id: %w", err)
	}

	recipient, err := s.contacts.GetContactByUserID(ctx, event.RecipientID)
	if err != nil {
		return fmt.Errorf("get recipient contact: %w", err)
	}

	title := event.ListingTitle
	if title == "" {
		title = "Новое сообщение"
	}
	body := event.ContentPreview

	data := map[string]string{
		"conversation_id": event.ConversationID,
	}

	prefs, err := s.repo.GetPreferencesOrDefault(ctx, recipientID)
	if err != nil {
		s.log.Error("failed to get preferences", "user_id", recipientID, "error", err)
		return nil
	}

	dataJSON, err := json.Marshal(data)
	if err != nil {
		return nil
	}

	// Inbox — всегда
	if prefs.InboxEnabled {
		if _, inboxErr := s.repo.InsertNotification(ctx, postgres.Notification{
			UserID:    recipientID,
			EventType: "message.created",
			Title:     title,
			Body:      body,
			Data:      string(dataJSON),
		}); inboxErr != nil {
			s.log.Error("failed to insert inbox notification", "user_id", recipientID, "error", inboxErr)
		}
	}

	// Push/email — только если не замьючен
	if !event.RecipientMuted {
		if prefs.EmailEnabled && s.email != nil {
			if emailErr := s.email.Send(ctx, recipient.Email, title, body); emailErr != nil {
				s.log.Warn("failed to send email", "user_id", recipientID, "error", emailErr)
			}
		}
		if prefs.MobilePushEnabled {
			s.sendFCM(ctx, recipientID, title, body, data)
		}
		if prefs.BrowserPushEnabled {
			s.sendWebPush(ctx, recipientID, title, body, data)
		}
	}
	return nil
}

// deliver применяет все каналы доставки согласно настройкам пользователя.
// Ошибки каналов логируются, но не останавливают доставку через остальные каналы.
// Inbox — источник правды, идёт первым.
func (s *NotificationService) deliver(ctx context.Context, userID uuid.UUID, eventType, title, body, email string, data map[string]string) {
	prefs, err := s.repo.GetPreferencesOrDefault(ctx, userID)
	if err != nil {
		s.log.Error("failed to get preferences, skipping delivery", "user_id", userID, "error", err)
		return
	}

	dataJSON, err := json.Marshal(data)
	if err != nil {
		s.log.Error("failed to marshal notification data", "user_id", userID, "error", err)
		return
	}

	if prefs.InboxEnabled {
		if _, inboxErr := s.repo.InsertNotification(ctx, postgres.Notification{
			UserID:    userID,
			EventType: eventType,
			Title:     title,
			Body:      body,
			Data:      string(dataJSON),
		}); inboxErr != nil {
			s.log.Error("failed to insert inbox notification", "user_id", userID, "error", inboxErr)
		}
	}

	if prefs.EmailEnabled && s.email != nil {
		if emailErr := s.email.Send(ctx, email, title, body); emailErr != nil {
			s.log.Warn("failed to send email", "user_id", userID, "error", emailErr)
		}
	}

	if prefs.MobilePushEnabled {
		s.sendFCM(ctx, userID, title, body, data)
	}

	if prefs.BrowserPushEnabled {
		s.sendWebPush(ctx, userID, title, body, data)
	}
}

func (s *NotificationService) sendFCM(ctx context.Context, userID uuid.UUID, title, body string, data map[string]string) {
	if s.fcm == nil {
		return
	}
	tokens, err := s.repo.GetDeviceTokensByUserID(ctx, userID)
	if err != nil {
		s.log.Warn("failed to get device tokens", "user_id", userID, "error", err)
		return
	}
	for _, t := range tokens {
		if err = s.fcm.Send(ctx, t.Token, title, body, data); err != nil {
			if s.fcm.IsTokenExpired(err) {
				_ = s.repo.DeleteDeviceTokenByToken(ctx, t.Token)
			} else {
				s.log.Warn("fcm send failed", "user_id", userID, "error", err)
			}
		}
	}
}

func (s *NotificationService) sendWebPush(ctx context.Context, userID uuid.UUID, title, body string, data map[string]string) {
	if s.webpush == nil {
		return
	}
	subs, err := s.repo.GetWebPushSubscriptionsByUserID(ctx, userID)
	if err != nil {
		s.log.Warn("failed to get web push subscriptions", "user_id", userID, "error", err)
		return
	}
	for _, sub := range subs {
		gone, err := s.webpush.Send(ctx, sub.Endpoint, sub.P256DH, sub.Auth, title, body, data)
		if err != nil {
			s.log.Warn("web push send failed", "user_id", userID, "error", err)
			continue
		}
		if gone {
			_ = s.repo.DeleteWebPushSubscriptionByEndpoint(ctx, sub.Endpoint)
		}
	}
}

// ── Text templates ────────────────────────────────────────────────────────────

func buildBookingText(event rabbitmq.BookingEvent, actorName string) (title, body string) {
	switch event.EventType {
	case "booking.created":
		return "Новый запрос на бронирование",
			fmt.Sprintf("%s хочет арендовать «%s»", actorName, event.ListingTitle)
	case "booking.confirmed":
		return "Бронирование подтверждено",
			fmt.Sprintf("Ваш запрос на аренду «%s» подтверждён", event.ListingTitle)
	case "booking.rejected":
		return "Бронирование отклонено",
			fmt.Sprintf("Ваш запрос на аренду «%s» отклонён", event.ListingTitle)
	case "booking.cancelled":
		return "Бронирование отменено",
			fmt.Sprintf("%s отменил аренду «%s»", actorName, event.ListingTitle)
	case "booking.expired":
		return "Заявка отменена",
			fmt.Sprintf("Ваша заявка на «%s» автоматически отменена", event.ListingTitle)
	case "booking.active":
		return "Аренда началась",
			fmt.Sprintf("Ваша аренда «%s» началась", event.ListingTitle)
	case "booking.completed":
		return "Аренда завершена",
			fmt.Sprintf("Аренда «%s» завершена, оставьте отзыв", event.ListingTitle)
	case "booking.no_show":
		return "Неявка",
			fmt.Sprintf("Владелец отметил вас как не явившегося на «%s»", event.ListingTitle)
	case "booking.extension_requested":
		return "Запрос на продление",
			fmt.Sprintf("%s просит продлить аренду «%s»", actorName, event.ListingTitle)
	case "booking.extended":
		return "Аренда продлена",
			fmt.Sprintf("Продление аренды «%s» одобрено", event.ListingTitle)
	case "booking.extension_rejected":
		return "Продление отклонено",
			fmt.Sprintf("Продление аренды «%s» отклонено", event.ListingTitle)
	default:
		return event.EventType, event.ListingTitle
	}
}

func buildReviewText(event rabbitmq.ReviewCreatedEvent, actorName string) (title, body string) {
	switch event.Role {
	case "owner":
		return "Новый отзыв о вашем объявлении",
			fmt.Sprintf("%s оставил отзыв о «%s»", actorName, event.ListingTitle)
	case "renter":
		return "Новый отзыв о вас",
			fmt.Sprintf("%s оставил отзыв о вас как арендаторе", actorName)
	default:
		return "Новый отзыв", actorName + " оставил отзыв"
	}
}
