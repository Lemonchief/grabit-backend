package grpc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	pb "github.com/GrabIt-org/grabit-backend/gen/rent"
	"github.com/GrabIt-org/grabit-backend/services/rent/internal/repository/postgres"
	"github.com/GrabIt-org/grabit-backend/services/rent/internal/service"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// RentServiceServer — интерфейс сервисного слоя.
type RentServiceServer interface {
	GetCategories(ctx context.Context, parentID *int32) ([]postgres.Category, error)
	CreateListing(ctx context.Context, ownerID uuid.UUID, p postgres.CreateListingParams) (*postgres.Listing, error)
	UpdateListing(ctx context.Context, callerID, listingID uuid.UUID, p postgres.UpdateListingParams, attrs []postgres.ListingAttribute) (*postgres.Listing, error)
	DeleteListing(ctx context.Context, callerID, listingID uuid.UUID) error
	GetListing(ctx context.Context, listingID uuid.UUID) (*postgres.Listing, error)
	SearchListings(ctx context.Context, p postgres.SearchListingsParams) ([]postgres.Listing, int64, error)
	GetMyListings(ctx context.Context, ownerID uuid.UUID, status *string, page, pageSize int32) ([]postgres.Listing, int64, error)
	PauseListing(ctx context.Context, callerID, listingID uuid.UUID) (*postgres.Listing, error)
	ResumeListing(ctx context.Context, callerID, listingID uuid.UUID) (*postgres.Listing, error)
	UploadPhoto(ctx context.Context, callerID, listingID uuid.UUID, data []byte, sortOrder int32) (*postgres.ListingMedia, error)
	GetVideoUploadURL(ctx context.Context, callerID, listingID uuid.UUID) (*service.VideoUploadURL, error)
	ConfirmVideoUpload(ctx context.Context, callerID, listingID uuid.UUID, objectKey string, sortOrder int32) (*postgres.ListingMedia, error)
	DeleteMedia(ctx context.Context, callerID, mediaID uuid.UUID) error
	ReorderMedia(ctx context.Context, callerID, listingID uuid.UUID, mediaType string, items []postgres.ReorderItem) error
	SetAvailability(ctx context.Context, callerID, listingID uuid.UUID, periods []postgres.AvailabilityPeriod) error
	GetAvailableSlots(ctx context.Context, listingID uuid.UUID, date time.Time) ([]int32, error)
	GetListingCalendar(ctx context.Context, listingID uuid.UUID, year, month int) ([]postgres.CalendarDay, error)
	CreateBooking(ctx context.Context, renterID, listingID uuid.UUID, quantity int32, start, end time.Time) (*postgres.Booking, error)
	GetBooking(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error)
	GetRenterBookings(ctx context.Context, renterID uuid.UUID, status *string, page, pageSize int32) ([]postgres.BookingListItem, int64, error)
	GetOwnerBookings(ctx context.Context, ownerID uuid.UUID, status *string, page, pageSize int32) ([]postgres.BookingListItem, int64, error)
	GetListingBookings(ctx context.Context, callerID, listingID uuid.UUID, status *string, page, pageSize int32) ([]postgres.BookingListItem, int64, error)
	ApproveBooking(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error)
	RejectBooking(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error)
	CancelBooking(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error)
	RequestExtension(ctx context.Context, callerID, bookingID uuid.UUID, newEndTime time.Time) (*postgres.BookingExtension, error)
	ApproveExtension(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error)
	RejectExtension(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.BookingExtension, error)
	MarkNoShow(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error)
	CreateReview(ctx context.Context, callerID uuid.UUID, bookingID uuid.UUID, reviewType string, rating int32, comment string) (*postgres.Review, error)
	GetListingReviews(ctx context.Context, listingID uuid.UUID, page, pageSize int32, sort string, ratingFilter []int32) ([]postgres.Review, int64, error)
	GetUserReviews(ctx context.Context, userID uuid.UUID, page, pageSize int32, sort string, ratingFilter []int32) ([]postgres.Review, int64, error)
	ReplaceAttributes(ctx context.Context, listingID uuid.UUID, attrs []postgres.ListingAttribute) error
	// Admin methods
	AdminGetListing(ctx context.Context, listingID uuid.UUID) (*postgres.Listing, error)
	AdminListListings(ctx context.Context, limit, offset int) ([]postgres.Listing, int64, error)
	AdminGetBooking(ctx context.Context, bookingID uuid.UUID) (*postgres.Booking, error)
	AdminListBookings(ctx context.Context, limit, offset int, status *string) ([]postgres.BookingListItem, int64, error)
	AdminGetCategoriesWithCount(ctx context.Context) ([]postgres.CategoryWithCount, error)
	AdminCreateCategory(ctx context.Context, nameRu, nameEn string, parentID *int32, sortOrder int32) (*postgres.Category, error)
	AdminUpdateCategory(ctx context.Context, id int32, nameRu, nameEn string) (*postgres.Category, error)
	AdminMigrateAndDeleteCategory(ctx context.Context, fromID, toID int32) (int64, error)
	AdminGetRentStats(ctx context.Context) (listingsByStatus map[string]int64, bookingsByStatus map[string]int64, totalRevenue float64, totalReviews int64, err error)
	AdminDeleteListing(ctx context.Context, listingID uuid.UUID) (int64, error)
	AdminPauseUserListings(ctx context.Context, userID uuid.UUID) (int64, error)
	AdminCancelUserBookings(ctx context.Context, userID uuid.UUID) (int64, error)
	AdminListReviews(ctx context.Context, limit, offset int) ([]postgres.Review, int64, error)
	AdminDeleteReview(ctx context.Context, reviewID uuid.UUID) error
}

