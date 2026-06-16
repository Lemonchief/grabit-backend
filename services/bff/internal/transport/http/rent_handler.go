package http

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	chatpb "github.com/GrabIt-org/grabit-backend/gen/chat"
	pb "github.com/GrabIt-org/grabit-backend/gen/rent"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ─── RentClient interface ─────────────────────────────────────────────────────

type RentClient interface {
	// Public
	GetCategories(ctx context.Context, req *pb.GetCategoriesRequest) (*pb.GetCategoriesResponse, error)
	GetListing(ctx context.Context, listingID, lang string) (*pb.ListingResponse, error)
	SearchListings(ctx context.Context, req *pb.SearchListingsRequest) (*pb.SearchListingsResponse, error)
	GetAvailableSlots(ctx context.Context, listingID, date string) (*pb.GetAvailableSlotsResponse, error)
	GetListingCalendar(ctx context.Context, listingID string, year, month int32) (*pb.GetListingCalendarResponse, error)
	GetListingReviews(ctx context.Context, req *pb.GetListingReviewsRequest) (*pb.GetReviewsResponse, error)
	GetUserReviews(ctx context.Context, req *pb.GetUserReviewsRequest) (*pb.GetReviewsResponse, error)
	// Protected
	CreateListing(ctx context.Context, token string, req *pb.CreateListingRequest) (*pb.ListingResponse, error)
	UpdateListing(ctx context.Context, token string, req *pb.UpdateListingRequest) (*pb.ListingResponse, error)
	DeleteListing(ctx context.Context, token, listingID string) error
	GetMyListings(ctx context.Context, token string, req *pb.GetMyListingsRequest) (*pb.SearchListingsResponse, error)
	PauseListing(ctx context.Context, token, listingID, lang string) (*pb.ListingResponse, error)
	ResumeListing(ctx context.Context, token, listingID, lang string) (*pb.ListingResponse, error)

	UploadListingPhoto(ctx context.Context, token string, req *pb.UploadListingPhotoRequest) (*pb.UploadListingMediaResponse, error)
	GetListingVideoUploadURL(ctx context.Context, token, listingID string) (*pb.GetListingVideoUploadURLResponse, error)
	ConfirmListingVideoUpload(ctx context.Context, token string, req *pb.ConfirmListingVideoUploadRequest) (*pb.UploadListingMediaResponse, error)
	DeleteListingMedia(ctx context.Context, token, mediaID string) error
	ReorderListingMedia(ctx context.Context, token string, req *pb.ReorderListingMediaRequest) error

	SetAvailability(ctx context.Context, token string, req *pb.SetAvailabilityRequest) error

	CreateBooking(ctx context.Context, token string, req *pb.CreateBookingRequest) (*pb.BookingResponse, error)
	GetBooking(ctx context.Context, token, bookingID string) (*pb.BookingResponse, error)
	GetRenterBookings(ctx context.Context, token string, req *pb.GetRenterBookingsRequest) (*pb.GetBookingsResponse, error)
	GetOwnerBookings(ctx context.Context, token string, req *pb.GetOwnerBookingsRequest) (*pb.GetBookingsResponse, error)
	GetListingBookings(ctx context.Context, token string, req *pb.GetListingBookingsRequest) (*pb.GetBookingsResponse, error)

	ApproveBooking(ctx context.Context, token, bookingID string) (*pb.BookingResponse, error)
	RejectBooking(ctx context.Context, token string, req *pb.RejectBookingRequest) (*pb.BookingResponse, error)
	CancelBooking(ctx context.Context, token string, req *pb.CancelBookingRequest) (*pb.BookingResponse, error)
	RequestExtension(ctx context.Context, token, bookingID, newEndTime string) (*pb.BookingExtensionResponse, error)
	ApproveExtension(ctx context.Context, token, bookingID string) (*pb.BookingResponse, error)
	RejectExtension(ctx context.Context, token, bookingID string) (*pb.BookingExtensionResponse, error)
	MarkNoShow(ctx context.Context, token, bookingID string) (*pb.BookingResponse, error)

	CreateReview(ctx context.Context, token string, req *pb.CreateReviewRequest) (*pb.ReviewResponse, error)
}

// RentHandler реализует все HTTP-обработчики для /rent/ маршрутов.
// ChatAttacher — минимальный интерфейс для вызова AttachBooking из RentHandler.
type ChatAttacher interface {
	AttachBooking(ctx context.Context, token string, req *chatpb.AttachBookingRequest) (*chatpb.ConversationResponse, error)
}

type RentHandler struct {
	log  *slog.Logger
	rent RentClient
	chat ChatAttacher // опционально: nil-safe
}

func NewRentHandler(log *slog.Logger, rent RentClient) *RentHandler {
	return &RentHandler{log: log, rent: rent}
}

func (h *RentHandler) WithChat(chat ChatAttacher) *RentHandler {
	h.chat = chat
	return h
}

// ─── Request DTOs ─────────────────────────────────────────────────────────────

type CreateListingReq struct {
	Title        string             `json:"title"                   example:"Велосипед Trek"`
	Description  string             `json:"description"             example:"Горный велосипед, размер L"`
	CategoryID   int32              `json:"category_id"             example:"10"`
	PricePerHour float64            `json:"price_per_hour"          example:"150.00"`
	Quantity     int32              `json:"quantity"                example:"1"`
	BufferHours  *int32             `json:"buffer_hours"            example:"1"`
	Lat          *float64           `json:"lat"                     example:"55.7558"`
	Lon          *float64           `json:"lon"                     example:"37.6173"`
	Address      *string            `json:"address"                 example:"Москва, ул. Арбат, 1"`
	Attributes   []AttributeItemReq `json:"attributes"`
}

type AttributeItemReq struct {
	Key   string `json:"key"   example:"frame_size"`
	Value string `json:"value" example:"L"`
}

type UpdateListingReq struct {
	Title        *string            `json:"title"                   example:"Велосипед Trek XL"`
	Description  *string            `json:"description"             example:"Горный велосипед, размер XL"`
	CategoryID   *int32             `json:"category_id"             example:"10"`
	PricePerHour *float64           `json:"price_per_hour"          example:"175.00"`
	Quantity     *int32             `json:"quantity"                example:"2"`
	BufferHours  *int32             `json:"buffer_hours"            example:"1"`
	Lat          *float64           `json:"lat"                     example:"55.7558"`
	Lon          *float64           `json:"lon"                     example:"37.6173"`
	Address      *string            `json:"address"                 example:"Москва, ул. Арбат, 1"`
	Attributes   []AttributeItemReq `json:"attributes"`
}

type SetAvailabilityReq struct {
	Periods []AvailabilityPeriodReq `json:"periods"`
}

type AvailabilityPeriodReq struct {
	ValidFrom    string             `json:"valid_from"    example:"2026-04-10"`
	ValidUntil   string             `json:"valid_until"   example:"2026-12-31"`
	WeekdayHours map[string][]int32 `json:"weekday_hours" swaggertype:"object"`
}

