package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	pb "github.com/GrabIt-org/grabit-backend/gen/notification"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ─── NotificationClient interface ────────────────────────────────────────────

type NotificationClient interface {
	// Public
	GetVapidPublicKey(ctx context.Context) (*pb.GetVapidPublicKeyResponse, error)
	// Protected
	GetNotifications(ctx context.Context, token string, req *pb.GetNotificationsRequest) (*pb.GetNotificationsResponse, error)
	MarkAsRead(ctx context.Context, token string, req *pb.MarkAsReadRequest) error
	MarkAllAsRead(ctx context.Context, token string) error
	GetUnreadCount(ctx context.Context, token string) (*pb.GetUnreadCountResponse, error)
	RegisterDeviceToken(ctx context.Context, token string, req *pb.RegisterDeviceTokenRequest) error
	UnregisterDeviceToken(ctx context.Context, token string, req *pb.UnregisterDeviceTokenRequest) error
	RegisterWebPushSubscription(ctx context.Context, token string, req *pb.RegisterWebPushSubscriptionRequest) (*pb.RegisterWebPushSubscriptionResponse, error)
	UnregisterWebPushSubscription(ctx context.Context, token string, req *pb.UnregisterWebPushSubscriptionRequest) error
	GetPreferences(ctx context.Context, token string) (*pb.NotificationPreferences, error)
	UpdatePreferences(ctx context.Context, token string, req *pb.UpdatePreferencesRequest) (*pb.NotificationPreferences, error)
}

// NotificationHandler реализует все HTTP-обработчики для /notifications/ маршрутов.
type NotificationHandler struct {
	log          *slog.Logger
	notification NotificationClient
}

func NewNotificationHandler(log *slog.Logger, notification NotificationClient) *NotificationHandler {
	return &NotificationHandler{log: log, notification: notification}
}

// ─── Request DTOs ─────────────────────────────────────────────────────────────

type MarkAsReadReq struct {
	NotificationIDs []string `json:"notification_ids" example:"550e8400-e29b-41d4-a716-446655440000"`
}

type RegisterDeviceTokenReq struct {
	Token    string `json:"token"    example:"fGpZ9x...FCM_token"`
	Platform string `json:"platform" example:"android"` // "android" | "ios"
}

type RegisterWebPushReq struct {
	Endpoint  string  `json:"endpoint"              example:"https://fcm.googleapis.com/fcm/send/..."`
	P256DH    string  `json:"p256dh"               example:"BEl62iUYgUivxIkv..."`
	Auth      string  `json:"auth"                 example:"HTk0RNUT..."`
	UserAgent *string `json:"user_agent,omitempty" example:"Mozilla/5.0 (Windows NT 10.0)"`
}

type UpdatePreferencesReq struct {
	EmailEnabled       *bool `json:"email_enabled,omitempty"        example:"true"`
	MobilePushEnabled  *bool `json:"mobile_push_enabled,omitempty"  example:"true"`
	BrowserPushEnabled *bool `json:"browser_push_enabled,omitempty" example:"false"`
	InboxEnabled       *bool `json:"inbox_enabled,omitempty"        example:"true"`
}

// ─── Response DTOs ────────────────────────────────────────────────────────────

type NotificationItemResp struct {
	ID        string `json:"id"                  example:"550e8400-e29b-41d4-a716-446655440000"`
	EventType string `json:"event_type"          example:"booking.created"`
	Title     string `json:"title"               example:"Новый запрос на бронирование"`
	Body      string `json:"body"                example:"Иван хочет арендовать «Велосипед Trek»"`
	Data      string `json:"data"                example:"{\"booking_id\":\"...\",\"listing_id\":\"...\"}"`
	IsRead    bool   `json:"is_read"             example:"false"`
	CreatedAt string `json:"created_at"          example:"2026-06-01T12:00:00Z"`
	ReadAt    string `json:"read_at,omitempty"   example:"2026-06-01T13:00:00Z"`
}

type GetNotificationsResp struct {
	Items []NotificationItemResp `json:"items"`
	Total int64                  `json:"total" example:"42"`
}

type UnreadCountResp struct {
	Count int64 `json:"count" example:"5"`
}

type VapidPublicKeyResp struct {
	PublicKey string `json:"public_key" example:"BEl62iUYgUivxIkv..."`
}

type RegisterWebPushResp struct {
	SubscriptionID string `json:"subscription_id" example:"770e8400-e29b-41d4-a716-446655440000"`
}

type NotificationPreferencesResp struct {
	EmailEnabled       bool `json:"email_enabled"        example:"true"`
	MobilePushEnabled  bool `json:"mobile_push_enabled"  example:"true"`
	BrowserPushEnabled bool `json:"browser_push_enabled" example:"false"`
	InboxEnabled       bool `json:"inbox_enabled"        example:"true"`
}

// ─── Handlers ─────────────────────────────────────────────────────────────────