type Handler struct {
	pb.UnimplementedRentServiceServer
	log *slog.Logger
	svc RentServiceServer
}

func NewHandler(log *slog.Logger, svc RentServiceServer) *Handler {
	return &Handler{log: log, svc: svc}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Categories
// ═══════════════════════════════════════════════════════════════════════════════

func (h *Handler) GetCategories(ctx context.Context, req *pb.GetCategoriesRequest) (*pb.GetCategoriesResponse, error) {
	lang := derefString(req.Lang, "ru")
	cats, err := h.svc.GetCategories(ctx, req.ParentId)
	if err != nil {
		return nil, h.internalErr("GetCategories", err)
	}
	resp := &pb.GetCategoriesResponse{Categories: make([]*pb.CategoryResponse, 0, len(cats))}
	for _, c := range cats {
		resp.Categories = append(resp.Categories, toCategoryPB(c, lang))
	}
	return resp, nil
}

// ═══════════════════════════════════════════════════════════════════════════════
// Listings
// ═══════════════════════════════════════════════════════════════════════════════

func (h *Handler) CreateListing(ctx context.Context, req *pb.CreateListingRequest) (*pb.ListingResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}

	p := postgres.CreateListingParams{
		Title:        req.Title,
		Description:  req.Description,
		CategoryID:   req.CategoryId,
		PricePerHour: req.PricePerHour,
		Quantity:     req.Quantity,
		BufferHours:  derefInt32(req.BufferHours, 0),
		Lat:          req.Lat,
		Lon:          req.Lon,
		Address:      req.Address,
	}

	listing, err := h.svc.CreateListing(ctx, callerID, p)
	if err != nil {
		return nil, h.mapErr("CreateListing", err)
	}

	if len(req.Attributes) > 0 {
		attrs := pbAttrsToModel(req.Attributes)
		if err = h.svc.ReplaceAttributes(ctx, listing.ID, attrs); err != nil {
			h.log.Warn("CreateListing: failed to save attributes", "error", err)
		}
	}

	// repo.CreateListing использует RETURNING без JOIN на categories,
	// поэтому перечитываем через GetListing чтобы получить заполненную Category.
	full, err := h.svc.GetListing(ctx, listing.ID)
	if err != nil {
		return nil, h.mapErr("CreateListing", err)
	}
	return toListingPB(full, derefString(req.Lang, "ru")), nil
}

func (h *Handler) UpdateListing(ctx context.Context, req *pb.UpdateListingRequest) (*pb.ListingResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}

	p := postgres.UpdateListingParams{
		Title:        req.Title,
		Description:  req.Description,
		CategoryID:   req.CategoryId,
		PricePerHour: req.PricePerHour,
		Quantity:     req.Quantity,
		BufferHours:  req.BufferHours,
		Lat:          req.Lat,
		Lon:          req.Lon,
		Address:      req.Address,
	}

	listing, err := h.svc.UpdateListing(ctx, callerID, listingID, p, pbAttrsToModel(req.Attributes))
	if err != nil {
		return nil, h.mapErr("UpdateListing", err)
	}
	return toListingPB(listing, derefString(req.Lang, "ru")), nil
}

func (h *Handler) DeleteListing(ctx context.Context, req *pb.DeleteListingRequest) (*emptypb.Empty, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	if err = h.svc.DeleteListing(ctx, callerID, listingID); err != nil {
		return nil, h.mapErr("DeleteListing", err)
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) GetListing(ctx context.Context, req *pb.GetListingRequest) (*pb.ListingResponse, error) {
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	listing, err := h.svc.GetListing(ctx, listingID)
	if err != nil {
		return nil, h.mapErr("GetListing", err)
	}
	return toListingPB(listing, derefString(req.Lang, "ru")), nil
}

func (h *Handler) SearchListings(ctx context.Context, req *pb.SearchListingsRequest) (*pb.SearchListingsResponse, error) {
	p := postgres.SearchListingsParams{
		Query:      req.Query,
		CategoryID: req.CategoryId,
		Lat:        req.Lat,
		Lon:        req.Lon,
		RadiusKm:   req.RadiusKm,
		MinPrice:   req.MinPrice,
		MaxPrice:   req.MaxPrice,
		Page:       req.Page,
		PageSize:   req.PageSize,
		Sort:       req.Sort,
	}
	if req.OwnerId != nil {
		id, err := uuid.Parse(*req.OwnerId)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid owner_id")
		}
		p.OwnerID = &id
	}

	listings, total, err := h.svc.SearchListings(ctx, p)
	if err != nil {
		return nil, h.internalErr("SearchListings", err)
	}
	return &pb.SearchListingsResponse{
		Items:    toListingsSummaryPB(listings, derefString(req.Lang, "ru")),
		Total:    total,
		Page:     req.Page,
		PageSize: req.PageSize,
	}, nil
}

func (h *Handler) GetMyListings(ctx context.Context, req *pb.GetMyListingsRequest) (*pb.SearchListingsResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	listings, total, err := h.svc.GetMyListings(ctx, callerID, req.Status, req.Page, req.PageSize)
	if err != nil {
		return nil, h.internalErr("GetMyListings", err)
	}
	return &pb.SearchListingsResponse{
		Items:    toListingsSummaryPB(listings, derefString(req.Lang, "ru")),
		Total:    total,
		Page:     req.Page,
		PageSize: req.PageSize,
	}, nil
}

