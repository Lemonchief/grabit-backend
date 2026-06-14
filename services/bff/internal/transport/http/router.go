package http

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	httpSwagger "github.com/swaggo/http-swagger"
	"github.com/swaggo/swag"
)

func NewRouter(log *slog.Logger, allowedOrigins []string, ssoH *SSOHandler, ssoM *SSOMiddleware, userH *UserHandler, rentH *RentHandler, notificationH *NotificationHandler, chatH *ChatHandler, subscriptionH *SubscriptionHandler, adminH *AdminHandler) http.Handler {
	mux := http.NewServeMux()

	// Healthcheck
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Swagger — отдельный UI для web, mobile и admin.
	// doc.json регистрируется раньше, чтобы перехватить запрос до WrapHandler.
	mux.HandleFunc("GET /api/v1/web/swagger/doc.json", swaggerSpec("web"))
	mux.HandleFunc("GET /api/v1/mobile/swagger/doc.json", swaggerSpec("mobile"))
	mux.HandleFunc("GET /api/v1/admin/swagger/doc.json", swaggerSpec("admin"))
	mux.Handle("/api/v1/web/swagger/", httpSwagger.Handler(
		httpSwagger.URL("/api/v1/web/swagger/doc.json"),
	))
	mux.Handle("/api/v1/mobile/swagger/", httpSwagger.Handler(
		httpSwagger.URL("/api/v1/mobile/swagger/doc.json"),
	))
	mux.Handle("/api/v1/admin/swagger/", httpSwagger.Handler(
		httpSwagger.URL("/api/v1/admin/swagger/doc.json"),
	))

	// --- SSO: WEB ---
	mux.HandleFunc("GET /api/v1/web/sso/login", ssoH.Login)
	mux.HandleFunc("GET /api/v1/web/sso/callback", ssoH.Callback)
	mux.HandleFunc("POST /api/v1/web/sso/logout", ssoH.Logout)

	// --- SSO: MOBILE ---
	mux.HandleFunc("GET /api/v1/mobile/sso/login", ssoH.Login)
	mux.HandleFunc("POST /api/v1/mobile/sso/exchange", ssoH.Exchange)
	mux.HandleFunc("POST /api/v1/mobile/sso/logout", ssoH.Logout)

	// --- USERS: public (no auth) ---
	for _, prefix := range []string{"web", "mobile"} {
		p := "/api/v1/" + prefix
		mux.HandleFunc("GET "+p+"/users/username-check", userH.CheckUsername)
		mux.HandleFunc("GET "+p+"/users/id/{id}", userH.GetUserProfileByID)
		mux.HandleFunc("GET "+p+"/users/{username}", userH.GetUserProfile)
	}

	// --- SUBSCRIPTIONS: protected ---
	for _, prefix := range []string{"web", "mobile"} {
		p := "/api/v1/" + prefix
		mux.Handle("POST "+p+"/subscriptions", ssoM.VerifySession(http.HandlerFunc(subscriptionH.ActivateSubscription)))
	}

	// --- USERS: protected (VerifySession middleware) ---
	for _, prefix := range []string{"web", "mobile"} {
		p := "/api/v1/" + prefix
		mux.Handle("POST "+p+"/users/me/profile/complete", ssoM.VerifySession(http.HandlerFunc(userH.CompleteProfile)))
		mux.Handle("PUT "+p+"/users/me/profile", ssoM.VerifySession(http.HandlerFunc(userH.UpdateProfile)))
		mux.Handle("GET "+p+"/users/me", ssoM.VerifySession(http.HandlerFunc(userH.GetMe)))
		mux.Handle("DELETE "+p+"/users/me", ssoM.VerifySession(http.HandlerFunc(userH.DeleteUser)))
		mux.Handle("PUT "+p+"/users/me/language", ssoM.VerifySession(http.HandlerFunc(userH.UpdateLanguage)))
		mux.Handle("POST "+p+"/users/me/avatar", ssoM.VerifySession(http.HandlerFunc(userH.UploadAvatar)))
		mux.Handle("DELETE "+p+"/users/me/avatar", ssoM.VerifySession(http.HandlerFunc(userH.RemoveAvatar)))
	}

	// --- RENT: public (no auth) ---
	for _, prefix := range []string{"web", "mobile"} {
		p := "/api/v1/" + prefix
		mux.HandleFunc("GET "+p+"/rent/categories", rentH.GetCategories)
		mux.HandleFunc("GET "+p+"/rent/listings", rentH.SearchListings)
		mux.HandleFunc("GET "+p+"/rent/listings/{id}", rentH.GetListing)
		mux.HandleFunc("GET "+p+"/rent/listings/{id}/slots", rentH.GetAvailableSlots)
		mux.HandleFunc("GET "+p+"/rent/listings/{id}/calendar", rentH.GetListingCalendar)
		mux.HandleFunc("GET "+p+"/rent/listings/{id}/reviews", rentH.GetListingReviews)
		mux.HandleFunc("GET "+p+"/rent/users/{userID}/reviews", rentH.GetUserReviews)
	}

	// --- RENT: protected (VerifySession middleware) ---
	for _, prefix := range []string{"web", "mobile"} {
		p := "/api/v1/" + prefix
		mux.Handle("POST "+p+"/rent/listings", ssoM.VerifySession(http.HandlerFunc(rentH.CreateListing)))
		mux.Handle("GET "+p+"/rent/listings/my", ssoM.VerifySession(http.HandlerFunc(rentH.GetMyListings)))
		mux.Handle("PUT "+p+"/rent/listings/{id}", ssoM.VerifySession(http.HandlerFunc(rentH.UpdateListing)))
		mux.Handle("DELETE "+p+"/rent/listings/{id}", ssoM.VerifySession(http.HandlerFunc(rentH.DeleteListing)))
		mux.Handle("POST "+p+"/rent/listings/{id}/pause", ssoM.VerifySession(http.HandlerFunc(rentH.PauseListing)))
		mux.Handle("POST "+p+"/rent/listings/{id}/resume", ssoM.VerifySession(http.HandlerFunc(rentH.ResumeListing)))
		mux.Handle("POST "+p+"/rent/listings/{id}/media/photo", ssoM.VerifySession(http.HandlerFunc(rentH.UploadListingPhoto)))
		mux.Handle("POST "+p+"/rent/listings/{id}/media/video/upload-url", ssoM.VerifySession(http.HandlerFunc(rentH.GetListingVideoUploadURL)))
		mux.Handle("POST "+p+"/rent/listings/{id}/media/video/confirm", ssoM.VerifySession(http.HandlerFunc(rentH.ConfirmListingVideoUpload)))
		mux.Handle("DELETE "+p+"/rent/listings/{id}/media/{mediaID}", ssoM.VerifySession(http.HandlerFunc(rentH.DeleteListingMedia)))
		mux.Handle("PUT "+p+"/rent/listings/{id}/media/photo/reorder", ssoM.VerifySession(http.HandlerFunc(rentH.ReorderListingPhotos)))
		mux.Handle("PUT "+p+"/rent/listings/{id}/media/video/reorder", ssoM.VerifySession(http.HandlerFunc(rentH.ReorderListingVideos)))
		mux.Handle("PUT "+p+"/rent/listings/{id}/availability", ssoM.VerifySession(http.HandlerFunc(rentH.SetAvailability)))
		mux.Handle("GET "+p+"/rent/listings/{id}/bookings", ssoM.VerifySession(http.HandlerFunc(rentH.GetListingBookings)))
		mux.Handle("POST "+p+"/rent/bookings", ssoM.VerifySession(http.HandlerFunc(rentH.CreateBooking)))
		mux.Handle("GET "+p+"/rent/bookings/as-renter", ssoM.VerifySession(http.HandlerFunc(rentH.GetRenterBookings)))
		mux.Handle("GET "+p+"/rent/bookings/as-owner", ssoM.VerifySession(http.HandlerFunc(rentH.GetOwnerBookings)))
		mux.Handle("GET "+p+"/rent/bookings/{id}", ssoM.VerifySession(http.HandlerFunc(rentH.GetBooking)))
		mux.Handle("POST "+p+"/rent/bookings/{id}/approve", ssoM.VerifySession(http.HandlerFunc(rentH.ApproveBooking)))
		mux.Handle("POST "+p+"/rent/bookings/{id}/reject", ssoM.VerifySession(http.HandlerFunc(rentH.RejectBooking)))
		mux.Handle("POST "+p+"/rent/bookings/{id}/cancel", ssoM.VerifySession(http.HandlerFunc(rentH.CancelBooking)))
		mux.Handle("POST "+p+"/rent/bookings/{id}/extension", ssoM.VerifySession(http.HandlerFunc(rentH.RequestExtension)))
		mux.Handle("POST "+p+"/rent/bookings/{id}/extension/approve", ssoM.VerifySession(http.HandlerFunc(rentH.ApproveExtension)))
		mux.Handle("POST "+p+"/rent/bookings/{id}/extension/reject", ssoM.VerifySession(http.HandlerFunc(rentH.RejectExtension)))
		mux.Handle("POST "+p+"/rent/bookings/{id}/no-show", ssoM.VerifySession(http.HandlerFunc(rentH.MarkNoShow)))
		mux.Handle("POST "+p+"/rent/bookings/{id}/reviews", ssoM.VerifySession(http.HandlerFunc(rentH.CreateReview)))
	}

	// --- NOTIFICATIONS: public (no auth) ---
	// vapid-public-key — web only (браузерные push-подписки)
	mux.HandleFunc("GET /api/v1/web/notifications/vapid-public-key", notificationH.GetVapidPublicKey)

	// --- NOTIFICATIONS: protected — общие (inbox + preferences) ---
	for _, prefix := range []string{"web", "mobile"} {
		p := "/api/v1/" + prefix
		mux.Handle("GET "+p+"/notifications", ssoM.VerifySession(http.HandlerFunc(notificationH.GetNotifications)))
		mux.Handle("POST "+p+"/notifications/mark-read", ssoM.VerifySession(http.HandlerFunc(notificationH.MarkAsRead)))
		mux.Handle("POST "+p+"/notifications/mark-all-read", ssoM.VerifySession(http.HandlerFunc(notificationH.MarkAllAsRead)))
		mux.Handle("GET "+p+"/notifications/unread-count", ssoM.VerifySession(http.HandlerFunc(notificationH.GetUnreadCount)))
		mux.Handle("GET "+p+"/notifications/preferences", ssoM.VerifySession(http.HandlerFunc(notificationH.GetPreferences)))
		mux.Handle("PUT "+p+"/notifications/preferences", ssoM.VerifySession(http.HandlerFunc(notificationH.UpdatePreferences)))
	}

	// --- NOTIFICATIONS: protected — web only (Web Push / VAPID) ---
	mux.Handle("POST /api/v1/web/notifications/web-push", ssoM.VerifySession(http.HandlerFunc(notificationH.RegisterWebPushSubscription)))
	mux.Handle("DELETE /api/v1/web/notifications/web-push/{id}", ssoM.VerifySession(http.HandlerFunc(notificationH.UnregisterWebPushSubscription)))

	// --- NOTIFICATIONS: protected — mobile only (FCM device tokens) ---
	mux.Handle("POST /api/v1/mobile/notifications/devices", ssoM.VerifySession(http.HandlerFunc(notificationH.RegisterDeviceToken)))
	mux.Handle("DELETE /api/v1/mobile/notifications/devices/{token}", ssoM.VerifySession(http.HandlerFunc(notificationH.UnregisterDeviceToken)))

	// --- CHAT: protected (all require auth) ---
	for _, prefix := range []string{"web", "mobile"} {
		p := "/api/v1/" + prefix
		mux.Handle("POST "+p+"/chat/conversations", ssoM.VerifySession(http.HandlerFunc(chatH.GetOrCreateConversation)))
		mux.Handle("GET "+p+"/chat/conversations", ssoM.VerifySession(http.HandlerFunc(chatH.GetConversations)))
		mux.Handle("GET "+p+"/chat/unread-count", ssoM.VerifySession(http.HandlerFunc(chatH.GetUnreadCount)))
		mux.Handle("GET "+p+"/chat/conversations/{id}/messages", ssoM.VerifySession(http.HandlerFunc(chatH.GetMessages)))
		mux.Handle("POST "+p+"/chat/conversations/{id}/messages", ssoM.VerifySession(http.HandlerFunc(chatH.SendMessage)))
		mux.Handle("POST "+p+"/chat/conversations/{id}/read", ssoM.VerifySession(http.HandlerFunc(chatH.MarkRead)))
		mux.Handle("DELETE "+p+"/chat/conversations/{id}/messages/{msgID}", ssoM.VerifySession(http.HandlerFunc(chatH.DeleteMessage)))
		mux.Handle("PATCH "+p+"/chat/conversations/{id}/messages/{msgID}", ssoM.VerifySession(http.HandlerFunc(chatH.EditMessage)))
		mux.Handle("POST "+p+"/chat/conversations/{id}/mute", ssoM.VerifySession(http.HandlerFunc(chatH.MuteConversation)))
		mux.Handle("DELETE "+p+"/chat/conversations/{id}/mute", ssoM.VerifySession(http.HandlerFunc(chatH.UnmuteConversation)))
		mux.Handle("POST "+p+"/chat/users/{userID}/block", ssoM.VerifySession(http.HandlerFunc(chatH.BlockUser)))
		mux.Handle("DELETE "+p+"/chat/users/{userID}/block", ssoM.VerifySession(http.HandlerFunc(chatH.UnblockUser)))
		mux.Handle("GET "+p+"/chat/users/blocked", ssoM.VerifySession(http.HandlerFunc(chatH.GetBlockedUsers)))
		// WebSocket: SSO middleware не может проксировать WS (он пишет в ResponseWriter),
		// поэтому WS хендлер сам читает токен из Authorization хедера через tokenFromRequest.
		mux.Handle("GET "+p+"/chat/conversations/{id}/ws", ssoM.VerifySession(http.HandlerFunc(chatH.StreamWS)))
	}

	// --- ADMIN: VerifySession + AdminOnly middleware ---
	admin := func(h http.HandlerFunc) http.Handler {
		return ssoM.VerifySession(AdminOnly(h))
	}
	mux.Handle("GET /api/v1/admin/users", admin(adminH.ListUsers))
	mux.Handle("GET /api/v1/admin/users/{id}", admin(adminH.GetUser))
	mux.Handle("PUT /api/v1/admin/users/{id}/block", admin(adminH.BlockUser))
	mux.Handle("PUT /api/v1/admin/users/{id}/unblock", admin(adminH.UnblockUser))
	mux.Handle("PUT /api/v1/admin/users/{id}/premium", admin(adminH.SetPremium))

	mux.Handle("GET /api/v1/admin/listings", admin(adminH.ListListings))
	mux.Handle("GET /api/v1/admin/listings/{id}", admin(adminH.GetListing))
	mux.Handle("DELETE /api/v1/admin/listings/{id}", admin(adminH.DeleteListing))

	mux.Handle("GET /api/v1/admin/bookings", admin(adminH.ListBookings))
	mux.Handle("GET /api/v1/admin/bookings/{id}", admin(adminH.GetBooking))

	mux.Handle("GET /api/v1/admin/reviews", admin(adminH.ListReviews))
	mux.Handle("DELETE /api/v1/admin/reviews/{id}", admin(adminH.DeleteReview))

	mux.Handle("GET /api/v1/admin/categories", admin(adminH.ListCategories))
	mux.Handle("GET /api/v1/admin/categories/{id}", admin(adminH.GetCategory))
	mux.Handle("POST /api/v1/admin/categories", admin(adminH.CreateCategory))
	mux.Handle("PUT /api/v1/admin/categories/{id}", admin(adminH.UpdateCategory))
	mux.Handle("POST /api/v1/admin/categories/{id}/migrate", admin(adminH.MigrateCategory))

	mux.Handle("GET /api/v1/admin/stats", admin(adminH.GetStats))

	var handler http.Handler = mux
	handler = RequestLog(log)(handler)
	handler = RequestID(handler)
	handler = CORS(allowedOrigins)(handler)
	return handler
}

