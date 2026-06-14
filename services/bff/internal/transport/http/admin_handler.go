package http

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	rentpb "github.com/GrabIt-org/grabit-backend/gen/rent"
	userpb "github.com/GrabIt-org/grabit-backend/gen/user"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ─── Swagger DTOs ─────────────────────────────────────────────────────────────

// AdminUserResp — запись пользователя в admin-панели.
type AdminUserResp struct {
	ID              string  `json:"id"               example:"550e8400-e29b-41d4-a716-446655440000"`
	KeycloakID      string  `json:"keycloak_id"      example:"f47ac10b-58cc-4372-a567-0e02b2c3d479"`
	Email           string  `json:"email"            example:"user@example.com"`
	Username        string  `json:"username"         example:"alex_92"`
	FirstName       string  `json:"first_name"       example:"Александр"`
	LastName        string  `json:"last_name"        example:"Беляев"`
	ProfileComplete bool    `json:"profile_complete" example:"true"`
	Blocked         bool    `json:"blocked"          example:"false"`
	CreatedAt       string  `json:"created_at"       example:"2024-01-15T10:30:00Z"`
	DeletedAt       *string `json:"deleted_at,omitempty"`
	BlockedAt       *string `json:"blocked_at,omitempty"`
}

// AdminListingResp — объявление в admin-панели.
type AdminListingResp struct {
	ListingID    string   `json:"listing_id"    example:"550e8400-e29b-41d4-a716-446655440001"`
	OwnerID      string   `json:"owner_id"      example:"550e8400-e29b-41d4-a716-446655440000"`
	Title        string   `json:"title"         example:"Велосипед горный"`
	PricePerHour float64  `json:"price_per_hour" example:"250.00"`
	Lat          *float64 `json:"lat"           example:"55.7558"`
	Lon          *float64 `json:"lon"           example:"37.6176"`
	Status       string   `json:"status"        example:"active"`
	AvgRating    float64  `json:"avg_rating"    example:"4.5"`
	ReviewCount  int32    `json:"review_count"  example:"12"`
	CreatedAt    string   `json:"created_at"    example:"2024-01-15T10:30:00Z"`
}

// AdminBookingResp — бронирование в admin-панели.
type AdminBookingResp struct {
	BookingID  string  `json:"booking_id"  example:"550e8400-e29b-41d4-a716-446655440002"`
	ListingID  string  `json:"listing_id"  example:"550e8400-e29b-41d4-a716-446655440001"`
	RenterID   string  `json:"renter_id"   example:"550e8400-e29b-41d4-a716-446655440000"`
	Status     string  `json:"status"      example:"active"`
	TotalPrice float64 `json:"total_price" example:"1500.00"`
	StartTime  string  `json:"start_time"  example:"2024-02-01T10:00:00Z"`
	EndTime    string  `json:"end_time"    example:"2024-02-01T16:00:00Z"`
	CreatedAt  string  `json:"created_at"  example:"2024-01-20T09:00:00Z"`
}

// AdminCategoryResp — категория с кол-вом объявлений.
type AdminCategoryResp struct {
	ID           int32  `json:"id"            example:"3"`
	ParentID     *int32 `json:"parent_id,omitempty" example:"1"`
	NameRu       string `json:"name_ru"       example:"Велосипеды"`
	NameEn       string `json:"name_en"       example:"Bicycles"`
	Slug         string `json:"slug"          example:"bicycles-1700000000"`
	SortOrder    int32  `json:"sort_order"    example:"10"`
	ListingCount int64  `json:"listing_count" example:"42"`
}

// AdminStatsResp — агрегированная статистика платформы.
type AdminStatsResp struct {
	TotalUsers       int64            `json:"total_users"        example:"1500"`
	NewUsers7d       int64            `json:"new_users_7d"       example:"47"`
	BlockedUsers     int64            `json:"blocked_users"      example:"3"`
	DeletedUsers     int64            `json:"deleted_users"      example:"12"`
	ListingsByStatus map[string]int64 `json:"listings_by_status"`
	BookingsByStatus map[string]int64 `json:"bookings_by_status"`
	TotalRevenue     float64          `json:"total_revenue"      example:"250000.00"`
	TotalReviews     int64            `json:"total_reviews"      example:"890"`
}