func (h *Handler) PauseListing(ctx context.Context, req *pb.PauseListingRequest) (*pb.ListingResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	listing, err := h.svc.PauseListing(ctx, callerID, listingID)
	if err != nil {
		return nil, h.mapErr("PauseListing", err)
	}
	return toListingPB(listing, derefString(req.Lang, "ru")), nil
}

func (h *Handler) ResumeListing(ctx context.Context, req *pb.ResumeListingRequest) (*pb.ListingResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	listing, err := h.svc.ResumeListing(ctx, callerID, listingID)
	if err != nil {
		return nil, h.mapErr("ResumeListing", err)
	}
	return toListingPB(listing, derefString(req.Lang, "ru")), nil
}

// ═══════════════════════════════════════════════════════════════════════════════
// Media
// ═══════════════════════════════════════════════════════════════════════════════

func (h *Handler) UploadListingPhoto(ctx context.Context, req *pb.UploadListingPhotoRequest) (*pb.UploadListingMediaResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	m, err := h.svc.UploadPhoto(ctx, callerID, listingID, req.Data, req.SortOrder)
	if err != nil {
		return nil, h.mapErr("UploadListingPhoto", err)
	}
	return &pb.UploadListingMediaResponse{MediaId: m.ID.String(), Url: m.ObjectKey, MediaType: m.MediaType, SortOrder: m.SortOrder}, nil
}

func (h *Handler) GetListingVideoUploadURL(ctx context.Context, req *pb.GetListingVideoUploadURLRequest) (*pb.GetListingVideoUploadURLResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	result, err := h.svc.GetVideoUploadURL(ctx, callerID, listingID)
	if err != nil {
		return nil, h.mapErr("GetListingVideoUploadURL", err)
	}
	return &pb.GetListingVideoUploadURLResponse{UploadUrl: result.UploadURL, ObjectKey: result.ObjectKey}, nil
}

func (h *Handler) ConfirmListingVideoUpload(ctx context.Context, req *pb.ConfirmListingVideoUploadRequest) (*pb.UploadListingMediaResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	m, err := h.svc.ConfirmVideoUpload(ctx, callerID, listingID, req.ObjectKey, req.SortOrder)
	if err != nil {
		return nil, h.mapErr("ConfirmListingVideoUpload", err)
	}
	return &pb.UploadListingMediaResponse{MediaId: m.ID.String(), Url: m.ObjectKey, MediaType: m.MediaType, SortOrder: m.SortOrder}, nil
}

func (h *Handler) DeleteListingMedia(ctx context.Context, req *pb.DeleteListingMediaRequest) (*emptypb.Empty, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	mediaID, err := uuid.Parse(req.MediaId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid media_id")
	}
	if err = h.svc.DeleteMedia(ctx, callerID, mediaID); err != nil {
		return nil, h.mapErr("DeleteListingMedia", err)
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) ReorderListingMedia(ctx context.Context, req *pb.ReorderListingMediaRequest) (*emptypb.Empty, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	if req.MediaType != "photo" && req.MediaType != "video" {
		return nil, status.Error(codes.InvalidArgument, "media_type must be photo or video")
	}
	items := make([]postgres.ReorderItem, 0, len(req.Items))
	for _, it := range req.Items {
		mediaID, parseErr := uuid.Parse(it.MediaId)
		if parseErr != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid media_id in items")
		}
		items = append(items, postgres.ReorderItem{MediaID: mediaID, SortOrder: it.SortOrder})
	}
	if err = h.svc.ReorderMedia(ctx, callerID, listingID, req.MediaType, items); err != nil {
		return nil, h.mapErr("ReorderListingMedia", err)
	}
	return &emptypb.Empty{}, nil
}

// ═══════════════════════════════════════════════════════════════════════════════
// Availability
// ═══════════════════════════════════════════════════════════════════════════════

func (h *Handler) SetAvailability(ctx context.Context, req *pb.SetAvailabilityRequest) (*emptypb.Empty, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}

	periods, err := pbPeriodsToModel(req.Periods)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	if err = h.svc.SetAvailability(ctx, callerID, listingID, periods); err != nil {
		return nil, h.mapErr("SetAvailability", err)
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) GetAvailableSlots(ctx context.Context, req *pb.GetAvailableSlotsRequest) (*pb.GetAvailableSlotsResponse, error) {
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	date, err := time.Parse("2006-01-02", req.Date)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid date format, expected YYYY-MM-DD")
	}

	hours, err := h.svc.GetAvailableSlots(ctx, listingID, date)
	if err != nil {
		return nil, h.mapErr("GetAvailableSlots", err)
	}
	return &pb.GetAvailableSlotsResponse{Date: req.Date, AvailableHours: hours}, nil
}

func (h *Handler) GetListingCalendar(ctx context.Context, req *pb.GetListingCalendarRequest) (*pb.GetListingCalendarResponse, error) {
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	if req.Year < 2000 || req.Year > 2100 {
		return nil, status.Error(codes.InvalidArgument, "invalid year")
	}
	if req.Month < 1 || req.Month > 12 {
		return nil, status.Error(codes.InvalidArgument, "invalid month")
	}

	days, err := h.svc.GetListingCalendar(ctx, listingID, int(req.Year), int(req.Month))
	if err != nil {
		return nil, h.mapErr("GetListingCalendar", err)
	}

	resp := &pb.GetListingCalendarResponse{
		ListingId: req.ListingId,
		Year:      req.Year,
		Month:     req.Month,
		Days:      make([]*pb.CalendarDay, 0, len(days)),
	}
	for _, d := range days {
		resp.Days = append(resp.Days, &pb.CalendarDay{Date: d.Date, Utilization: d.Utilization})
	}
	return resp, nil
}