// GetNotifications godoc
// @Summary      Список уведомлений
// @Tags         Notifications
// @Security     BearerAuth
// @Produce      json
// @Param        page       query  int     false  "Страница (по умолчанию 1)"
// @Param        page_size  query  int     false  "Размер страницы (по умолчанию 20)"
// @Param        filter     query  string  false  "Фильтр: all | unread"
// @Success      200  {object}  APIResponse{data=GetNotificationsResp}
// @Failure      401  {object}  ErrorResponse
// @Router       /web/notifications [get]
// @Router       /mobile/notifications [get]
func (h *NotificationHandler) GetNotifications(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	q := r.URL.Query()

	filter := q.Get("filter")
	var filterPtr *string
	if filter != "" {
		filterPtr = &filter
	}

	req := &pb.GetNotificationsRequest{
		Page:     parseIntQ(q.Get("page"), 1),
		PageSize: parseIntQ(q.Get("page_size"), 20),
		Filter:   filterPtr,
	}

	resp, err := h.notification.GetNotifications(r.Context(), token, req)
	if err != nil {
		writeNotificationGRPCError(w, err)
		return
	}

	items := make([]NotificationItemResp, 0, len(resp.Items))
	for _, n := range resp.Items {
		item := NotificationItemResp{
			ID:        n.NotificationId,
			EventType: n.EventType,
			Title:     n.Title,
			Body:      n.Body,
			Data:      n.Data,
			IsRead:    n.IsRead,
			CreatedAt: n.CreatedAt.AsTime().Format("2006-01-02T15:04:05Z07:00"),
		}
		if n.ReadAt != nil {
			item.ReadAt = n.ReadAt.AsTime().Format("2006-01-02T15:04:05Z07:00")
		}
		items = append(items, item)
	}
	writeSuccess(w, http.StatusOK, map[string]any{"items": items, "total": resp.Total})
}

// MarkAsRead godoc
// @Summary      Пометить уведомления прочитанными
// @Tags         Notifications
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        body  body  MarkAsReadReq  true  "Список ID уведомлений"
// @Success      200  {object}  OKResponse
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Router       /web/notifications/mark-read [post]
// @Router       /mobile/notifications/mark-read [post]
func (h *NotificationHandler) MarkAsRead(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	var req MarkAsReadReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if err := h.notification.MarkAsRead(r.Context(), token, &pb.MarkAsReadRequest{
		NotificationIds: req.NotificationIDs,
	}); err != nil {
		writeNotificationGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, nil)
}

// MarkAllAsRead godoc
// @Summary      Пометить все уведомления прочитанными
// @Tags         Notifications
// @Security     BearerAuth
// @Produce      json
// @Success      200  {object}  OKResponse
// @Failure      401  {object}  ErrorResponse
// @Router       /web/notifications/mark-all-read [post]
// @Router       /mobile/notifications/mark-all-read [post]
func (h *NotificationHandler) MarkAllAsRead(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	if err := h.notification.MarkAllAsRead(r.Context(), token); err != nil {
		writeNotificationGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, nil)
}

// GetUnreadCount godoc
// @Summary      Количество непрочитанных уведомлений
// @Tags         Notifications
// @Security     BearerAuth
// @Produce      json
// @Success      200  {object}  APIResponse{data=UnreadCountResp}
// @Failure      401  {object}  ErrorResponse
// @Router       /web/notifications/unread-count [get]
// @Router       /mobile/notifications/unread-count [get]
func (h *NotificationHandler) GetUnreadCount(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	resp, err := h.notification.GetUnreadCount(r.Context(), token)
	if err != nil {
		writeNotificationGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, map[string]any{"count": resp.Count})
}

// GetVapidPublicKey godoc
// @Summary      VAPID публичный ключ для Web Push
// @Tags         Notifications
// @Produce      json
// @Success      200  {object}  APIResponse{data=VapidPublicKeyResp}
// @Failure      500  {object}  ErrorResponse
// @Router       /web/notifications/vapid-public-key [get]
// @Router       /mobile/notifications/vapid-public-key [get]
func (h *NotificationHandler) GetVapidPublicKey(w http.ResponseWriter, r *http.Request) {
	resp, err := h.notification.GetVapidPublicKey(r.Context())
	if err != nil {
		writeNotificationGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, map[string]any{"public_key": resp.PublicKey})
}

// RegisterDeviceToken godoc
// @Summary      Зарегистрировать FCM-токен устройства
// @Tags         Notifications
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        body  body  RegisterDeviceTokenReq  true  "FCM-токен и платформа"
// @Success      200  {object}  OKResponse
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Router       /web/notifications/devices [post]
// @Router       /mobile/notifications/devices [post]
func (h *NotificationHandler) RegisterDeviceToken(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	var req RegisterDeviceTokenReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if err := h.notification.RegisterDeviceToken(r.Context(), token, &pb.RegisterDeviceTokenRequest{
		Token:    req.Token,
		Platform: req.Platform,
	}); err != nil {
		writeNotificationGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, nil)
}