// AdminCreateCategoryReq — тело запроса создания категории.
type AdminCreateCategoryReq struct {
	NameRu    string `json:"name_ru"             example:"Электроника"`
	NameEn    string `json:"name_en"             example:"Electronics"`
	ParentID  *int32 `json:"parent_id,omitempty" example:"1"`
	SortOrder *int32 `json:"sort_order,omitempty" example:"5"`
}

// AdminUpdateCategoryReq — тело запроса обновления категории.
type AdminUpdateCategoryReq struct {
	NameRu string `json:"name_ru" example:"Электроника"`
	NameEn string `json:"name_en" example:"Electronics"`
}

// AdminMigrateCategoryReq — тело запроса миграции и удаления категории.
type AdminMigrateCategoryReq struct {
	ToID int32 `json:"to_id" example:"2"`
}

// AdminMigratedResp — результат миграции категории.
type AdminMigratedResp struct {
	MigratedCount int64 `json:"migrated_count" example:"15"`
}

// AdminIDResp — ответ с идентификатором.
type AdminIDResp struct {
	ID string `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// AdminReviewResp — отзыв в admin-панели.
type AdminReviewResp struct {
	ID         string `json:"id"          example:"550e8400-e29b-41d4-a716-446655440005"`
	BookingID  string `json:"booking_id"  example:"550e8400-e29b-41d4-a716-446655440002"`
	ListingID  string `json:"listing_id"  example:"550e8400-e29b-41d4-a716-446655440001"`
	AuthorID   string `json:"author_id"   example:"550e8400-e29b-41d4-a716-446655440000"`
	ReviewType string `json:"review_type" example:"renter_to_listing"`
	Rating     int32  `json:"rating"      example:"4"`
	Comment    string `json:"comment"     example:"Отличный велосипед!"`
	CreatedAt  string `json:"created_at"  example:"2024-03-01T12:00:00Z"`
}

// AdminSetPremiumReq — тело запроса управления подпиской.
type AdminSetPremiumReq struct {
	Plan string `json:"plan" example:"yearly"` // "weekly"|"monthly"|"quarterly"|"yearly"|"free"
}

// AdminSubscriptionResp — текущий статус подписки пользователя.
type AdminSubscriptionResp struct {
	SubscriptionTier      string  `json:"subscription_tier"       example:"premium"`
	SubscriptionExpiresAt *string `json:"subscription_expires_at,omitempty" example:"2025-03-01T00:00:00Z"`
}

// ─── Interfaces ───────────────────────────────────────────────────────────────

type AdminUserClient interface {
	GetUserProfileByID(ctx context.Context, userID string) (*userpb.PublicUserResponse, error)
	AdminGetUserRecord(ctx context.Context, id string) (*userpb.AdminUserRecord, error)
	AdminListUsers(ctx context.Context, limit, offset int32) (*userpb.AdminListUsersResponse, error)
	AdminBlockUser(ctx context.Context, id string) error
	AdminUnblockUser(ctx context.Context, id string) error
	AdminGetUserStats(ctx context.Context) (*userpb.AdminUserStatsResponse, error)
	AdminSetPremium(ctx context.Context, id, plan string) (*userpb.SubscriptionResponse, error)
}

type AdminRentClient interface {
	AdminGetListing(ctx context.Context, listingID string) (*rentpb.ListingResponse, error)
	AdminListListings(ctx context.Context, limit, offset int32) (*rentpb.AdminListListingsResponse, error)
	AdminGetBooking(ctx context.Context, bookingID string) (*rentpb.BookingResponse, error)
	AdminListBookings(ctx context.Context, limit, offset int32, status *string) (*rentpb.AdminListBookingsResponse, error)
	AdminGetCategoriesWithCount(ctx context.Context) (*rentpb.AdminCategoriesWithCountResponse, error)
	AdminCreateCategory(ctx context.Context, req *rentpb.AdminCategoryRequest) (*rentpb.AdminCategoryWithCount, error)
	AdminUpdateCategory(ctx context.Context, req *rentpb.AdminUpdateCategoryRequest) (*rentpb.AdminCategoryWithCount, error)
	AdminMigrateAndDeleteCategory(ctx context.Context, fromID, toID int32) (*rentpb.AdminMigrateCategoryResponse, error)
	AdminGetRentStats(ctx context.Context) (*rentpb.AdminRentStatsResponse, error)
	AdminDeleteListing(ctx context.Context, listingID string) error
	AdminPauseUserListings(ctx context.Context, userID string) (int64, error)
	AdminCancelUserBookings(ctx context.Context, userID string) (int64, error)
	AdminListReviews(ctx context.Context, limit, offset int32) (*rentpb.AdminListReviewsResponse, error)
	AdminDeleteReview(ctx context.Context, reviewID string) error
}

type AdminKeycloakClient interface {
	DisableUser(ctx context.Context, keycloakUserID string) error
	EnableUser(ctx context.Context, keycloakUserID string) error
}

type SessionKiller interface {
	DeleteUserSessions(ctx context.Context, userID string) error
}

// ─── Handler ──────────────────────────────────────────────────────────────────

type AdminHandler struct {
	log        *slog.Logger
	userClient AdminUserClient
	rentClient AdminRentClient
	kcClient   AdminKeycloakClient
	sessions   SessionKiller
}

func NewAdminHandler(log *slog.Logger, userClient AdminUserClient, rentClient AdminRentClient, kcClient AdminKeycloakClient, sessions SessionKiller) *AdminHandler {
	return &AdminHandler{log: log, userClient: userClient, rentClient: rentClient, kcClient: kcClient, sessions: sessions}
}

// parseListParams разбирает _start/_end из query (формат ra-data-simple-rest).
// Возвращает limit, offset и end-индекс для Content-Range.
func parseListParams(r *http.Request) (limit, offset, end int32) {
	start := int32(0)
	endVal := int32(10)
	if s := r.URL.Query().Get("_start"); s != "" {
		if v, err := strconv.ParseInt(s, 10, 32); err == nil {
			start = int32(v)
		}
	}
	if e := r.URL.Query().Get("_end"); e != "" {
		if v, err := strconv.ParseInt(e, 10, 32); err == nil {
			endVal = int32(v)
		}
	}
	lim := endVal - start
	if lim < 1 {
		lim = 10
	}
	return lim, start, endVal
}

// ─── Users ────────────────────────────────────────────────────────────────────

// ListUsers godoc
//
//	@Summary		Список пользователей (admin)
//	@Description	Возвращает постранично всех пользователей платформы включая удалённых и заблокированных. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Param			_start	query		int				false	"Начальный индекс (включительно)"	default(0)
//	@Param			_end	query		int				false	"Конечный индекс (не включительно)"	default(10)
//	@Success		200		{array}		AdminUserResp	"Массив пользователей"
//	@Failure		401		{object}	ErrorResponse
//	@Failure		403		{object}	ErrorResponse	"Не admin"
//	@Failure		500		{object}	ErrorResponse
//	@Router			/admin/users [get]
func (h *AdminHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	limit, offset, end := parseListParams(r)
	resp, err := h.userClient.AdminListUsers(r.Context(), limit, offset)
	if err != nil {
		h.grpcErr(w, "AdminListUsers", err)
		return
	}
	writeAdminList(w, "users", int(offset), int(end), resp.Total, resp.Users)
}

// GetUser godoc
//
//	@Summary		Пользователь по ID (admin)
//	@Description	Возвращает публичный профиль пользователя по его внутреннему UUID. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Param			id	path		string			true	"Внутренний UUID пользователя"
//	@Success		200	{object}	AdminUserResp
//	@Failure		401	{object}	ErrorResponse
//	@Failure		403	{object}	ErrorResponse
//	@Failure		404	{object}	ErrorResponse
//	@Failure		500	{object}	ErrorResponse
//	@Router			/admin/users/{id} [get]
func (h *AdminHandler) GetUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	user, err := h.userClient.GetUserProfileByID(r.Context(), id)
	if err != nil {
		h.grpcErr(w, "GetUserProfileByID", err)
		return
	}
	writeAdminOne(w, http.StatusOK, user)
}

// BlockUser godoc
//
//	@Summary		Заблокировать пользователя (admin)
//	@Description	Устанавливает blocked_at в БД и отключает аккаунт в Keycloak. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Param			id	path		string		true	"Внутренний UUID пользователя"
//	@Success		200	{object}	AdminIDResp
//	@Failure		401	{object}	ErrorResponse
//	@Failure		403	{object}	ErrorResponse
//	@Failure		404	{object}	ErrorResponse
//	@Failure		500	{object}	ErrorResponse
//	@Router			/admin/users/{id}/block [put]
func (h *AdminHandler) BlockUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	// Получаем keycloak_id для Keycloak Admin API.
	rec, err := h.userClient.AdminGetUserRecord(r.Context(), id)
	if err != nil {
		h.grpcErr(w, "AdminGetUserRecord", err)
		return
	}
	// Блокируем в БД.
	if err = h.userClient.AdminBlockUser(r.Context(), id); err != nil {
		h.grpcErr(w, "AdminBlockUser", err)
		return
	}
	// Удаляем все активные сессии из Redis — пользователь вылетит немедленно.
	if err = h.sessions.DeleteUserSessions(r.Context(), id); err != nil {
		h.log.Warn("DeleteUserSessions failed", "user_id", id, "error", err)
	}
	// Отключаем в Keycloak (ошибка некритична — DB и Redis уже заблокировали).
	if kcErr := h.kcClient.DisableUser(r.Context(), rec.KeycloakId); kcErr != nil {
		h.log.Warn("DisableUser in Keycloak failed", "user_id", id, "error", kcErr)
	}
	// Паузим объявления и отменяем брони в фоне — некритичные операции.
	go func() {
		if _, err := h.rentClient.AdminPauseUserListings(context.Background(), id); err != nil {
			h.log.Warn("AdminPauseUserListings failed on block", "user_id", id, "error", err)
		}
	}()
	go func() {
		if _, err := h.rentClient.AdminCancelUserBookings(context.Background(), id); err != nil {
			h.log.Warn("AdminCancelUserBookings failed on block", "user_id", id, "error", err)
		}
	}()
	writeAdminOne(w, http.StatusOK, map[string]string{"id": id})
}

// UnblockUser godoc
//
//	@Summary		Разблокировать пользователя (admin)
//	@Description	Сбрасывает blocked_at в БД и включает аккаунт в Keycloak. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Param			id	path		string		true	"Внутренний UUID пользователя"
//	@Success		200	{object}	AdminIDResp
//	@Failure		401	{object}	ErrorResponse
//	@Failure		403	{object}	ErrorResponse
//	@Failure		404	{object}	ErrorResponse
//	@Failure		500	{object}	ErrorResponse
//	@Router			/admin/users/{id}/unblock [put]
func (h *AdminHandler) UnblockUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	rec, err := h.userClient.AdminGetUserRecord(r.Context(), id)
	if err != nil {
		h.grpcErr(w, "AdminGetUserRecord", err)
		return
	}
	if err = h.userClient.AdminUnblockUser(r.Context(), id); err != nil {
		h.grpcErr(w, "AdminUnblockUser", err)
		return
	}
	if kcErr := h.kcClient.EnableUser(r.Context(), rec.KeycloakId); kcErr != nil {
		h.log.Warn("EnableUser in Keycloak failed", "user_id", id, "error", kcErr)
	}
	writeAdminOne(w, http.StatusOK, map[string]string{"id": id})
}

// ─── Listings ─────────────────────────────────────────────────────────────────

// ListListings godoc
//
//	@Summary		Список объявлений (admin)
//	@Description	Возвращает все объявления всех статусов постранично. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Param			_start	query		int					false	"Начальный индекс"	default(0)
//	@Param			_end	query		int					false	"Конечный индекс"	default(10)
//	@Success		200		{array}		AdminListingResp
//	@Failure		401		{object}	ErrorResponse
//	@Failure		403		{object}	ErrorResponse
//	@Failure		500		{object}	ErrorResponse
//	@Router			/admin/listings [get]
func (h *AdminHandler) ListListings(w http.ResponseWriter, r *http.Request) {
	limit, offset, end := parseListParams(r)
	resp, err := h.rentClient.AdminListListings(r.Context(), limit, offset)
	if err != nil {
		h.grpcErr(w, "AdminListListings", err)
		return
	}
	writeAdminList(w, "listings", int(offset), int(end), resp.Total, resp.Listings)
}

// GetListing godoc
//
//	@Summary		Объявление по ID (admin)
//	@Description	Возвращает объявление по UUID включая удалённые. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Param			id	path		string				true	"UUID объявления"
//	@Success		200	{object}	AdminListingResp
//	@Failure		401	{object}	ErrorResponse
//	@Failure		403	{object}	ErrorResponse
//	@Failure		404	{object}	ErrorResponse
//	@Failure		500	{object}	ErrorResponse
//	@Router			/admin/listings/{id} [get]
func (h *AdminHandler) GetListing(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	l, err := h.rentClient.AdminGetListing(r.Context(), id)
	if err != nil {
		h.grpcErr(w, "AdminGetListing", err)
		return
	}
	writeAdminOne(w, http.StatusOK, l)
}

// ─── Bookings ─────────────────────────────────────────────────────────────────

// ListBookings godoc
//
//	@Summary		Список бронирований (admin)
//	@Description	Возвращает все бронирования постранично с опциональной фильтрацией по статусу. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Param			_start	query		int					false	"Начальный индекс"	default(0)
//	@Param			_end	query		int					false	"Конечный индекс"	default(10)
//	@Param			status	query		string				false	"Фильтр по статусу"	Enums(pending,approved,active,completed,cancelled,rejected,no_show)
//	@Success		200		{array}		AdminBookingResp
//	@Failure		401		{object}	ErrorResponse
//	@Failure		403		{object}	ErrorResponse
//	@Failure		500		{object}	ErrorResponse
//	@Router			/admin/bookings [get]
func (h *AdminHandler) ListBookings(w http.ResponseWriter, r *http.Request) {
	limit, offset, end := parseListParams(r)
	var statusFilter *string
	if s := r.URL.Query().Get("status"); s != "" {
		statusFilter = &s
	}
	resp, err := h.rentClient.AdminListBookings(r.Context(), limit, offset, statusFilter)
	if err != nil {
		h.grpcErr(w, "AdminListBookings", err)
		return
	}
	writeAdminList(w, "bookings", int(offset), int(end), resp.Total, resp.Bookings)
}

// GetBooking godoc
//
//	@Summary		Бронирование по ID (admin)
//	@Description	Возвращает бронирование по UUID без проверки владельца. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Param			id	path		string				true	"UUID бронирования"
//	@Success		200	{object}	AdminBookingResp
//	@Failure		401	{object}	ErrorResponse
//	@Failure		403	{object}	ErrorResponse
//	@Failure		404	{object}	ErrorResponse
//	@Failure		500	{object}	ErrorResponse
//	@Router			/admin/bookings/{id} [get]
func (h *AdminHandler) GetBooking(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b, err := h.rentClient.AdminGetBooking(r.Context(), id)
	if err != nil {
		h.grpcErr(w, "AdminGetBooking", err)
		return
	}
	writeAdminOne(w, http.StatusOK, b)
}

// ─── Categories ───────────────────────────────────────────────────────────────

// ListCategories godoc
//
//	@Summary		Список категорий с кол-вом объявлений (admin)
//	@Description	Возвращает все категории с количеством активных объявлений. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Success		200	{array}		AdminCategoryResp
//	@Failure		401	{object}	ErrorResponse
//	@Failure		403	{object}	ErrorResponse
//	@Failure		500	{object}	ErrorResponse
//	@Router			/admin/categories [get]
func (h *AdminHandler) ListCategories(w http.ResponseWriter, r *http.Request) {
	resp, err := h.rentClient.AdminGetCategoriesWithCount(r.Context())
	if err != nil {
		h.grpcErr(w, "AdminGetCategoriesWithCount", err)
		return
	}
	total := int64(len(resp.Categories))
	writeAdminList(w, "categories", 0, int(total), total, resp.Categories)
}

// GetCategory godoc
//
//	@Summary		Категория по ID (admin)
//	@Description	Возвращает одну категорию с количеством объявлений по целочисленному ID. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Param			id	path		int					true	"ID категории (SERIAL)"
//	@Success		200	{object}	AdminCategoryResp
//	@Failure		400	{object}	ErrorResponse
//	@Failure		401	{object}	ErrorResponse
//	@Failure		403	{object}	ErrorResponse
//	@Failure		404	{object}	ErrorResponse
//	@Failure		500	{object}	ErrorResponse
//	@Router			/admin/categories/{id} [get]
func (h *AdminHandler) GetCategory(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	idVal, err := strconv.ParseInt(idStr, 10, 32)
	if err != nil {
		writeAdminOne(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	id := int32(idVal)
	resp, err := h.rentClient.AdminGetCategoriesWithCount(r.Context())
	if err != nil {
		h.grpcErr(w, "AdminGetCategory", err)
		return
	}
	for _, c := range resp.Categories {
		if c.Id == id {
			writeAdminOne(w, http.StatusOK, c)
			return
		}
	}
	writeAdminOne(w, http.StatusNotFound, map[string]string{"error": "not found"})
}

// CreateCategory godoc
//
//	@Summary		Создать категорию (admin)
//	@Description	Создаёт новую категорию. Slug генерируется автоматически из name_ru. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		AdminCreateCategoryReq	true	"Данные категории"
//	@Success		201		{object}	AdminCategoryResp
//	@Failure		400		{object}	ErrorResponse
//	@Failure		401		{object}	ErrorResponse
//	@Failure		403		{object}	ErrorResponse
//	@Failure		500		{object}	ErrorResponse
//	@Router			/admin/categories [post]
func (h *AdminHandler) CreateCategory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		NameRu    string `json:"name_ru"`
		NameEn    string `json:"name_en"`
		ParentID  *int32 `json:"parent_id"`
		SortOrder *int32 `json:"sort_order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAdminOne(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	cat, err := h.rentClient.AdminCreateCategory(r.Context(), &rentpb.AdminCategoryRequest{
		NameRu:    body.NameRu,
		NameEn:    body.NameEn,
		ParentId:  body.ParentID,
		SortOrder: body.SortOrder,
	})
	if err != nil {
		h.grpcErr(w, "AdminCreateCategory", err)
		return
	}
	writeAdminOne(w, http.StatusCreated, cat)
}