// ═══════════════════════════════════════════════════════════════════════════════
// Bookings
// ═══════════════════════════════════════════════════════════════════════════════

func (h *Handler) CreateBooking(ctx context.Context, req *pb.CreateBookingRequest) (*pb.BookingResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	start, err := time.Parse(time.RFC3339, req.StartTime)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid start_time")
	}
	end, err := time.Parse(time.RFC3339, req.EndTime)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid end_time")
	}
	if !start.Truncate(time.Hour).Equal(start) || !end.Truncate(time.Hour).Equal(end) {
		return nil, status.Error(codes.InvalidArgument, "start_time and end_time must be aligned to whole hours")
	}
	if !end.After(start) {
		return nil, status.Error(codes.InvalidArgument, "end_time must be after start_time")
	}

	b, err := h.svc.CreateBooking(ctx, callerID, listingID, req.Quantity, start, end)
	if err != nil {
		return nil, h.mapErr("CreateBooking", err)
	}
	return toBookingPB(b), nil
}

func (h *Handler) GetBooking(ctx context.Context, req *pb.GetBookingRequest) (*pb.BookingResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	bookingID, err := uuid.Parse(req.BookingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid booking_id")
	}
	b, err := h.svc.GetBooking(ctx, callerID, bookingID)
	if err != nil {
		return nil, h.mapErr("GetBooking", err)
	}
	return toBookingPB(b), nil
}

func (h *Handler) GetRenterBookings(ctx context.Context, req *pb.GetRenterBookingsRequest) (*pb.GetBookingsResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	items, total, err := h.svc.GetRenterBookings(ctx, callerID, req.Status, req.Page, req.PageSize)
	if err != nil {
		return nil, h.internalErr("GetRenterBookings", err)
	}
	return &pb.GetBookingsResponse{Items: toBookingListItemsPB(items), Total: total, Page: req.Page, PageSize: req.PageSize}, nil
}

func (h *Handler) GetOwnerBookings(ctx context.Context, req *pb.GetOwnerBookingsRequest) (*pb.GetBookingsResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	items, total, err := h.svc.GetOwnerBookings(ctx, callerID, req.Status, req.Page, req.PageSize)
	if err != nil {
		return nil, h.internalErr("GetOwnerBookings", err)
	}
	return &pb.GetBookingsResponse{Items: toBookingListItemsPB(items), Total: total, Page: req.Page, PageSize: req.PageSize}, nil
}

func (h *Handler) GetListingBookings(ctx context.Context, req *pb.GetListingBookingsRequest) (*pb.GetBookingsResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	items, total, err := h.svc.GetListingBookings(ctx, callerID, listingID, req.Status, req.Page, req.PageSize)
	if err != nil {
		return nil, h.mapErr("GetListingBookings", err)
	}
	return &pb.GetBookingsResponse{Items: toBookingListItemsPB(items), Total: total, Page: req.Page, PageSize: req.PageSize}, nil
}

func (h *Handler) ApproveBooking(ctx context.Context, req *pb.ApproveBookingRequest) (*pb.BookingResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	bookingID, err := uuid.Parse(req.BookingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid booking_id")
	}
	b, err := h.svc.ApproveBooking(ctx, callerID, bookingID)
	if err != nil {
		return nil, h.mapErr("ApproveBooking", err)
	}
	return toBookingPB(b), nil
}

func (h *Handler) RejectBooking(ctx context.Context, req *pb.RejectBookingRequest) (*pb.BookingResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	bookingID, err := uuid.Parse(req.BookingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid booking_id")
	}
	b, err := h.svc.RejectBooking(ctx, callerID, bookingID)
	if err != nil {
		return nil, h.mapErr("RejectBooking", err)
	}
	return toBookingPB(b), nil
}

func (h *Handler) CancelBooking(ctx context.Context, req *pb.CancelBookingRequest) (*pb.BookingResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	bookingID, err := uuid.Parse(req.BookingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid booking_id")
	}
	b, err := h.svc.CancelBooking(ctx, callerID, bookingID)
	if err != nil {
		return nil, h.mapErr("CancelBooking", err)
	}
	return toBookingPB(b), nil
}

func (h *Handler) RequestExtension(ctx context.Context, req *pb.RequestExtensionRequest) (*pb.BookingExtensionResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	bookingID, err := uuid.Parse(req.BookingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid booking_id")
	}
	newEndTime, err := time.Parse(time.RFC3339, req.NewEndTime)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid new_end_time")
	}
	ext, err := h.svc.RequestExtension(ctx, callerID, bookingID, newEndTime)
	if err != nil {
		return nil, h.mapErr("RequestExtension", err)
	}
	return toBookingExtensionPB(ext), nil
}

func (h *Handler) ApproveExtension(ctx context.Context, req *pb.ExtensionActionRequest) (*pb.BookingResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	bookingID, err := uuid.Parse(req.BookingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid booking_id")
	}
	b, err := h.svc.ApproveExtension(ctx, callerID, bookingID)
	if err != nil {
		return nil, h.mapErr("ApproveExtension", err)
	}
	return toBookingPB(b), nil
}

func (h *Handler) RejectExtension(ctx context.Context, req *pb.ExtensionActionRequest) (*pb.BookingExtensionResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	bookingID, err := uuid.Parse(req.BookingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid booking_id")
	}
	ext, err := h.svc.RejectExtension(ctx, callerID, bookingID)
	if err != nil {
		return nil, h.mapErr("RejectExtension", err)
	}
	return toBookingExtensionPB(ext), nil
}