type CreateBookingReq struct {
	ListingID string `json:"listing_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Quantity  int32  `json:"quantity"   example:"1"`
	StartTime string `json:"start_time" example:"2026-06-15T10:00:00Z"`
	EndTime   string `json:"end_time"   example:"2026-06-15T12:00:00Z"`
}

type RequestExtensionReq struct {
	NewEndTime string `json:"new_end_time" example:"2026-06-15T15:00:00Z"`
}

type CreateReviewReq struct {
	ReviewType string  `json:"review_type"        example:"renter_to_listing"`
	Rating     int32   `json:"rating"             example:"5"`
	Comment    *string `json:"comment"            example:"Отличный велосипед!"`
}

type RejectBookingReq struct {
	Reason *string `json:"reason"           example:"Уже сдано другому арендатору"`
}

type CancelBookingReq struct {
	Reason *string `json:"reason"           example:"Планы изменились"`
}

// ─── Response DTOs ────────────────────────────────────────────────────────────

type CategoryShortResp struct {
	ID   int32  `json:"id"   example:"10"`
	Name string `json:"name" example:"Велосипеды"`
}

type CategoryResp struct {
	ID        int32  `json:"id"                  example:"10"`
	ParentID  *int32 `json:"parent_id"           example:"5"`
	Name      string `json:"name"                example:"Велосипеды"`
	Slug      string `json:"slug"                example:"bicycles"`
	SortOrder int32  `json:"sort_order"          example:"1"`
}

type GetCategoriesResp struct {
	Categories []CategoryResp `json:"categories"`
}

type ListingMediaResp struct {
	ID        string `json:"id"         example:"770e8400-e29b-41d4-a716-446655440000"`
	URL       string `json:"url"        example:"https://media.grab-it.ru/listings/abc.jpg"`
	MediaType string `json:"media_type" example:"photo"`
	SortOrder int32  `json:"sort_order" example:"1"`
}

type ListingAttributeResp struct {
	Key   string `json:"key"   example:"frame_size"`
	Value string `json:"value" example:"L"`
}

type ListingResp struct {
	ListingID      string                 `json:"listing_id"          example:"550e8400-e29b-41d4-a716-446655440000"`
	OwnerID        string                 `json:"owner_id"            example:"660e8400-e29b-41d4-a716-446655440001"`
	Title          string                 `json:"title"               example:"Велосипед Trek"`
	Description    string                 `json:"description"         example:"Горный велосипед, размер L"`
	Category       CategoryResp           `json:"category"`
	PricePerHour   float64                `json:"price_per_hour"      example:"150.00"`
	Quantity       int32                  `json:"quantity"            example:"1"`
	BufferHours    int32                  `json:"buffer_hours"        example:"1"`
	Lat            *float64               `json:"lat"                 example:"55.7558"`
	Lon            *float64               `json:"lon"                 example:"37.6173"`
	Address        *string                `json:"address"             example:"Москва, ул. Арбат, 1"`
	Status         string                 `json:"status"              example:"active"`
	AvgRating      float64                `json:"avg_rating"          example:"4.8"`
	ReviewCount    int32                  `json:"review_count"        example:"12"`
	OwnerIsPremium bool                   `json:"owner_is_premium"    example:"false"`
	Media          []ListingMediaResp     `json:"media"`
	Attributes     []ListingAttributeResp `json:"attributes"`
	CreatedAt      string                 `json:"created_at"          example:"2024-01-15T10:30:00Z"`
	UpdatedAt      string                 `json:"updated_at"          example:"2024-01-20T14:00:00Z"`
	AvailableFrom  *string                `json:"available_from"      example:"2026-06-15"`
	AvailableUntil *string                `json:"available_until"     example:"2026-12-31"`
}

type ListingSummaryResp struct {
	ListingID      string             `json:"listing_id"          example:"550e8400-e29b-41d4-a716-446655440000"`
	OwnerID        string             `json:"owner_id"            example:"660e8400-e29b-41d4-a716-446655440001"`
	Title          string             `json:"title"               example:"Велосипед Trek"`
	Category       CategoryShortResp  `json:"category"`
	PricePerHour   float64            `json:"price_per_hour"      example:"150.00"`
	Address        *string            `json:"address"             example:"Москва, ул. Арбат, 1"`
	Lat            *float64           `json:"lat"                 example:"55.7558"`
	Lon            *float64           `json:"lon"                 example:"37.6176"`
	Status         string             `json:"status"              example:"active"`
	AvgRating      float64            `json:"avg_rating"          example:"4.8"`
	ReviewCount    int32              `json:"review_count"        example:"12"`
	OwnerIsPremium bool               `json:"owner_is_premium"    example:"false"`
	Media          []ListingMediaResp `json:"media"`
	CreatedAt      string             `json:"created_at"          example:"2024-01-15T10:30:00Z"`
}

type SearchListingsResp struct {
	Items    []ListingSummaryResp `json:"items"`
	Total    int64                `json:"total"     example:"42"`
	Page     int32                `json:"page"      example:"1"`
	PageSize int32                `json:"page_size" example:"20"`
}

type UploadMediaResp struct {
	MediaID   string `json:"media_id"   example:"770e8400-e29b-41d4-a716-446655440000"`
	URL       string `json:"url"        example:"https://media.grab-it.ru/listing-media/abc.jpg"`
	MediaType string `json:"media_type" example:"photo"`
	SortOrder int32  `json:"sort_order" example:"1"`
}

type VideoUploadURLResp struct {
	UploadURL string `json:"upload_url" example:"https://media.grab-it.ru/listing-media/550e8400.../abc123.mp4?X-Amz-Signature=..."`
	ObjectKey string `json:"object_key" example:"550e8400-e29b-41d4-a716-446655440000/abc123-def456.mp4"`
}

type ConfirmVideoUploadReq struct {
	ObjectKey string `json:"object_key" example:"550e8400-e29b-41d4-a716-446655440000/abc123-def456.mp4"`
	SortOrder int32  `json:"sort_order" example:"1"`
}

type MediaReorderItemReq struct {
	MediaID   string `json:"media_id"   example:"770e8400-e29b-41d4-a716-446655440000"`
	SortOrder int32  `json:"sort_order" example:"1"`
}

type AvailableSlotsResp struct {
	Date           string  `json:"date"            example:"2026-06-15"`
	AvailableHours []int32 `json:"available_hours"`
}

type CalendarDayResp struct {
	Date        string `json:"date"                  example:"2026-06-15"`
	Utilization *int32 `json:"utilization" example:"30"`
}

type ListingCalendarResp struct {
	ListingID string            `json:"listing_id"`
	Year      int32             `json:"year"  example:"2026"`
	Month     int32             `json:"month" example:"6"`
	Days      []CalendarDayResp `json:"days"`
}

type BookingExtensionResp struct {
	ID         string `json:"id"           example:"770e8400-e29b-41d4-a716-446655440099"`
	BookingID  string `json:"booking_id"   example:"550e8400-e29b-41d4-a716-446655440000"`
	NewEndTime string `json:"new_end_time" example:"2026-06-15T15:00:00Z"`
	Status     string `json:"status"       example:"pending"`
	CreatedAt  string `json:"created_at"   example:"2026-06-14T10:00:00Z"`
	UpdatedAt  string `json:"updated_at"   example:"2026-06-14T10:00:00Z"`
}

type BookingResp struct {
	BookingID        string                `json:"booking_id"                   example:"550e8400-e29b-41d4-a716-446655440000"`
	ListingID        string                `json:"listing_id"                   example:"550e8400-e29b-41d4-a716-446655440001"`
	RenterID         string                `json:"renter_id"                    example:"660e8400-e29b-41d4-a716-446655440002"`
	Quantity         int32                 `json:"quantity"                     example:"1"`
	StartTime        string                `json:"start_time"                   example:"2026-06-15T10:00:00Z"`
	EndTime          string                `json:"end_time"                     example:"2026-06-15T12:00:00Z"`
	Status           string                `json:"status"                       example:"pending"`
	CancelledBy      *string               `json:"cancelled_by"                 example:"renter"`
	TotalPrice       float64               `json:"total_price"                  example:"300.00"`
	RenterIsPremium  bool                  `json:"renter_is_premium"            example:"false"`
	HasMyReview      bool                  `json:"has_my_review"                example:"false"`
	CreatedAt        string                `json:"created_at"                   example:"2026-05-20T08:00:00Z"`
	UpdatedAt        string                `json:"updated_at"                   example:"2026-05-20T08:00:00Z"`
	PendingExtension *BookingExtensionResp `json:"pending_extension"`
}

type BookingListingInfoResp struct {
	ListingID      string  `json:"listing_id"     example:"550e8400-e29b-41d4-a716-446655440001"`
	OwnerID        string  `json:"owner_id"       example:"660e8400-e29b-41d4-a716-446655440002"`
	Title          string  `json:"title"          example:"Велосипед горный Trek"`
	PricePerHour   float64 `json:"price_per_hour" example:"150.00"`
	Address        *string `json:"address"           example:"Москва, ул. Арбат, 1"`
	Status         string  `json:"status"         example:"active"`
	AvgRating      float64 `json:"avg_rating"     example:"4.8"`
	ReviewCount    int32   `json:"review_count"   example:"12"`
	CoverURL       *string `json:"cover_url"        example:"https://media.grab-it.ru/listing-media/abc.jpg"`
	OwnerIsPremium bool    `json:"owner_is_premium" example:"false"`
}

type BookingListItemResp struct {
	BookingID       string                 `json:"booking_id"              example:"550e8400-e29b-41d4-a716-446655440000"`
	RenterID        string                 `json:"renter_id"               example:"660e8400-e29b-41d4-a716-446655440002"`
	Quantity        int32                  `json:"quantity"                example:"1"`
	StartTime       string                 `json:"start_time"              example:"2026-06-15T10:00:00Z"`
	EndTime         string                 `json:"end_time"                example:"2026-06-15T12:00:00Z"`
	Status          string                 `json:"status"                  example:"pending"`
	CancelledBy     *string                `json:"cancelled_by"            example:"renter"`
	TotalPrice      float64                `json:"total_price"             example:"300.00"`
	RenterIsPremium bool                   `json:"renter_is_premium"       example:"false"`
	HasMyReview     bool                   `json:"has_my_review"           example:"false"`
	CreatedAt       string                 `json:"created_at"              example:"2026-05-20T08:00:00Z"`
	UpdatedAt       string                 `json:"updated_at"              example:"2026-05-20T08:00:00Z"`
	Listing         BookingListingInfoResp `json:"listing"`
}

type GetBookingsResp struct {
	Items    []BookingListItemResp `json:"items"`
	Total    int64                 `json:"total"     example:"5"`
	Page     int32                 `json:"page"      example:"1"`
	PageSize int32                 `json:"page_size" example:"20"`
}

type ReviewResp struct {
	ReviewID        string  `json:"review_id"           example:"550e8400-e29b-41d4-a716-446655440000"`
	BookingID       string  `json:"booking_id"          example:"550e8400-e29b-41d4-a716-446655440001"`
	ListingID       string  `json:"listing_id"          example:"550e8400-e29b-41d4-a716-446655440002"`
	AuthorID        string  `json:"author_id"           example:"660e8400-e29b-41d4-a716-446655440003"`
	TargetID        *string `json:"target_id"           example:"660e8400-e29b-41d4-a716-446655440004"`
	ReviewType      string  `json:"review_type"         example:"renter_to_listing"`
	Rating          int32   `json:"rating"              example:"5"`
	Comment         string  `json:"comment"             example:"Отличный велосипед!"`
	AuthorIsPremium bool    `json:"author_is_premium"   example:"false"`
	CreatedAt       string  `json:"created_at"          example:"2026-05-20T08:00:00Z"`
}

type GetReviewsResp struct {
	Items    []ReviewResp `json:"items"`
	Total    int64        `json:"total"     example:"10"`
	Page     int32        `json:"page"      example:"1"`
	PageSize int32        `json:"page_size" example:"20"`
}

// ─── Categories ───────────────────────────────────────────────────────────────

// GetCategories godoc
// @Summary      Список категорий
// @Tags         Rent/Categories
// @Produce      json
// @Param        parent_id  query  int     false  "ID родительской категории"
// @Param        lang       query  string  false  "Язык названий: ru (по умолчанию) или en"  Enums(ru,en)
// @Success      200  {object}  APIResponse{data=GetCategoriesResp}
// @Failure      500  {object}  ErrorResponse
// @Router       /web/rent/categories [get]
// @Router       /mobile/rent/categories [get]
func (h *RentHandler) GetCategories(w http.ResponseWriter, r *http.Request) {
	req := &pb.GetCategoriesRequest{}
	if q := r.URL.Query().Get("parent_id"); q != "" {
		v, err := strconv.Atoi(q)
		if err == nil {
			v32 := int32(v)
			req.ParentId = &v32
		}
	}
	lang := langFromRequest(r)
	req.Lang = &lang
	resp, err := h.rent.GetCategories(r.Context(), req)
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toGetCategoriesResp(resp))
}

// ─── Listings ─────────────────────────────────────────────────────────────────

// CreateListing godoc
// @Summary      Создать объявление
// @Tags         Rent/Listings
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        lang  query  string           false  "Язык названия категории: ru (по умолчанию) или en"  Enums(ru,en)
// @Param        body  body   CreateListingReq true   "Данные объявления"
// @Success      201  {object}  APIResponse{data=ListingResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Router       /web/rent/listings [post]
// @Router       /mobile/rent/listings [post]
func (h *RentHandler) CreateListing(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	lang := langFromRequest(r)
	var req CreateListingReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	pbReq := &pb.CreateListingRequest{
		Title:        req.Title,
		Description:  req.Description,
		CategoryId:   req.CategoryID,
		PricePerHour: req.PricePerHour,
		Quantity:     req.Quantity,
		BufferHours:  req.BufferHours,
		Lat:          req.Lat,
		Lon:          req.Lon,
		Address:      req.Address,
		Lang:         &lang,
	}
	for _, a := range req.Attributes {
		pbReq.Attributes = append(pbReq.Attributes, &pb.ListingAttribute{Key: a.Key, Value: a.Value})
	}

	resp, err := h.rent.CreateListing(r.Context(), token, pbReq)
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusCreated, toListingResp(resp))
}

// GetListing godoc
// @Summary      Получить объявление
// @Tags         Rent/Listings
// @Produce      json
// @Param        id    path   string  true   "ID объявления"
// @Param        lang  query  string  false  "Язык названия категории: ru (по умолчанию) или en"  Enums(ru,en)
// @Success      200  {object}  APIResponse{data=ListingResp}
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id} [get]
// @Router       /mobile/rent/listings/{id} [get]
func (h *RentHandler) GetListing(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	resp, err := h.rent.GetListing(r.Context(), id, langFromRequest(r))
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toListingResp(resp))
}

// UpdateListing godoc
// @Summary      Обновить объявление
// @Tags         Rent/Listings
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id    path   string           true   "ID объявления"
// @Param        lang  query  string           false  "Язык названия категории: ru (по умолчанию) или en"  Enums(ru,en)
// @Param        body  body   UpdateListingReq true   "Поля для обновления"
// @Success      200  {object}  APIResponse{data=ListingResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id} [put]
// @Router       /mobile/rent/listings/{id} [put]
func (h *RentHandler) UpdateListing(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	id := r.PathValue("id")
	lang := langFromRequest(r)
	var req UpdateListingReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	pbReq := &pb.UpdateListingRequest{
		ListingId:    id,
		Title:        req.Title,
		Description:  req.Description,
		CategoryId:   req.CategoryID,
		PricePerHour: req.PricePerHour,
		Quantity:     req.Quantity,
		BufferHours:  req.BufferHours,
		Lat:          req.Lat,
		Lon:          req.Lon,
		Address:      req.Address,
		Lang:         &lang,
	}
	for _, a := range req.Attributes {
		pbReq.Attributes = append(pbReq.Attributes, &pb.ListingAttribute{Key: a.Key, Value: a.Value})
	}

	resp, err := h.rent.UpdateListing(r.Context(), token, pbReq)
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toListingResp(resp))
}

// DeleteListing godoc
// @Summary      Удалить объявление
// @Tags         Rent/Listings
// @Security     BearerAuth
// @Produce      json
// @Param        id  path  string  true  "ID объявления"
// @Success      200  {object}  OKResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id} [delete]
// @Router       /mobile/rent/listings/{id} [delete]
func (h *RentHandler) DeleteListing(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	id := r.PathValue("id")
	if err := h.rent.DeleteListing(r.Context(), token, id); err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, nil)
}

// SearchListings godoc
// @Summary      Поиск объявлений
// @Tags         Rent/Listings
// @Produce      json
// @Param        query        query  string  false  "Полнотекстовый поиск"
// @Param        category_id  query  int     false  "ID категории"
// @Param        lat          query  number  false  "Широта"
// @Param        lon          query  number  false  "Долгота"
// @Param        radius_km    query  number  false  "Радиус поиска (км)"
// @Param        min_price    query  number  false  "Мин. цена/час"
// @Param        max_price    query  number  false  "Макс. цена/час"
// @Param        owner_id     query  string  false  "UUID владельца (фильтр по пользователю)"
// @Param        page         query  int     false  "Страница (по умолчанию 1)"
// @Param        page_size    query  int     false  "Размер страницы (по умолчанию 20)"
// @Param        lang         query  string  false  "Язык названия категории: ru (по умолчанию) или en"  Enums(ru,en)
// @Param        sort         query  string  false  "Сортировка: new|old|cheap|expensive|popular|highRating|lowRating (по умолчанию: new)"  Enums(new,old,cheap,expensive,popular,highRating,lowRating)
// @Success      200  {object}  APIResponse{data=SearchListingsResp}
// @Failure      400  {object}  ErrorResponse
// @Router       /web/rent/listings [get]
// @Router       /mobile/rent/listings [get]
func (h *RentHandler) SearchListings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	req := &pb.SearchListingsRequest{
		Page:     parseIntQ(q.Get("page"), 1),
		PageSize: parseIntQ(q.Get("page_size"), 20),
	}
	if v := q.Get("query"); v != "" {
		req.Query = &v
	}
	if v := q.Get("category_id"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			n32 := int32(n)
			req.CategoryId = &n32
		}
	}
	if v := parseFloat(q.Get("lat")); v != nil {
		req.Lat = v
	}
	if v := parseFloat(q.Get("lon")); v != nil {
		req.Lon = v
	}
	if v := parseFloat(q.Get("radius_km")); v != nil {
		req.RadiusKm = v
	}
	if v := parseFloat(q.Get("min_price")); v != nil {
		req.MinPrice = v
	}
	if v := parseFloat(q.Get("max_price")); v != nil {
		req.MaxPrice = v
	}
	if v := q.Get("owner_id"); v != "" {
		req.OwnerId = &v
	}
	req.Sort = q.Get("sort")
	lang := langFromRequest(r)
	req.Lang = &lang

	resp, err := h.rent.SearchListings(r.Context(), req)
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toSearchListingsResp(resp))
}

// GetMyListings godoc
// @Summary      Мои объявления
// @Tags         Rent/Listings
// @Security     BearerAuth
// @Produce      json
// @Param        status     query  string  false  "Фильтр по статусу (active | paused | deleted)"
// @Param        page       query  int     false  "Страница"
// @Param        page_size  query  int     false  "Размер страницы"
// @Param        lang       query  string  false  "Язык названия категории: ru (по умолчанию) или en"  Enums(ru,en)
// @Success      200  {object}  APIResponse{data=SearchListingsResp}
// @Failure      401  {object}  ErrorResponse
// @Router       /web/rent/listings/my [get]
// @Router       /mobile/rent/listings/my [get]
func (h *RentHandler) GetMyListings(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	q := r.URL.Query()
	req := &pb.GetMyListingsRequest{
		Page:     parseIntQ(q.Get("page"), 1),
		PageSize: parseIntQ(q.Get("page_size"), 20),
	}
	if v := q.Get("status"); v != "" {
		req.Status = &v
	}
	lang := langFromRequest(r)
	req.Lang = &lang
	resp, err := h.rent.GetMyListings(r.Context(), token, req)
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toSearchListingsResp(resp))
}

// PauseListing godoc
// @Summary      Приостановить объявление
// @Tags         Rent/Listings
// @Security     BearerAuth
// @Produce      json
// @Param        id    path   string  true   "ID объявления"
// @Param        lang  query  string  false  "Язык названия категории: ru (по умолчанию) или en"  Enums(ru,en)
// @Success      200  {object}  APIResponse{data=ListingResp}
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/pause [post]
// @Router       /mobile/rent/listings/{id}/pause [post]
func (h *RentHandler) PauseListing(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	resp, err := h.rent.PauseListing(r.Context(), token, r.PathValue("id"), langFromRequest(r))
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toListingResp(resp))
}

// ResumeListing godoc
// @Summary      Возобновить объявление
// @Tags         Rent/Listings
// @Security     BearerAuth
// @Produce      json
// @Param        id    path   string  true   "ID объявления"
// @Param        lang  query  string  false  "Язык названия категории: ru (по умолчанию) или en"  Enums(ru,en)
// @Success      200  {object}  APIResponse{data=ListingResp}
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/resume [post]
// @Router       /mobile/rent/listings/{id}/resume [post]
func (h *RentHandler) ResumeListing(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	resp, err := h.rent.ResumeListing(r.Context(), token, r.PathValue("id"), langFromRequest(r))
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toListingResp(resp))
}

// ─── Media ────────────────────────────────────────────────────────────────────

// UploadListingPhoto godoc
// @Summary      Загрузить фото объявления
// @Tags         Rent/Media
// @Security     BearerAuth
// @Accept       multipart/form-data
// @Produce      json
// @Param        id          path      string  true  "ID объявления"
// @Param        file        formData  file    true  "Файл (JPEG/PNG/WebP, макс 20MB)"
// @Param        sort_order  formData  int     true  "Порядковый номер (1..max_photos)"
// @Success      201  {object}  APIResponse{data=UploadMediaResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Failure      409  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/media/photo [post]
// @Router       /mobile/rent/listings/{id}/media/photo [post]
func (h *RentHandler) UploadListingPhoto(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	listingID := r.PathValue("id")

	const maxSize = 20 << 20 // 20 MB
	r.Body = http.MaxBytesReader(w, r.Body, maxSize)
	if err := r.ParseMultipartForm(maxSize); err != nil {
		writeError(w, http.StatusBadRequest, "file too large or invalid form (max 20MB)")
		return
	}

	sortOrderStr := r.FormValue("sort_order")
	sortOrderInt, err := strconv.Atoi(sortOrderStr)
	if err != nil || sortOrderInt < 1 {
		writeError(w, http.StatusBadRequest, "sort_order must be a positive integer")
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing file")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read file")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	resp, err := h.rent.UploadListingPhoto(ctx, token, &pb.UploadListingPhotoRequest{
		ListingId: listingID,
		Data:      data,
		SortOrder: int32(sortOrderInt),
	})
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusCreated, UploadMediaResp{MediaID: resp.MediaId, URL: resp.Url, MediaType: resp.MediaType, SortOrder: resp.SortOrder})
}

// GetListingVideoUploadURL godoc
// @Summary      Получить presigned URL для загрузки видео
// @Description  Шаг 1 из 3 при загрузке видео. Возвращает одноразовый presigned PUT URL (TTL 15 мин) и object_key.
// @Description
// @Description  Полный флоу загрузки видео:
// @Description  1. POST .../media/video/upload-url → получить { upload_url, object_key }
// @Description  2. PUT {upload_url} с телом файла и заголовком Content-Type: video/mp4 — напрямую в MinIO, без авторизации (подпись вшита в URL)
// @Description  3. POST .../media/video/confirm с { object_key, sort_order } → получить запись медиа
// @Tags         Rent/Media
// @Security     BearerAuth
// @Produce      json
// @Param        id  path  string  true  "ID объявления"
// @Success      200  {object}  APIResponse{data=VideoUploadURLResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/media/video/upload-url [post]
// @Router       /mobile/rent/listings/{id}/media/video/upload-url [post]
func (h *RentHandler) GetListingVideoUploadURL(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	listingID := r.PathValue("id")

	resp, err := h.rent.GetListingVideoUploadURL(r.Context(), token, listingID)
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, VideoUploadURLResp{UploadURL: resp.UploadUrl, ObjectKey: resp.ObjectKey})
}

// ConfirmListingVideoUpload godoc
// @Summary      Подтвердить загрузку видео в MinIO
// @Tags         Rent/Media
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "ID объявления"
// @Param        body  body  ConfirmVideoUploadReq  true  "object_key из шага upload-url и sort_order"
// @Success      201  {object}  APIResponse{data=UploadMediaResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Failure      409  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/media/video/confirm [post]
// @Router       /mobile/rent/listings/{id}/media/video/confirm [post]
func (h *RentHandler) ConfirmListingVideoUpload(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	listingID := r.PathValue("id")

	var body ConfirmVideoUploadReq
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ObjectKey == "" || body.SortOrder < 1 {
		writeError(w, http.StatusBadRequest, "object_key and sort_order required")
		return
	}

	resp, err := h.rent.ConfirmListingVideoUpload(r.Context(), token, &pb.ConfirmListingVideoUploadRequest{
		ListingId: listingID,
		ObjectKey: body.ObjectKey,
		SortOrder: body.SortOrder,
	})
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusCreated, UploadMediaResp{MediaID: resp.MediaId, URL: resp.Url, MediaType: resp.MediaType, SortOrder: resp.SortOrder})
}

// DeleteListingMedia godoc
// @Summary      Удалить медиафайл
// @Tags         Rent/Media
// @Security     BearerAuth
// @Produce      json
// @Param        id       path  string  true  "ID объявления"
// @Param        mediaID  path  string  true  "ID медиафайла"
// @Success      200  {object}  OKResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/media/{mediaID} [delete]
// @Router       /mobile/rent/listings/{id}/media/{mediaID} [delete]
func (h *RentHandler) DeleteListingMedia(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	mediaID := r.PathValue("mediaID")
	if err := h.rent.DeleteListingMedia(r.Context(), token, mediaID); err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, nil)
}

// ReorderListingPhotos godoc
// @Summary      Изменить порядок фотографий
// @Description  Полностью переопределяет sort_order для всех фотографий объявления.
// @Description  Необходимо передать все фотографии листинга с новыми sort_order.
// @Tags         Rent/Media
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id    path  string                 true  "ID объявления"
// @Param        body  body  []MediaReorderItemReq  true  "Новый порядок фотографий"
// @Success      204
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/media/photo/reorder [put]
// @Router       /mobile/rent/listings/{id}/media/photo/reorder [put]
func (h *RentHandler) ReorderListingPhotos(w http.ResponseWriter, r *http.Request) {
	h.reorderListingMedia(w, r, "photo")
}

// ReorderListingVideos godoc
// @Summary      Изменить порядок видео
// @Description  Полностью переопределяет sort_order для всех видео объявления.
// @Description  Необходимо передать все видео листинга с новыми sort_order.
// @Tags         Rent/Media
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id    path  string                 true  "ID объявления"
// @Param        body  body  []MediaReorderItemReq  true  "Новый порядок видео"
// @Success      204
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/media/video/reorder [put]
// @Router       /mobile/rent/listings/{id}/media/video/reorder [put]
func (h *RentHandler) ReorderListingVideos(w http.ResponseWriter, r *http.Request) {
	h.reorderListingMedia(w, r, "video")
}

func (h *RentHandler) reorderListingMedia(w http.ResponseWriter, r *http.Request, mediaType string) {
	token := tokenFromRequest(r)
	listingID := r.PathValue("id")

	var items []MediaReorderItemReq
	if err := json.NewDecoder(r.Body).Decode(&items); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	pbItems := make([]*pb.MediaReorderItem, 0, len(items))
	for _, it := range items {
		pbItems = append(pbItems, &pb.MediaReorderItem{MediaId: it.MediaID, SortOrder: it.SortOrder})
	}

	if err := h.rent.ReorderListingMedia(r.Context(), token, &pb.ReorderListingMediaRequest{
		ListingId: listingID,
		MediaType: mediaType,
		Items:     pbItems,
	}); err != nil {
		writeRentGRPCError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ─── Availability ─────────────────────────────────────────────────────────────

// SetAvailability godoc
// @Summary      Установить расписание доступности
// @Description  Полностью заменяет расписание объявления.
// @Description  Ключи weekday_hours: 1=пн, 2=вт, ..., 7=вс. Значения — список часов начала аренды (0–23).
// @Description  Пример тела запроса:
// @Description  {"periods":[{"valid_from":"2026-04-10","valid_until":"2026-12-31","weekday_hours":{"1":[9,10,11,14,15],"6":[10,11],"7":[10,11]}}]}
// @Tags         Rent/Availability
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id    path  string              true  "ID объявления"
// @Param        body  body  SetAvailabilityReq  true  "Периоды доступности"
// @Success      200  {object}  OKResponse
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/availability [put]
// @Router       /mobile/rent/listings/{id}/availability [put]
func (h *RentHandler) SetAvailability(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	id := r.PathValue("id")
	var req SetAvailabilityReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	pbReq := &pb.SetAvailabilityRequest{ListingId: id}
	for _, p := range req.Periods {
		period := &pb.AvailabilityPeriod{
			ValidFrom:    p.ValidFrom,
			ValidUntil:   p.ValidUntil,
			WeekdayHours: make(map[int32]*pb.HourList),
		}
		for wdStr, hours := range p.WeekdayHours {
			wd, err := strconv.Atoi(wdStr)
			if err != nil {
				continue
			}
			period.WeekdayHours[int32(wd)] = &pb.HourList{Hours: hours}
		}
		pbReq.Periods = append(pbReq.Periods, period)
	}

	if err := h.rent.SetAvailability(r.Context(), token, pbReq); err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, nil)
}

// GetAvailableSlots godoc
// @Summary      Доступные часы на день
// @Description  Возвращает список часов (0–23), в которые можно начать аренду в указанный день.
// @Tags         Rent/Availability
// @Produce      json
// @Param        id    path   string  true  "ID объявления"
// @Param        date  query  string  true  "Дата (YYYY-MM-DD)"  example("2026-06-15")
// @Success      200  {object}  APIResponse{data=AvailableSlotsResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/slots [get]
// @Router       /mobile/rent/listings/{id}/slots [get]
func (h *RentHandler) GetAvailableSlots(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	date := r.URL.Query().Get("date")
	if date == "" {
		writeError(w, http.StatusBadRequest, "date query parameter required")
		return
	}
	resp, err := h.rent.GetAvailableSlots(r.Context(), id, date)
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, AvailableSlotsResp{
		Date:           resp.Date,
		AvailableHours: resp.AvailableHours,
	})
}

// GetListingCalendar godoc
// @Summary      Загруженность объявления на месяц
// @Description  Возвращает процент занятых часов (0–100) для каждого дня месяца. Поле utilization отсутствует если день вне расписания.
// @Tags         Rent/Availability
// @Produce      json
// @Param        id     path   string  true  "ID объявления"
// @Param        year   query  int     true  "Год"               example(2026)
// @Param        month  query  int     true  "Месяц (1–12)"      example(6)
// @Success      200  {object}  APIResponse{data=ListingCalendarResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/calendar [get]
// @Router       /mobile/rent/listings/{id}/calendar [get]
func (h *RentHandler) GetListingCalendar(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	yearStr := r.URL.Query().Get("year")
	monthStr := r.URL.Query().Get("month")
	if yearStr == "" || monthStr == "" {
		writeError(w, http.StatusBadRequest, "year and month query parameters required")
		return
	}
	year, err := strconv.Atoi(yearStr)
	if err != nil || year < 2000 || year > 2100 {
		writeError(w, http.StatusBadRequest, "invalid year")
		return
	}
	month, err := strconv.Atoi(monthStr)
	if err != nil || month < 1 || month > 12 {
		writeError(w, http.StatusBadRequest, "invalid month")
		return
	}

	resp, err := h.rent.GetListingCalendar(r.Context(), id, int32(year), int32(month))
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}

	days := make([]CalendarDayResp, 0, len(resp.Days))
	for _, d := range resp.Days {
		days = append(days, CalendarDayResp{Date: d.Date, Utilization: d.Utilization})
	}
	writeSuccess(w, http.StatusOK, ListingCalendarResp{
		ListingID: resp.ListingId,
		Year:      resp.Year,
		Month:     resp.Month,
		Days:      days,
	})
}

// ─── Bookings ─────────────────────────────────────────────────────────────────

// CreateBooking godoc
// @Summary      Создать бронирование
// @Tags         Rent/Bookings
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        body  body  CreateBookingReq  true  "Данные бронирования"
// @Success      201  {object}  APIResponse{data=BookingResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      409  {object}  ErrorResponse  "Слот занят"
// @Router       /web/rent/bookings [post]
// @Router       /mobile/rent/bookings [post]
func (h *RentHandler) CreateBooking(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	var req CreateBookingReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	resp, err := h.rent.CreateBooking(r.Context(), token, &pb.CreateBookingRequest{
		ListingId: req.ListingID,
		Quantity:  req.Quantity,
		StartTime: req.StartTime,
		EndTime:   req.EndTime,
	})
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}

	// Привязываем бронь к диалогу (создаём диалог если не было).
	// Ошибку игнорируем — системное сообщение придёт через RabbitMQ consumer.
	if h.chat != nil {
		// Используем отдельный контекст: r.Context() отменяется когда хендлер завершается.
		bgCtx := context.WithoutCancel(r.Context())
		go func() {
			listing, err := h.rent.GetListing(bgCtx, req.ListingID, "ru")
			if err != nil {
				return
			}
			h.chat.AttachBooking(bgCtx, token, &chatpb.AttachBookingRequest{ //nolint:errcheck
				ListingId:    req.ListingID,
				RenterId:     resp.RenterId,
				OwnerId:      listing.OwnerId,
				BookingId:    resp.BookingId,
				ListingTitle: listing.Title,
			})
		}()
	}

	writeSuccess(w, http.StatusCreated, toBookingResp(resp))
}

// GetBooking godoc
// @Summary      Получить бронирование
// @Tags         Rent/Bookings
// @Security     BearerAuth
// @Produce      json
// @Param        id  path  string  true  "ID бронирования"
// @Success      200  {object}  APIResponse{data=BookingResp}
// @Failure      401  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/bookings/{id} [get]
// @Router       /mobile/rent/bookings/{id} [get]
func (h *RentHandler) GetBooking(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	resp, err := h.rent.GetBooking(r.Context(), token, r.PathValue("id"))
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toBookingResp(resp))
}

// GetRenterBookings godoc
// @Summary      Мои бронирования как арендатора
// @Tags         Rent/Bookings
// @Security     BearerAuth
// @Produce      json
// @Param        status     query  string  false  "Фильтр по статусу (pending | approved | rejected | active | completed | cancelled | no_show)"
// @Param        page       query  int     false  "Страница"
// @Param        page_size  query  int     false  "Размер страницы"
// @Success      200  {object}  APIResponse{data=GetBookingsResp}
// @Failure      401  {object}  ErrorResponse
// @Router       /web/rent/bookings/as-renter [get]
// @Router       /mobile/rent/bookings/as-renter [get]
func (h *RentHandler) GetRenterBookings(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	q := r.URL.Query()
	req := &pb.GetRenterBookingsRequest{
		Page:     parseIntQ(q.Get("page"), 1),
		PageSize: parseIntQ(q.Get("page_size"), 20),
	}
	if v := q.Get("status"); v != "" {
		req.Status = &v
	}
	resp, err := h.rent.GetRenterBookings(r.Context(), token, req)
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toGetBookingsResp(resp))
}

// GetOwnerBookings godoc
// @Summary      Бронирования моих объявлений
// @Tags         Rent/Bookings
// @Security     BearerAuth
// @Produce      json
// @Param        status     query  string  false  "Фильтр по статусу (pending | approved | rejected | active | completed | cancelled | no_show)"
// @Param        page       query  int     false  "Страница"
// @Param        page_size  query  int     false  "Размер страницы"
// @Success      200  {object}  APIResponse{data=GetBookingsResp}
// @Failure      401  {object}  ErrorResponse
// @Router       /web/rent/bookings/as-owner [get]
// @Router       /mobile/rent/bookings/as-owner [get]
func (h *RentHandler) GetOwnerBookings(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	q := r.URL.Query()
	req := &pb.GetOwnerBookingsRequest{
		Page:     parseIntQ(q.Get("page"), 1),
		PageSize: parseIntQ(q.Get("page_size"), 20),
	}
	if v := q.Get("status"); v != "" {
		req.Status = &v
	}
	resp, err := h.rent.GetOwnerBookings(r.Context(), token, req)
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toGetBookingsResp(resp))
}

// GetListingBookings godoc
// @Summary      Бронирования конкретного объявления
// @Tags         Rent/Bookings
// @Security     BearerAuth
// @Produce      json
// @Param        id         path   string  true   "ID объявления"
// @Param        status     query  string  false  "Фильтр по статусу (pending | approved | rejected | active | completed | cancelled | no_show)"
// @Param        page       query  int     false  "Страница"
// @Param        page_size  query  int     false  "Размер страницы"
// @Success      200  {object}  APIResponse{data=GetBookingsResp}
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/bookings [get]
// @Router       /mobile/rent/listings/{id}/bookings [get]
func (h *RentHandler) GetListingBookings(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	q := r.URL.Query()
	req := &pb.GetListingBookingsRequest{
		ListingId: r.PathValue("id"),
		Page:      parseIntQ(q.Get("page"), 1),
		PageSize:  parseIntQ(q.Get("page_size"), 20),
	}
	if v := q.Get("status"); v != "" {
		req.Status = &v
	}
	resp, err := h.rent.GetListingBookings(r.Context(), token, req)
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toGetBookingsResp(resp))
}

// ApproveBooking godoc
// @Summary      Одобрить бронирование
// @Tags         Rent/Bookings
// @Security     BearerAuth
// @Produce      json
// @Param        id  path  string  true  "ID бронирования"
// @Success      200  {object}  APIResponse{data=BookingResp}
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/bookings/{id}/approve [post]
// @Router       /mobile/rent/bookings/{id}/approve [post]
func (h *RentHandler) ApproveBooking(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	resp, err := h.rent.ApproveBooking(r.Context(), token, r.PathValue("id"))
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toBookingResp(resp))
}

// RejectBooking godoc
// @Summary      Отклонить бронирование
// @Tags         Rent/Bookings
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id    path  string           true   "ID бронирования"
// @Param        body  body  RejectBookingReq false  "Причина отклонения (необязательно)"
// @Success      200  {object}  APIResponse{data=BookingResp}
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/bookings/{id}/reject [post]
// @Router       /mobile/rent/bookings/{id}/reject [post]
func (h *RentHandler) RejectBooking(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	var req RejectBookingReq
	_ = json.NewDecoder(r.Body).Decode(&req)
	resp, err := h.rent.RejectBooking(r.Context(), token, &pb.RejectBookingRequest{
		BookingId: r.PathValue("id"),
		Reason:    req.Reason,
	})
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toBookingResp(resp))
}

// CancelBooking godoc
// @Summary      Отменить бронирование
// @Tags         Rent/Bookings
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id    path  string           true   "ID бронирования"
// @Param        body  body  CancelBookingReq false  "Причина отмены (необязательно)"
// @Success      200  {object}  APIResponse{data=BookingResp}
// @Failure      401  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/bookings/{id}/cancel [post]
// @Router       /mobile/rent/bookings/{id}/cancel [post]
func (h *RentHandler) CancelBooking(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	var req CancelBookingReq
	_ = json.NewDecoder(r.Body).Decode(&req)
	resp, err := h.rent.CancelBooking(r.Context(), token, &pb.CancelBookingRequest{
		BookingId: r.PathValue("id"),
		Reason:    req.Reason,
	})
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toBookingResp(resp))
}

// RequestExtension godoc
// @Summary      Запрос на продление аренды
// @Description  Арендатор запрашивает продление активной аренды. Владелец должен одобрить или отклонить.
// @Tags         Rent/Bookings
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id    path  string               true  "ID бронирования"
// @Param        body  body  RequestExtensionReq  true  "Новое время окончания"
// @Success      201  {object}  APIResponse{data=BookingExtensionResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Failure      409  {object}  ErrorResponse  "Запрос уже существует или слот занят"
// @Router       /web/rent/bookings/{id}/extension [post]
// @Router       /mobile/rent/bookings/{id}/extension [post]
func (h *RentHandler) RequestExtension(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	var req RequestExtensionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	resp, err := h.rent.RequestExtension(r.Context(), token, r.PathValue("id"), req.NewEndTime)
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusCreated, toBookingExtensionResp(resp))
}

// ApproveExtension godoc
// @Summary      Одобрить продление аренды
// @Description  Владелец одобряет pending-запрос на продление.
// @Tags         Rent/Bookings
// @Security     BearerAuth
// @Produce      json
// @Param        id  path  string  true  "ID бронирования"
// @Success      200  {object}  APIResponse{data=BookingResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse  "Нет pending-запроса на продление"
// @Failure      409  {object}  ErrorResponse  "Слот уже занят"
// @Router       /web/rent/bookings/{id}/extension/approve [post]
// @Router       /mobile/rent/bookings/{id}/extension/approve [post]
func (h *RentHandler) ApproveExtension(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	resp, err := h.rent.ApproveExtension(r.Context(), token, r.PathValue("id"))
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toBookingResp(resp))
}

// RejectExtension godoc
// @Summary      Отклонить продление аренды
// @Description  Владелец отклоняет pending-запрос на продление.
// @Tags         Rent/Bookings
// @Security     BearerAuth
// @Produce      json
// @Param        id  path  string  true  "ID бронирования"
// @Success      200  {object}  APIResponse{data=BookingExtensionResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse  "Нет pending-запроса на продление"
// @Router       /web/rent/bookings/{id}/extension/reject [post]
// @Router       /mobile/rent/bookings/{id}/extension/reject [post]
func (h *RentHandler) RejectExtension(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	resp, err := h.rent.RejectExtension(r.Context(), token, r.PathValue("id"))
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toBookingExtensionResp(resp))
}

// MarkNoShow godoc
// @Summary      Отметить неявку арендатора
// @Description  Доступно owner-у в первые 60 минут после начала аренды (статус active).
// @Tags         Rent/Bookings
// @Security     BearerAuth
// @Produce      json
// @Param        id  path  string  true  "ID бронирования"
// @Success      200  {object}  APIResponse{data=BookingResp}
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Failure      409  {object}  ErrorResponse  "Бронирование не активно или прошло 60 минут"
// @Router       /web/rent/bookings/{id}/no-show [post]
// @Router       /mobile/rent/bookings/{id}/no-show [post]
func (h *RentHandler) MarkNoShow(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	resp, err := h.rent.MarkNoShow(r.Context(), token, r.PathValue("id"))
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toBookingResp(resp))
}

// ─── Reviews ──────────────────────────────────────────────────────────────────

// CreateReview godoc
// @Summary      Оставить отзыв
// @Tags         Rent/Reviews
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id    path  string          true  "ID бронирования"
// @Param        body  body  CreateReviewReq true  "Данные отзыва"
// @Success      201  {object}  APIResponse{data=ReviewResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Failure      409  {object}  ErrorResponse  "Отзыв уже оставлен"
// @Router       /web/rent/bookings/{id}/reviews [post]
// @Router       /mobile/rent/bookings/{id}/reviews [post]
func (h *RentHandler) CreateReview(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	var req CreateReviewReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	pbReq := &pb.CreateReviewRequest{
		BookingId:  r.PathValue("id"),
		ReviewType: req.ReviewType,
		Rating:     req.Rating,
		Comment:    req.Comment,
	}
	resp, err := h.rent.CreateReview(r.Context(), token, pbReq)
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusCreated, toReviewResp(resp))
}

// GetListingReviews godoc
// @Summary      Отзывы об объявлении
// @Tags         Rent/Reviews
// @Produce      json
// @Param        id         path   string  true   "ID объявления"
// @Param        page       query  int     false  "Страница"
// @Param        page_size  query  int     false  "Размер страницы"
// @Param        sort       query  string  false  "Сортировка: new|old|high|low (default: new)"  Enums(new,old,high,low)
// @Param        rating     query  []int   false  "Фильтр по рейтингу (1-5, multi)" collectionFormat(multi)
// @Success      200  {object}  APIResponse{data=GetReviewsResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/listings/{id}/reviews [get]
// @Router       /mobile/rent/listings/{id}/reviews [get]
func (h *RentHandler) GetListingReviews(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	resp, err := h.rent.GetListingReviews(r.Context(), &pb.GetListingReviewsRequest{
		ListingId:    r.PathValue("id"),
		Page:         parseIntQ(q.Get("page"), 1),
		PageSize:     parseIntQ(q.Get("page_size"), 20),
		Sort:         q.Get("sort"),
		RatingFilter: parseIntSliceQ(q["rating"]),
	})
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toGetReviewsResp(resp))
}

// GetUserReviews godoc
// @Summary      Отзывы о пользователе
// @Tags         Rent/Reviews
// @Produce      json
// @Param        userID     path   string  true   "ID пользователя (UUID)"
// @Param        page       query  int     false  "Страница"
// @Param        page_size  query  int     false  "Размер страницы"
// @Param        sort       query  string  false  "Сортировка: new|old|high|low (default: new)"  Enums(new,old,high,low)
// @Param        rating     query  []int   false  "Фильтр по рейтингу (1-5, multi)" collectionFormat(multi)
// @Success      200  {object}  APIResponse{data=GetReviewsResp}
// @Failure      400  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/rent/users/{userID}/reviews [get]
// @Router       /mobile/rent/users/{userID}/reviews [get]
func (h *RentHandler) GetUserReviews(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	resp, err := h.rent.GetUserReviews(r.Context(), &pb.GetUserReviewsRequest{
		UserId:       r.PathValue("userID"),
		Page:         parseIntQ(q.Get("page"), 1),
		PageSize:     parseIntQ(q.Get("page_size"), 20),
		Sort:         q.Get("sort"),
		RatingFilter: parseIntSliceQ(q["rating"]),
	})
	if err != nil {
		writeRentGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, toGetReviewsResp(resp))
}

// ─── Proto → DTO mappers ──────────────────────────────────────────────────────

func toCategoryResp(c *pb.CategoryResponse) CategoryResp {
	return CategoryResp{
		ID:        c.Id,
		ParentID:  c.ParentId,
		Name:      c.Name,
		Slug:      c.Slug,
		SortOrder: c.SortOrder,
	}
}

func toGetCategoriesResp(resp *pb.GetCategoriesResponse) GetCategoriesResp {
	r := GetCategoriesResp{Categories: make([]CategoryResp, 0, len(resp.Categories))}
	for _, c := range resp.Categories {
		r.Categories = append(r.Categories, toCategoryResp(c))
	}
	return r
}

func toListingResp(l *pb.ListingResponse) ListingResp {
	r := ListingResp{
		ListingID:      l.ListingId,
		OwnerID:        l.OwnerId,
		Title:          l.Title,
		Description:    l.Description,
		Category:       toCategoryResp(l.Category),
		PricePerHour:   l.PricePerHour,
		Quantity:       l.Quantity,
		BufferHours:    l.BufferHours,
		Lat:            l.Lat,
		Lon:            l.Lon,
		Address:        l.Address,
		Status:         l.Status,
		AvgRating:      l.AvgRating,
		ReviewCount:    l.ReviewCount,
		OwnerIsPremium: l.OwnerIsPremium,
		AvailableFrom:  l.AvailableFrom,
		AvailableUntil: l.AvailableUntil,
		Media:          make([]ListingMediaResp, 0, len(l.Media)),
		Attributes:     make([]ListingAttributeResp, 0, len(l.Attributes)),
	}
	for _, m := range l.Media {
		r.Media = append(r.Media, ListingMediaResp{
			ID: m.Id, URL: m.Url, MediaType: m.MediaType, SortOrder: m.SortOrder,
		})
	}
	for _, a := range l.Attributes {
		r.Attributes = append(r.Attributes, ListingAttributeResp{Key: a.Key, Value: a.Value})
	}
	if l.CreatedAt != nil {
		r.CreatedAt = l.CreatedAt.AsTime().Format(time.RFC3339)
	}
	if l.UpdatedAt != nil {
		r.UpdatedAt = l.UpdatedAt.AsTime().Format(time.RFC3339)
	}
	return r
}

func toSearchListingsResp(resp *pb.SearchListingsResponse) SearchListingsResp {
	r := SearchListingsResp{
		Total:    resp.Total,
		Page:     resp.Page,
		PageSize: resp.PageSize,
		Items:    make([]ListingSummaryResp, 0, len(resp.Items)),
	}
	for _, l := range resp.Items {
		item := ListingSummaryResp{
			ListingID:      l.ListingId,
			OwnerID:        l.OwnerId,
			Title:          l.Title,
			PricePerHour:   l.PricePerHour,
			Address:        l.Address,
			Lat:            l.Lat,
			Lon:            l.Lon,
			Status:         l.Status,
			AvgRating:      l.AvgRating,
			ReviewCount:    l.ReviewCount,
			OwnerIsPremium: l.OwnerIsPremium,
			Media:          make([]ListingMediaResp, 0, len(l.Media)),
		}
		if l.Category != nil {
			item.Category = CategoryShortResp{ID: l.Category.Id, Name: l.Category.Name}
		}
		if l.CreatedAt != nil {
			item.CreatedAt = l.CreatedAt.AsTime().Format(time.RFC3339)
		}
		for _, m := range l.Media {
			item.Media = append(item.Media, ListingMediaResp{ID: m.Id, URL: m.Url, MediaType: m.MediaType, SortOrder: m.SortOrder})
		}
		r.Items = append(r.Items, item)
	}
	return r
}

func toBookingExtensionResp(ext *pb.BookingExtensionResponse) BookingExtensionResp {
	r := BookingExtensionResp{
		ID:         ext.Id,
		BookingID:  ext.BookingId,
		NewEndTime: ext.NewEndTime,
		Status:     ext.Status,
	}
	if ext.CreatedAt != nil {
		r.CreatedAt = ext.CreatedAt.AsTime().Format(time.RFC3339)
	}
	if ext.UpdatedAt != nil {
		r.UpdatedAt = ext.UpdatedAt.AsTime().Format(time.RFC3339)
	}
	return r
}

func toBookingResp(b *pb.BookingResponse) BookingResp {
	r := BookingResp{
		BookingID:       b.BookingId,
		ListingID:       b.ListingId,
		RenterID:        b.RenterId,
		Quantity:        b.Quantity,
		StartTime:       b.StartTime,
		EndTime:         b.EndTime,
		Status:          b.Status,
		CancelledBy:     b.CancelledBy,
		TotalPrice:      b.TotalPrice,
		RenterIsPremium: b.RenterIsPremium,
		HasMyReview:     b.HasMyReview,
	}
	if b.CreatedAt != nil {
		r.CreatedAt = b.CreatedAt.AsTime().Format(time.RFC3339)
	}
	if b.UpdatedAt != nil {
		r.UpdatedAt = b.UpdatedAt.AsTime().Format(time.RFC3339)
	}
	if b.PendingExtension != nil {
		ext := toBookingExtensionResp(b.PendingExtension)
		r.PendingExtension = &ext
	}
	return r
}

func toBookingListItemResp(b *pb.BookingListItem) BookingListItemResp {
	r := BookingListItemResp{
		BookingID:       b.BookingId,
		RenterID:        b.RenterId,
		Quantity:        b.Quantity,
		StartTime:       b.StartTime,
		EndTime:         b.EndTime,
		Status:          b.Status,
		CancelledBy:     b.CancelledBy,
		TotalPrice:      b.TotalPrice,
		RenterIsPremium: b.RenterIsPremium,
		HasMyReview:     b.HasMyReview,
	}
	if b.CreatedAt != nil {
		r.CreatedAt = b.CreatedAt.AsTime().Format(time.RFC3339)
	}
	if b.UpdatedAt != nil {
		r.UpdatedAt = b.UpdatedAt.AsTime().Format(time.RFC3339)
	}
	if b.Listing != nil {
		r.Listing = BookingListingInfoResp{
			ListingID:      b.Listing.ListingId,
			OwnerID:        b.Listing.OwnerId,
			Title:          b.Listing.Title,
			PricePerHour:   b.Listing.PricePerHour,
			Address:        b.Listing.Address,
			Status:         b.Listing.Status,
			AvgRating:      b.Listing.AvgRating,
			ReviewCount:    b.Listing.ReviewCount,
			CoverURL:       b.Listing.CoverUrl,
			OwnerIsPremium: b.Listing.OwnerIsPremium,
		}
	}
	return r
}

func toGetBookingsResp(resp *pb.GetBookingsResponse) GetBookingsResp {
	r := GetBookingsResp{
		Total:    resp.Total,
		Page:     resp.Page,
		PageSize: resp.PageSize,
		Items:    make([]BookingListItemResp, 0, len(resp.Items)),
	}
	for _, b := range resp.Items {
		r.Items = append(r.Items, toBookingListItemResp(b))
	}
	return r
}

func toReviewResp(rev *pb.ReviewResponse) ReviewResp {
	r := ReviewResp{
		ReviewID:        rev.ReviewId,
		BookingID:       rev.BookingId,
		ListingID:       rev.ListingId,
		AuthorID:        rev.AuthorId,
		TargetID:        rev.TargetId,
		ReviewType:      rev.ReviewType,
		Rating:          rev.Rating,
		Comment:         rev.Comment,
		AuthorIsPremium: rev.AuthorIsPremium,
	}
	if rev.CreatedAt != nil {
		r.CreatedAt = rev.CreatedAt.AsTime().Format(time.RFC3339)
	}
	return r
}

func toGetReviewsResp(resp *pb.GetReviewsResponse) GetReviewsResp {
	r := GetReviewsResp{
		Total:    resp.Total,
		Page:     resp.Page,
		PageSize: resp.PageSize,
		Items:    make([]ReviewResp, 0, len(resp.Items)),
	}
	for _, rev := range resp.Items {
		r.Items = append(r.Items, toReviewResp(rev))
	}
	return r
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func writeRentGRPCError(w http.ResponseWriter, err error) {
	st, ok := status.FromError(err)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	switch st.Code() {
	case codes.NotFound:
		writeError(w, http.StatusNotFound, "not found")
	case codes.AlreadyExists:
		writeError(w, http.StatusConflict, st.Message())
	case codes.PermissionDenied:
		writeError(w, http.StatusForbidden, "forbidden")
	case codes.Unauthenticated:
		writeError(w, http.StatusUnauthorized, "unauthorized")
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, st.Message())
	case codes.FailedPrecondition:
		writeError(w, http.StatusConflict, st.Message())
	case codes.ResourceExhausted:
		writeError(w, http.StatusConflict, "time slot not available")
	default:
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func tokenFromRequest(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func langFromRequest(r *http.Request) string {
	if r.URL.Query().Get("lang") == "en" {
		return "en"
	}
	return "ru"
}

func parseIntQ(s string, def int32) int32 {
	if s == "" {
		return def
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return int32(v)
}

func parseIntSliceQ(vals []string) []int32 {
	if len(vals) == 0 {
		return nil
	}
	out := make([]int32, 0, len(vals))
	for _, s := range vals {
		if v, err := strconv.Atoi(s); err == nil {
			out = append(out, int32(v))
		}
	}
	return out
}

func parseFloat(s string) *float64 {
	if s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}