// UnregisterDeviceToken godoc
// @Summary      Удалить FCM-токен устройства
// @Tags         Notifications
// @Security     BearerAuth
// @Produce      json
// @Param        token  path  string  true  "FCM-токен устройства"
// @Success      200  {object}  OKResponse
// @Failure      401  {object}  ErrorResponse
// @Router       /web/notifications/devices/{token} [delete]
// @Router       /mobile/notifications/devices/{token} [delete]
func (h *NotificationHandler) UnregisterDeviceToken(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	deviceToken := r.PathValue("token")
	if err := h.notification.UnregisterDeviceToken(r.Context(), token, &pb.UnregisterDeviceTokenRequest{
		Token: deviceToken,
	}); err != nil {
		writeNotificationGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, nil)
}

// RegisterWebPushSubscription godoc
// @Summary      Зарегистрировать Web Push подписку браузера
// @Tags         Notifications
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        body  body  RegisterWebPushReq  true  "Данные подписки (endpoint + ключи)"
// @Success      201  {object}  APIResponse{data=RegisterWebPushResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Router       /web/notifications/web-push [post]
// @Router       /mobile/notifications/web-push [post]
func (h *NotificationHandler) RegisterWebPushSubscription(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	var req RegisterWebPushReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	resp, err := h.notification.RegisterWebPushSubscription(r.Context(), token, &pb.RegisterWebPushSubscriptionRequest{
		Endpoint:  req.Endpoint,
		P256Dh:    req.P256DH,
		Auth:      req.Auth,
		UserAgent: req.UserAgent,
	})
	if err != nil {
		writeNotificationGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusCreated, map[string]any{"subscription_id": resp.SubscriptionId})
}

// UnregisterWebPushSubscription godoc
// @Summary      Удалить Web Push подписку браузера
// @Tags         Notifications
// @Security     BearerAuth
// @Produce      json
// @Param        id  path  string  true  "ID подписки"
// @Success      200  {object}  OKResponse
// @Failure      401  {object}  ErrorResponse
// @Router       /web/notifications/web-push/{id} [delete]
// @Router       /mobile/notifications/web-push/{id} [delete]
func (h *NotificationHandler) UnregisterWebPushSubscription(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	subID := r.PathValue("id")
	if err := h.notification.UnregisterWebPushSubscription(r.Context(), token, &pb.UnregisterWebPushSubscriptionRequest{
		SubscriptionId: subID,
	}); err != nil {
		writeNotificationGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, nil)
}

// GetPreferences godoc
// @Summary      Настройки уведомлений
// @Tags         Notifications
// @Security     BearerAuth
// @Produce      json
// @Success      200  {object}  APIResponse{data=NotificationPreferencesResp}
// @Failure      401  {object}  ErrorResponse
// @Router       /web/notifications/preferences [get]
// @Router       /mobile/notifications/preferences [get]
func (h *NotificationHandler) GetPreferences(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	resp, err := h.notification.GetPreferences(r.Context(), token)
	if err != nil {
		writeNotificationGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, NotificationPreferencesResp{
		EmailEnabled:       resp.EmailEnabled,
		MobilePushEnabled:  resp.MobilePushEnabled,
		BrowserPushEnabled: resp.BrowserPushEnabled,
		InboxEnabled:       resp.InboxEnabled,
	})
}

// UpdatePreferences godoc
// @Summary      Обновить настройки уведомлений
// @Tags         Notifications
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        body  body  UpdatePreferencesReq  true  "Настройки (передавать только изменяемые поля)"
// @Success      200  {object}  APIResponse{data=NotificationPreferencesResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Router       /web/notifications/preferences [put]
// @Router       /mobile/notifications/preferences [put]
func (h *NotificationHandler) UpdatePreferences(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	var req UpdatePreferencesReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	resp, err := h.notification.UpdatePreferences(r.Context(), token, &pb.UpdatePreferencesRequest{
		EmailEnabled:       req.EmailEnabled,
		MobilePushEnabled:  req.MobilePushEnabled,
		BrowserPushEnabled: req.BrowserPushEnabled,
		InboxEnabled:       req.InboxEnabled,
	})
	if err != nil {
		writeNotificationGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, NotificationPreferencesResp{
		EmailEnabled:       resp.EmailEnabled,
		MobilePushEnabled:  resp.MobilePushEnabled,
		BrowserPushEnabled: resp.BrowserPushEnabled,
		InboxEnabled:       resp.InboxEnabled,
	})
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func writeNotificationGRPCError(w http.ResponseWriter, err error) {
	st, ok := status.FromError(err)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	switch st.Code() {
	case codes.NotFound:
		writeError(w, http.StatusNotFound, st.Message())
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, st.Message())
	case codes.Unauthenticated:
		writeError(w, http.StatusUnauthorized, st.Message())
	case codes.PermissionDenied:
		writeError(w, http.StatusForbidden, st.Message())
	default:
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}