func (h *Handler) MarkNoShow(ctx context.Context, req *pb.MarkNoShowRequest) (*pb.BookingResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	bookingID, err := uuid.Parse(req.BookingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid booking_id")
	}
	b, err := h.svc.MarkNoShow(ctx, callerID, bookingID)
	if err != nil {
		return nil, h.mapErr("MarkNoShow", err)
	}
	return toBookingPB(b), nil
}

// ═══════════════════════════════════════════════════════════════════════════════
// Reviews
// ═══════════════════════════════════════════════════════════════════════════════

func (h *Handler) CreateReview(ctx context.Context, req *pb.CreateReviewRequest) (*pb.ReviewResponse, error) {
	callerID, err := h.requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	bookingID, err := uuid.Parse(req.BookingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid booking_id")
	}
	comment := ""
	if req.Comment != nil {
		comment = *req.Comment
	}
	review, err := h.svc.CreateReview(ctx, callerID, bookingID, req.ReviewType, req.Rating, comment)
	if err != nil {
		return nil, h.mapErr("CreateReview", err)
	}
	return toReviewPB(review), nil
}

func (h *Handler) GetListingReviews(ctx context.Context, req *pb.GetListingReviewsRequest) (*pb.GetReviewsResponse, error) {
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	for _, r := range req.RatingFilter {
		if r < 1 || r > 5 {
			return nil, status.Error(codes.InvalidArgument, "rating_filter values must be between 1 and 5")
		}
	}
	reviews, total, err := h.svc.GetListingReviews(ctx, listingID, req.Page, req.PageSize, req.Sort, req.RatingFilter)
	if err != nil {
		return nil, h.internalErr("GetListingReviews", err)
	}
	return &pb.GetReviewsResponse{Items: toReviewsPB(reviews), Total: total, Page: req.Page, PageSize: req.PageSize}, nil
}

func (h *Handler) GetUserReviews(ctx context.Context, req *pb.GetUserReviewsRequest) (*pb.GetReviewsResponse, error) {
	userID, err := uuid.Parse(req.UserId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}
	for _, r := range req.RatingFilter {
		if r < 1 || r > 5 {
			return nil, status.Error(codes.InvalidArgument, "rating_filter values must be between 1 and 5")
		}
	}
	reviews, total, err := h.svc.GetUserReviews(ctx, userID, req.Page, req.PageSize, req.Sort, req.RatingFilter)
	if err != nil {
		return nil, h.internalErr("GetUserReviews", err)
	}
	return &pb.GetReviewsResponse{Items: toReviewsPB(reviews), Total: total, Page: req.Page, PageSize: req.PageSize}, nil
}

// ═══════════════════════════════════════════════════════════════════════════════
// Helpers
// ═══════════════════════════════════════════════════════════════════════════════

func (h *Handler) requireAuth(ctx context.Context) (uuid.UUID, error) {
	id, ok := callerIDFromCtx(ctx)
	if !ok {
		return uuid.Nil, status.Error(codes.Unauthenticated, "unauthorized")
	}
	return id, nil
}

func (h *Handler) mapErr(op string, err error) error {
	switch {
	case errors.Is(err, postgres.ErrNotFound):
		return status.Error(codes.NotFound, "not found")
	case errors.Is(err, postgres.ErrForbidden):
		return status.Error(codes.PermissionDenied, "forbidden")
	case errors.Is(err, postgres.ErrConflict):
		return status.Error(codes.ResourceExhausted, "time slot not available")
	case errors.Is(err, postgres.ErrInvalidState):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, postgres.ErrAlreadyReviewed):
		return status.Error(codes.AlreadyExists, "review already exists")
	case errors.Is(err, postgres.ErrMediaLimitReached):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, postgres.ErrMediaCountMismatch):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, postgres.ErrInvalidSortOrder):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, postgres.ErrDuplicateSortOrder):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, postgres.ErrUnsupportedFileType):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, service.ErrListingLimitReached):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		return h.internalErr(op, err)
	}
}

func (h *Handler) internalErr(op string, err error) error {
	h.log.Error(op+" failed", "error", err)
	return status.Error(codes.Internal, "internal error")
}

// ─── Proto conversions ────────────────────────────────────────────────────────

func toCategoryPB(c postgres.Category, lang string) *pb.CategoryResponse {
	name := c.NameRu
	if lang == "en" {
		name = c.NameEn
	}
	return &pb.CategoryResponse{
		Id:        c.ID,
		ParentId:  c.ParentID,
		Name:      name,
		Slug:      c.Slug,
		SortOrder: c.SortOrder,
	}
}

func toListingPB(l *postgres.Listing, lang string) *pb.ListingResponse {
	var cat *pb.CategoryResponse
	if l.Category != nil {
		cat = toCategoryPB(*l.Category, lang)
	} else {
		cat = &pb.CategoryResponse{Id: l.CategoryID}
	}
	resp := &pb.ListingResponse{
		ListingId:      l.ID.String(),
		OwnerId:        l.OwnerID.String(),
		Title:          l.Title,
		Description:    l.Description,
		Category:       cat,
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
		CreatedAt:      timestamppb.New(l.CreatedAt),
		UpdatedAt:      timestamppb.New(l.UpdatedAt),
	}
	if l.AvailableFrom != nil {
		s := l.AvailableFrom.Format("2006-01-02")
		resp.AvailableFrom = &s
	}
	if l.AvailableUntil != nil {
		s := l.AvailableUntil.Format("2006-01-02")
		resp.AvailableUntil = &s
	}
	for _, m := range l.Media {
		resp.Media = append(resp.Media, &pb.ListingMedia{
			Id: m.ID.String(), Url: m.ObjectKey, MediaType: m.MediaType, SortOrder: m.SortOrder,
		})
	}
	for _, a := range l.Attributes {
		resp.Attributes = append(resp.Attributes, &pb.ListingAttribute{Key: a.Key, Value: a.Value})
	}
	return resp
}