// swaggerSpec возвращает handler, отдающий OpenAPI-спецификацию,
// отфильтрованную по клиентскому префиксу (/api/v1/web/ или /api/v1/mobile/).
func swaggerSpec(clientType string) http.HandlerFunc {
	// Swag хранит пути относительно basePath, т.е. без /api/v1
	prefix := "/" + clientType + "/"

	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := swag.ReadDoc()
		if err != nil {
			http.Error(w, "swagger spec not available", http.StatusNotFound)
			return
		}

		var spec map[string]any
		if err = json.Unmarshal([]byte(raw), &spec); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		// Оставляем только пути для данного клиента
		if paths, ok := spec["paths"].(map[string]any); ok {
			filtered := make(map[string]any, len(paths))
			for path, val := range paths {
				if strings.HasPrefix(path, prefix) {
					filtered[path] = val
				}
			}
			spec["paths"] = filtered
		}

		// Меняем title, чтобы в UI было понятно какой клиент открыт
		if info, ok := spec["info"].(map[string]any); ok {
			clientLabel := map[string]string{
				"web":    "Web",
				"mobile": "Mobile",
				"admin":  "Admin",
			}[clientType]
			if clientLabel == "" {
				clientLabel = clientType
			}
			info["title"] = info["title"].(string) + " · " + clientLabel
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(spec)
	}
}