// UpdateCategory godoc
//
//	@Summary		Переименовать категорию (admin)
//	@Description	Обновляет название категории на русском и английском. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Accept			json
//	@Produce		json
//	@Param			id		path		int						true	"ID категории"
//	@Param			body	body		AdminUpdateCategoryReq	true	"Новые названия"
//	@Success		200		{object}	AdminCategoryResp
//	@Failure		400		{object}	ErrorResponse
//	@Failure		401		{object}	ErrorResponse
//	@Failure		403		{object}	ErrorResponse
//	@Failure		404		{object}	ErrorResponse
//	@Failure		500		{object}	ErrorResponse
//	@Router			/admin/categories/{id} [put]
func (h *AdminHandler) UpdateCategory(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	idVal, err := strconv.ParseInt(idStr, 10, 32)
	if err != nil {
		writeAdminOne(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	var body struct {
		NameRu string `json:"name_ru"`
		NameEn string `json:"name_en"`
	}
	if err = json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAdminOne(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	cat, err := h.rentClient.AdminUpdateCategory(r.Context(), &rentpb.AdminUpdateCategoryRequest{
		Id:     int32(idVal),
		NameRu: body.NameRu,
		NameEn: body.NameEn,
	})
	if err != nil {
		h.grpcErr(w, "AdminUpdateCategory", err)
		return
	}
	writeAdminOne(w, http.StatusOK, cat)
}

// MigrateCategory godoc
//
//	@Summary		Мигрировать и удалить категорию (admin)
//	@Description	Атомарно переносит все объявления из категории from_id в to_id, затем удаляет from_id. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Accept			json
//	@Produce		json
//	@Param			id		path		int						true	"ID удаляемой категории"
//	@Param			body	body		AdminMigrateCategoryReq	true	"ID целевой категории"
//	@Success		200		{object}	AdminMigratedResp
//	@Failure		400		{object}	ErrorResponse
//	@Failure		401		{object}	ErrorResponse
//	@Failure		403		{object}	ErrorResponse
//	@Failure		404		{object}	ErrorResponse
//	@Failure		500		{object}	ErrorResponse
//	@Router			/admin/categories/{id}/migrate [post]
func (h *AdminHandler) MigrateCategory(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	idVal, err := strconv.ParseInt(idStr, 10, 32)
	if err != nil {
		writeAdminOne(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	var body struct {
		ToID int32 `json:"to_id"`
	}
	if err = json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAdminOne(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	result, err := h.rentClient.AdminMigrateAndDeleteCategory(r.Context(), int32(idVal), body.ToID)
	if err != nil {
		h.grpcErr(w, "AdminMigrateAndDeleteCategory", err)
		return
	}
	writeAdminOne(w, http.StatusOK, result)
}

// ─── Stats ────────────────────────────────────────────────────────────────────

// GetStats godoc
//
//	@Summary		Статистика платформы (admin)
//	@Description	Возвращает агрегированную статистику: пользователи, объявления, бронирования, выручка, отзывы. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Success		200	{object}	AdminStatsResp
//	@Failure		401	{object}	ErrorResponse
//	@Failure		403	{object}	ErrorResponse
//	@Failure		500	{object}	ErrorResponse
//	@Router			/admin/stats [get]
func (h *AdminHandler) GetStats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	userStatsCh := make(chan *userpb.AdminUserStatsResponse, 1)
	rentStatsCh := make(chan *rentpb.AdminRentStatsResponse, 1)
	errCh := make(chan error, 2)

	go func() {
		s, err := h.userClient.AdminGetUserStats(ctx)
		if err != nil {
			errCh <- err
			return
		}
		userStatsCh <- s
	}()
	go func() {
		s, err := h.rentClient.AdminGetRentStats(ctx)
		if err != nil {
			errCh <- err
			return
		}
		rentStatsCh <- s
	}()

	var userStats *userpb.AdminUserStatsResponse
	var rentStats *rentpb.AdminRentStatsResponse
	for i := 0; i < 2; i++ {
		select {
		case err := <-errCh:
			h.log.Error("AdminGetStats", "error", err)
			writeAdminOne(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
			return
		case s := <-userStatsCh:
			userStats = s
		case s := <-rentStatsCh:
			rentStats = s
		}
	}

	writeAdminOne(w, http.StatusOK, map[string]any{
		"total_users":        userStats.TotalUsers,
		"new_users_7d":       userStats.NewUsers_7D,
		"blocked_users":      userStats.BlockedUsers,
		"deleted_users":      userStats.DeletedUsers,
		"listings_by_status": rentStats.ListingsByStatus,
		"bookings_by_status": rentStats.BookingsByStatus,
		"total_revenue":      rentStats.TotalRevenue,
		"total_reviews":      rentStats.TotalReviews,
	})
}

// ─── Listings (moderation) ────────────────────────────────────────────────────

// DeleteListing godoc
//
//	@Summary		Удалить объявление (admin)
//	@Description	Мягко удаляет объявление и каскадно отменяет его pending/approved бронирования. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Param			id	path		string		true	"UUID объявления"
//	@Success		200	{object}	AdminIDResp
//	@Failure		401	{object}	ErrorResponse
//	@Failure		403	{object}	ErrorResponse
//	@Failure		404	{object}	ErrorResponse
//	@Failure		500	{object}	ErrorResponse
//	@Router			/admin/listings/{id} [delete]
func (h *AdminHandler) DeleteListing(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.rentClient.AdminDeleteListing(r.Context(), id); err != nil {
		h.grpcErr(w, "AdminDeleteListing", err)
		return
	}
	writeAdminOne(w, http.StatusOK, map[string]string{"id": id})
}

// ─── Reviews (moderation) ─────────────────────────────────────────────────────

// ListReviews godoc
//
//	@Summary		Список отзывов (admin)
//	@Description	Возвращает все отзывы с пагинацией в формате ra-data-simple-rest. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Param			_start	query		int	false	"Смещение (0-based)"
//	@Param			_end	query		int	false	"Конец диапазона"
//	@Success		200		{array}		AdminReviewResp
//	@Failure		401		{object}	ErrorResponse
//	@Failure		403		{object}	ErrorResponse
//	@Failure		500		{object}	ErrorResponse
//	@Router			/admin/reviews [get]
func (h *AdminHandler) ListReviews(w http.ResponseWriter, r *http.Request) {
	limit, offset, endIdx := parseListParams(r)
	resp, err := h.rentClient.AdminListReviews(r.Context(), limit, offset)
	if err != nil {
		h.grpcErr(w, "AdminListReviews", err)
		return
	}
	items := make([]AdminReviewResp, 0, len(resp.Reviews))
	for _, rv := range resp.Reviews {
		items = append(items, AdminReviewResp{
			ID:         rv.ReviewId,
			BookingID:  rv.BookingId,
			ListingID:  rv.ListingId,
			AuthorID:   rv.AuthorId,
			ReviewType: rv.ReviewType,
			Rating:     rv.Rating,
			Comment:    rv.Comment,
			CreatedAt:  rv.CreatedAt.AsTime().UTC().Format(time.RFC3339),
		})
	}
	writeAdminList(w, "reviews", int(offset), int(endIdx), resp.Total, items)
}

// DeleteReview godoc
//
//	@Summary		Удалить отзыв (admin)
//	@Description	Удаляет отзыв и пересчитывает рейтинг объявления. Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Produce		json
//	@Param			id	path		string		true	"UUID отзыва"
//	@Success		200	{object}	AdminIDResp
//	@Failure		401	{object}	ErrorResponse
//	@Failure		403	{object}	ErrorResponse
//	@Failure		404	{object}	ErrorResponse
//	@Failure		500	{object}	ErrorResponse
//	@Router			/admin/reviews/{id} [delete]
func (h *AdminHandler) DeleteReview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.rentClient.AdminDeleteReview(r.Context(), id); err != nil {
		h.grpcErr(w, "AdminDeleteReview", err)
		return
	}
	writeAdminOne(w, http.StatusOK, map[string]string{"id": id})
}

// ─── Premium management ───────────────────────────────────────────────────────

// SetPremium godoc
//
//	@Summary		Управление подпиской пользователя (admin)
//	@Description	Устанавливает или снимает premium-подписку. plan: "weekly"|"monthly"|"quarterly"|"yearly"|"free". Требует роль grabit-admin.
//	@Tags			admin
//	@Security		CookieAuth
//	@Accept			json
//	@Produce		json
//	@Param			id		path		string				true	"Внутренний UUID пользователя"
//	@Param			body	body		AdminSetPremiumReq	true	"Plan"
//	@Success		200		{object}	AdminSubscriptionResp
//	@Failure		400		{object}	ErrorResponse
//	@Failure		401		{object}	ErrorResponse
//	@Failure		403		{object}	ErrorResponse
//	@Failure		404		{object}	ErrorResponse
//	@Failure		500		{object}	ErrorResponse
//	@Router			/admin/users/{id}/premium [put]
func (h *AdminHandler) SetPremium(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body AdminSetPremiumReq
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Plan == "" {
		writeAdminOne(w, http.StatusBadRequest, map[string]string{"error": "plan is required"})
		return
	}
	resp, err := h.userClient.AdminSetPremium(r.Context(), id, body.Plan)
	if err != nil {
		h.grpcErr(w, "AdminSetPremium", err)
		return
	}
	sub := AdminSubscriptionResp{SubscriptionTier: resp.SubscriptionTier}
	if resp.SubscriptionExpiresAt != nil {
		t := resp.SubscriptionExpiresAt.AsTime().UTC().Format(time.RFC3339)
		sub.SubscriptionExpiresAt = &t
	}
	writeAdminOne(w, http.StatusOK, sub)
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func (h *AdminHandler) grpcErr(w http.ResponseWriter, op string, err error) {
	h.log.Error(op+" failed", "error", err)
	st, _ := status.FromError(err)
	switch st.Code() {
	case codes.NotFound:
		writeAdminOne(w, http.StatusNotFound, map[string]string{"error": st.Message()})
	case codes.InvalidArgument:
		writeAdminOne(w, http.StatusBadRequest, map[string]string{"error": st.Message()})
	default:
		writeAdminOne(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

// AdminOnly проверяет наличие роли grabit-admin в JWT-payload.
// Запускается после VerifySession — токен уже валиден, Authorization: Bearer установлен.
func AdminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		token := strings.TrimPrefix(auth, "Bearer ")
		if token == auth {
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}

		parts := strings.Split(token, ".")
		if len(parts) != 3 {
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}

		payload, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}

		var claims struct {
			RealmAccess struct {
				Roles []string `json:"roles"`
			} `json:"realm_access"`
		}
		if err = json.Unmarshal(payload, &claims); err != nil {
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}

		for _, role := range claims.RealmAccess.Roles {
			if role == "grabit-admin" {
				next.ServeHTTP(w, r)
				return
			}
		}

		http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
	})
}

// writeAdminList пишет ответ в формате ra-data-simple-rest:
// сырой JSON-массив + заголовок Content-Range: resource start-end/total.
func writeAdminList(w http.ResponseWriter, resource string, start, end int, total int64, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Range")
	w.Header().Set("Content-Range", fmt.Sprintf("%s %d-%d/%d", resource, start, end, total))
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(data)
}

// writeAdminOne пишет сырой JSON-объект (без envelope).
func writeAdminOne(w http.ResponseWriter, statusCode int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(data)
}