func toListingsPB(listings []postgres.Listing, lang string) []*pb.ListingResponse {
	result := make([]*pb.ListingResponse, 0, len(listings))
	for i := range listings {
		result = append(result, toListingPB(&listings[i], lang))
	}
	return result
}

func toListingSummaryPB(l *postgres.Listing, lang string) *pb.ListingSummaryResponse {
	resp := &pb.ListingSummaryResponse{
		ListingId:      l.ID.String(),
		OwnerId:        l.OwnerID.String(),
		Title:          l.Title,
		PricePerHour:   l.PricePerHour,
		Address:        l.Address,
		Status:         l.Status,
		AvgRating:      l.AvgRating,
		ReviewCount:    l.ReviewCount,
		OwnerIsPremium: l.OwnerIsPremium,
		CreatedAt:      timestamppb.New(l.CreatedAt),
		Lat:            l.Lat,
		Lon:            l.Lon,
	}
	if l.Category != nil {
		name := l.Category.NameRu
		if lang == "en" {
			name = l.Category.NameEn
		}
		resp.Category = &pb.CategoryShortResponse{Id: l.Category.ID, Name: name}
	}
	for _, m := range l.Media {
		resp.Media = append(resp.Media, &pb.ListingMedia{
			Id: m.ID.String(), Url: m.ObjectKey, MediaType: m.MediaType, SortOrder: m.SortOrder,
		})
	}
	return resp
}

func toListingsSummaryPB(listings []postgres.Listing, lang string) []*pb.ListingSummaryResponse {
	result := make([]*pb.ListingSummaryResponse, 0, len(listings))
	for i := range listings {
		result = append(result, toListingSummaryPB(&listings[i], lang))
	}
	return result
}

func toBookingPB(b *postgres.Booking) *pb.BookingResponse {
	resp := &pb.BookingResponse{
		BookingId:       b.ID.String(),
		ListingId:       b.ListingID.String(),
		RenterId:        b.RenterID.String(),
		Quantity:        b.Quantity,
		StartTime:       b.StartTime.UTC().Format(time.RFC3339),
		EndTime:         b.EndTime.UTC().Format(time.RFC3339),
		Status:          b.Status,
		CancelledBy:     b.CancelledBy,
		TotalPrice:      b.TotalPrice,
		RenterIsPremium: b.RenterIsPremium,
		HasMyReview:     b.HasMyReview,
		CreatedAt:       timestamppb.New(b.CreatedAt),
		UpdatedAt:       timestamppb.New(b.UpdatedAt),
	}
	if b.PendingExtension != nil {
		resp.PendingExtension = toBookingExtensionPB(b.PendingExtension)
	}
	if b.OwnerPhone != "" {
		resp.OwnerPhone = &b.OwnerPhone
	}
	if b.RenterPhone != "" {
		resp.RenterPhone = &b.RenterPhone
	}
	return resp
}

func toBookingExtensionPB(ext *postgres.BookingExtension) *pb.BookingExtensionResponse {
	return &pb.BookingExtensionResponse{
		Id:         ext.ID.String(),
		BookingId:  ext.BookingID.String(),
		NewEndTime: ext.NewEndTime.UTC().Format(time.RFC3339),
		Status:     ext.Status,
		CreatedAt:  timestamppb.New(ext.CreatedAt),
		UpdatedAt:  timestamppb.New(ext.UpdatedAt),
	}
}

func toBookingListItemPB(b *postgres.BookingListItem) *pb.BookingListItem {
	item := &pb.BookingListItem{
		BookingId:       b.ID.String(),
		RenterId:        b.RenterID.String(),
		Quantity:        b.Quantity,
		StartTime:       b.StartTime.UTC().Format(time.RFC3339),
		EndTime:         b.EndTime.UTC().Format(time.RFC3339),
		Status:          b.Status,
		CancelledBy:     b.CancelledBy,
		TotalPrice:      b.TotalPrice,
		RenterIsPremium: b.RenterIsPremium,
		HasMyReview:     b.HasMyReview,
		CreatedAt:       timestamppb.New(b.CreatedAt),
		UpdatedAt:       timestamppb.New(b.UpdatedAt),
		Listing: &pb.BookingListingInfo{
			ListingId:      b.Listing.ListingID.String(),
			OwnerId:        b.Listing.OwnerID.String(),
			Title:          b.Listing.Title,
			PricePerHour:   b.Listing.PricePerHour,
			Address:        b.Listing.Address,
			Status:         b.Listing.Status,
			AvgRating:      b.Listing.AvgRating,
			ReviewCount:    b.Listing.ReviewCount,
			OwnerIsPremium: b.Listing.OwnerIsPremium,
		},
	}
	if b.Listing.CoverURL != "" {
		item.Listing.CoverUrl = &b.Listing.CoverURL
	}
	return item
}

func toBookingListItemsPB(items []postgres.BookingListItem) []*pb.BookingListItem {
	result := make([]*pb.BookingListItem, 0, len(items))
	for i := range items {
		result = append(result, toBookingListItemPB(&items[i]))
	}
	return result
}

func toReviewPB(r *postgres.Review) *pb.ReviewResponse {
	resp := &pb.ReviewResponse{
		ReviewId:        r.ID.String(),
		BookingId:       r.BookingID.String(),
		ListingId:       r.ListingID.String(),
		AuthorId:        r.AuthorID.String(),
		ReviewType:      r.ReviewType,
		Rating:          r.Rating,
		Comment:         r.Comment,
		AuthorIsPremium: r.AuthorIsPremium,
		CreatedAt:       timestamppb.New(r.CreatedAt),
	}
	if r.TargetID != nil {
		s := r.TargetID.String()
		resp.TargetId = &s
	}
	return resp
}

func toReviewsPB(reviews []postgres.Review) []*pb.ReviewResponse {
	result := make([]*pb.ReviewResponse, 0, len(reviews))
	for i := range reviews {
		result = append(result, toReviewPB(&reviews[i]))
	}
	return result
}

func pbAttrsToModel(attrs []*pb.ListingAttribute) []postgres.ListingAttribute {
	result := make([]postgres.ListingAttribute, 0, len(attrs))
	for _, a := range attrs {
		result = append(result, postgres.ListingAttribute{Key: a.Key, Value: a.Value})
	}
	return result
}

func pbPeriodsToModel(periods []*pb.AvailabilityPeriod) ([]postgres.AvailabilityPeriod, error) {
	result := make([]postgres.AvailabilityPeriod, 0, len(periods))
	for _, p := range periods {
		from, err := time.Parse("2006-01-02", p.ValidFrom)
		if err != nil {
			return nil, fmt.Errorf("invalid valid_from %q", p.ValidFrom)
		}
		until, err := time.Parse("2006-01-02", p.ValidUntil)
		if err != nil {
			return nil, fmt.Errorf("invalid valid_until %q", p.ValidUntil)
		}
		wh := make(postgres.WeekdayHours, len(p.WeekdayHours))
		for wd, hl := range p.WeekdayHours {
			wh[fmt.Sprintf("%d", wd)] = hl.Hours
		}
		result = append(result, postgres.AvailabilityPeriod{
			ValidFrom:    from,
			ValidUntil:   until,
			WeekdayHours: wh,
		})
	}
	return result, nil
}

func derefInt32(p *int32, def int32) int32 {
	if p == nil {
		return def
	}
	return *p
}

func derefString(p *string, def string) string {
	if p == nil {
		return def
	}
	return *p
}

// ═══════════════════════════════════════════════════════════════════════════════
// Admin handlers
// ═══════════════════════════════════════════════════════════════════════════════

func (h *Handler) AdminGetListing(ctx context.Context, req *pb.GetListingRequest) (*pb.ListingResponse, error) {
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	l, err := h.svc.AdminGetListing(ctx, listingID)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "listing not found")
		}
		return nil, h.internalErr("AdminGetListing", err)
	}
	return toListingPB(l, derefString(req.Lang, "ru")), nil
}

func (h *Handler) AdminListListings(ctx context.Context, req *pb.AdminListRequest) (*pb.AdminListListingsResponse, error) {
	listings, total, err := h.svc.AdminListListings(ctx, int(req.Limit), int(req.Offset))
	if err != nil {
		return nil, h.internalErr("AdminListListings", err)
	}
	items := make([]*pb.ListingSummaryResponse, 0, len(listings))
	for i := range listings {
		items = append(items, toListingSummaryPB(&listings[i], "ru"))
	}
	return &pb.AdminListListingsResponse{Listings: items, Total: total}, nil
}

func (h *Handler) AdminGetBooking(ctx context.Context, req *pb.GetBookingRequest) (*pb.BookingResponse, error) {
	bookingID, err := uuid.Parse(req.BookingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid booking_id")
	}
	b, err := h.svc.AdminGetBooking(ctx, bookingID)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "booking not found")
		}
		return nil, h.internalErr("AdminGetBooking", err)
	}
	return toBookingPB(b), nil
}

func (h *Handler) AdminListBookings(ctx context.Context, req *pb.AdminListBookingsRequest) (*pb.AdminListBookingsResponse, error) {
	items, total, err := h.svc.AdminListBookings(ctx, int(req.Limit), int(req.Offset), req.Status)
	if err != nil {
		return nil, h.internalErr("AdminListBookings", err)
	}
	bookings := make([]*pb.BookingListItem, 0, len(items))
	for i := range items {
		bookings = append(bookings, toBookingListItemPB(&items[i]))
	}
	return &pb.AdminListBookingsResponse{Bookings: bookings, Total: total}, nil
}

func (h *Handler) AdminGetCategoriesWithCount(ctx context.Context, _ *emptypb.Empty) (*pb.AdminCategoriesWithCountResponse, error) {
	cats, err := h.svc.AdminGetCategoriesWithCount(ctx)
	if err != nil {
		return nil, h.internalErr("AdminGetCategoriesWithCount", err)
	}
	items := make([]*pb.AdminCategoryWithCount, 0, len(cats))
	for i := range cats {
		items = append(items, toCategoryWithCountPB(&cats[i]))
	}
	return &pb.AdminCategoriesWithCountResponse{Categories: items}, nil
}

func (h *Handler) AdminCreateCategory(ctx context.Context, req *pb.AdminCategoryRequest) (*pb.AdminCategoryWithCount, error) {
	if req.NameRu == "" || req.NameEn == "" {
		return nil, status.Error(codes.InvalidArgument, "name_ru and name_en are required")
	}
	sortOrder := derefInt32(req.SortOrder, 0)
	cat, err := h.svc.AdminCreateCategory(ctx, req.NameRu, req.NameEn, req.ParentId, sortOrder)
	if err != nil {
		return nil, h.internalErr("AdminCreateCategory", err)
	}
	return toCategoryWithCountPB(&postgres.CategoryWithCount{Category: *cat}), nil
}

func (h *Handler) AdminUpdateCategory(ctx context.Context, req *pb.AdminUpdateCategoryRequest) (*pb.AdminCategoryWithCount, error) {
	if req.NameRu == "" || req.NameEn == "" {
		return nil, status.Error(codes.InvalidArgument, "name_ru and name_en are required")
	}
	cat, err := h.svc.AdminUpdateCategory(ctx, req.Id, req.NameRu, req.NameEn)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "category not found")
		}
		return nil, h.internalErr("AdminUpdateCategory", err)
	}
	return toCategoryWithCountPB(&postgres.CategoryWithCount{Category: *cat}), nil
}

func (h *Handler) AdminMigrateAndDeleteCategory(ctx context.Context, req *pb.AdminMigrateCategoryRequest) (*pb.AdminMigrateCategoryResponse, error) {
	if req.FromId == req.ToId {
		return nil, status.Error(codes.InvalidArgument, "from_id and to_id must be different")
	}
	count, err := h.svc.AdminMigrateAndDeleteCategory(ctx, req.FromId, req.ToId)
	if err != nil {
		return nil, h.internalErr("AdminMigrateAndDeleteCategory", err)
	}
	return &pb.AdminMigrateCategoryResponse{MigratedCount: count}, nil
}

func (h *Handler) AdminGetRentStats(ctx context.Context, _ *emptypb.Empty) (*pb.AdminRentStatsResponse, error) {
	byListing, byBooking, revenue, reviews, err := h.svc.AdminGetRentStats(ctx)
	if err != nil {
		return nil, h.internalErr("AdminGetRentStats", err)
	}
	return &pb.AdminRentStatsResponse{
		ListingsByStatus: byListing,
		BookingsByStatus: byBooking,
		TotalRevenue:     revenue,
		TotalReviews:     reviews,
	}, nil
}

func (h *Handler) AdminDeleteListing(ctx context.Context, req *pb.AdminListingIDRequest) (*emptypb.Empty, error) {
	listingID, err := uuid.Parse(req.ListingId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid listing_id")
	}
	if _, err = h.svc.AdminDeleteListing(ctx, listingID); err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "listing not found")
		}
		return nil, h.internalErr("AdminDeleteListing", err)
	}
	return &emptypb.Empty{}, nil
}

func (h *Handler) AdminPauseUserListings(ctx context.Context, req *pb.AdminOwnerRequest) (*pb.AdminActionCountResponse, error) {
	userID, err := uuid.Parse(req.UserId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}
	count, err := h.svc.AdminPauseUserListings(ctx, userID)
	if err != nil {
		return nil, h.internalErr("AdminPauseUserListings", err)
	}
	return &pb.AdminActionCountResponse{Count: count}, nil
}

func (h *Handler) AdminCancelUserBookings(ctx context.Context, req *pb.AdminOwnerRequest) (*pb.AdminActionCountResponse, error) {
	userID, err := uuid.Parse(req.UserId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}
	count, err := h.svc.AdminCancelUserBookings(ctx, userID)
	if err != nil {
		return nil, h.internalErr("AdminCancelUserBookings", err)
	}
	return &pb.AdminActionCountResponse{Count: count}, nil
}

func (h *Handler) AdminListReviews(ctx context.Context, req *pb.AdminListRequest) (*pb.AdminListReviewsResponse, error) {
	reviews, total, err := h.svc.AdminListReviews(ctx, int(req.Limit), int(req.Offset))
	if err != nil {
		return nil, h.internalErr("AdminListReviews", err)
	}
	items := make([]*pb.AdminReviewRecord, 0, len(reviews))
	for i := range reviews {
		rv := &reviews[i]
		items = append(items, &pb.AdminReviewRecord{
			ReviewId:   rv.ID.String(),
			BookingId:  rv.BookingID.String(),
			ListingId:  rv.ListingID.String(),
			AuthorId:   rv.AuthorID.String(),
			ReviewType: rv.ReviewType,
			Rating:     rv.Rating,
			Comment:    rv.Comment,
			CreatedAt:  timestamppb.New(rv.CreatedAt),
		})
	}
	return &pb.AdminListReviewsResponse{Reviews: items, Total: total}, nil
}

func (h *Handler) AdminDeleteReview(ctx context.Context, req *pb.AdminReviewIDRequest) (*emptypb.Empty, error) {
	reviewID, err := uuid.Parse(req.ReviewId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid review_id")
	}
	if err = h.svc.AdminDeleteReview(ctx, reviewID); err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "review not found")
		}
		return nil, h.internalErr("AdminDeleteReview", err)
	}
	return &emptypb.Empty{}, nil
}

func toCategoryWithCountPB(c *postgres.CategoryWithCount) *pb.AdminCategoryWithCount {
	return &pb.AdminCategoryWithCount{
		Id:           c.ID,
		ParentId:     c.ParentID,
		NameRu:       c.NameRu,
		NameEn:       c.NameEn,
		Slug:         c.Slug,
		SortOrder:    c.SortOrder,
		ListingCount: c.ListingCount,
	}
}
