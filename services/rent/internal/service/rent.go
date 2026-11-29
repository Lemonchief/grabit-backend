package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/GrabIt-org/grabit-backend/services/rent/internal/client/rabbitmq"
	"github.com/GrabIt-org/grabit-backend/services/rent/internal/config"
	"github.com/GrabIt-org/grabit-backend/services/rent/internal/repository/postgres"
	"github.com/disintegration/imaging"
	"github.com/google/uuid"

	// Регистрирует WebP-декодер: imaging.Decode сам по себе WebP не понимает,
	// а проверка типа файла его разрешает (image/webp).
	_ "golang.org/x/image/webp"
)

var ErrListingLimitReached = errors.New("listing limit reached: upgrade to premium")

// ─── Interfaces ───────────────────────────────────────────────────────────────

// UserProfile — минимальный срез данных пользователя, нужный Rent Service.
type UserProfile struct {
	IsPremium bool
}

// UserClient — интерфейс для обращения к User Service.
type UserClient interface {
	GetUserProfileByID(ctx context.Context, userID string) (UserProfile, error)
	GetUserPhone(ctx context.Context, userID string) (string, error)
}

type RentRepository interface {
	// Categories
	GetCategories(ctx context.Context, parentID *int32) ([]postgres.Category, error)

	// Listings
	CreateListing(ctx context.Context, p postgres.CreateListingParams) (*postgres.Listing, error)
	UpdateListing(ctx context.Context, listingID uuid.UUID, p postgres.UpdateListingParams) error
	GetListing(ctx context.Context, listingID uuid.UUID) (*postgres.Listing, error)
	SetListingStatus(ctx context.Context, listingID uuid.UUID, status string) error
	SearchListings(ctx context.Context, p postgres.SearchListingsParams) ([]postgres.Listing, int64, error)
	GetOwnerListings(ctx context.Context, p postgres.GetOwnerListingsParams) ([]postgres.Listing, int64, error)
	ReplaceAttributes(ctx context.Context, listingID uuid.UUID, attrs []postgres.ListingAttribute) error

	// Media
	CreateMedia(ctx context.Context, listingID uuid.UUID, url, mediaType string, sortOrder int32) (*postgres.ListingMedia, error)
	GetMedia(ctx context.Context, mediaID uuid.UUID) (*postgres.ListingMedia, error)
	DeleteMedia(ctx context.Context, mediaID uuid.UUID) error
	CountMediaByType(ctx context.Context, listingID uuid.UUID, mediaType string) (int, error)
	GetMediaByListingID(ctx context.Context, listingID uuid.UUID) ([]*postgres.ListingMedia, error)
	ReorderMedia(ctx context.Context, listingID uuid.UUID, mediaType string, items []postgres.ReorderItem) error

	// Availability
	ReplaceAvailability(ctx context.Context, listingID uuid.UUID, periods []postgres.AvailabilityPeriod) error
	GetAvailableHours(ctx context.Context, listingID uuid.UUID, date time.Time) ([]int32, error)
	GetListingCalendar(ctx context.Context, listingID uuid.UUID, year, month int) ([]postgres.CalendarDay, error)

	// Bookings
	CheckAvailability(ctx context.Context, listingID uuid.UUID, quantity int32, start, end time.Time, excludeID *uuid.UUID) error
	CreateBooking(ctx context.Context, p postgres.CreateBookingParams) (*postgres.Booking, error)
	GetBooking(ctx context.Context, bookingID uuid.UUID) (*postgres.Booking, error)
	ListBookings(ctx context.Context, p postgres.ListBookingsParams) ([]postgres.BookingListItem, int64, error)
	HasReview(ctx context.Context, bookingID, authorID uuid.UUID) (bool, error)
	UpdateBookingStatus(ctx context.Context, bookingID uuid.UUID, status string, cancelledBy *string) (*postgres.Booking, error)
	ExtendBooking(ctx context.Context, bookingID uuid.UUID, newEnd time.Time) (*postgres.Booking, error)
	ExpirePendingBookings(ctx context.Context) ([]postgres.Booking, error)
	ActivateApprovedBookings(ctx context.Context) ([]postgres.Booking, error)
	CompleteActiveBookings(ctx context.Context) ([]postgres.Booking, error)

	// Booking Extensions
	CreateExtensionRequest(ctx context.Context, bookingID uuid.UUID, newEndTime time.Time) (*postgres.BookingExtension, error)
	GetPendingExtension(ctx context.Context, bookingID uuid.UUID) (*postgres.BookingExtension, error)
	UpdateExtensionStatus(ctx context.Context, extensionID uuid.UUID, status string) (*postgres.BookingExtension, error)
	RejectPendingExtension(ctx context.Context, bookingID uuid.UUID) (*postgres.BookingExtension, error)

	// Reviews
	CreateReview(ctx context.Context, p postgres.CreateReviewParams) (*postgres.Review, error)
	ListListingReviews(ctx context.Context, listingID uuid.UUID, page, pageSize int32, sort string, ratingFilter []int32) ([]postgres.Review, int64, error)
	ListUserReviews(ctx context.Context, userID uuid.UUID, page, pageSize int32, sort string, ratingFilter []int32) ([]postgres.Review, int64, error)
	UpdateListingRating(ctx context.Context, listingID uuid.UUID, newAvg float64, newCount int32) error

	// Premium
	CountActiveListingsByOwner(ctx context.Context, ownerID uuid.UUID) (int64, error)
	UpdateOwnerPremiumStatus(ctx context.Context, ownerID uuid.UUID, isPremium bool) error
	UpdateRenterPremiumInBookings(ctx context.Context, renterID uuid.UUID, isPremium bool) error

	// Admin
	GetListingOwnerID(ctx context.Context, listingID uuid.UUID) (uuid.UUID, error)
	AdminGetListing(ctx context.Context, listingID uuid.UUID) (*postgres.Listing, error)
	AdminListListings(ctx context.Context, limit, offset int) ([]postgres.Listing, int64, error)
	AdminListBookings(ctx context.Context, limit, offset int, status *string) ([]postgres.BookingListItem, int64, error)
	GetCategoriesWithCount(ctx context.Context) ([]postgres.CategoryWithCount, error)
	CreateCategory(ctx context.Context, nameRu, nameEn, slug string, parentID *int32, sortOrder int32) (postgres.Category, error)
	UpdateCategory(ctx context.Context, id int32, nameRu, nameEn string) (postgres.Category, error)
	AdminMigrateAndDeleteCategory(ctx context.Context, fromID, toID int32) (int64, error)
	CountListingsByStatus(ctx context.Context) (map[string]int64, error)
	CountBookingsByStatus(ctx context.Context) (map[string]int64, error)
	SumCompletedRevenue(ctx context.Context) (float64, error)
	CountTotalReviews(ctx context.Context) (int64, error)
	AdminDeleteListingWithCascade(ctx context.Context, listingID uuid.UUID) (int64, error)
	AdminPauseUserListings(ctx context.Context, ownerID uuid.UUID) (int64, error)
	AdminCancelUserBookings(ctx context.Context, userID uuid.UUID) (int64, error)
	AdminListAllReviews(ctx context.Context, limit, offset int) ([]postgres.Review, int64, error)
	AdminDeleteReview(ctx context.Context, reviewID uuid.UUID) (*postgres.Review, error)
	RecalcListingRating(ctx context.Context, listingID uuid.UUID) error
}

type MediaStorage interface {
	UploadMedia(ctx context.Context, listingID, mediaID uuid.UUID, data []byte) (string, error)
	DeleteMedia(ctx context.Context, objectKey string) error
	URL(objectKey string) string
	GenerateVideoUploadURL(ctx context.Context, objectKey string) (string, error)
	ObjectExists(ctx context.Context, objectKey string) (bool, error)
}

type EventPublisher interface {
	PublishBookingEvent(ctx context.Context, event rabbitmq.BookingEvent) error
	PublishReviewEvent(ctx context.Context, event rabbitmq.ReviewCreatedEvent) error
}

// ─── Service ──────────────────────────────────────────────────────────────────

type RentService struct {
	log        *slog.Logger
	repo       RentRepository
	storage    MediaStorage
	publisher  EventPublisher
	userClient UserClient
	mediaCfg   config.MediaConfig
}

func New(log *slog.Logger, repo RentRepository, storage MediaStorage, publisher EventPublisher, userClient UserClient, mediaCfg config.MediaConfig) *RentService {
	return &RentService{log: log, repo: repo, storage: storage, publisher: publisher, userClient: userClient, mediaCfg: mediaCfg}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Categories
// ═══════════════════════════════════════════════════════════════════════════════

func (s *RentService) GetCategories(ctx context.Context, parentID *int32) ([]postgres.Category, error) {
	return s.repo.GetCategories(ctx, parentID)
}

// ═══════════════════════════════════════════════════════════════════════════════
// Listings
// ═══════════════════════════════════════════════════════════════════════════════

func (s *RentService) CreateListing(ctx context.Context, ownerID uuid.UUID, p postgres.CreateListingParams) (*postgres.Listing, error) {
	p.OwnerID = ownerID

	count, err := s.repo.CountActiveListingsByOwner(ctx, ownerID)
	if err != nil {
		return nil, fmt.Errorf("service.CreateListing: count listings: %w", err)
	}
	if count >= 3 {
		profile, err := s.userClient.GetUserProfileByID(ctx, ownerID.String())
		if err != nil {
			s.log.Warn("CreateListing: failed to check premium status, treating as non-premium", "owner_id", ownerID, "error", err)
			return nil, ErrListingLimitReached
		}
		if !profile.IsPremium {
			return nil, ErrListingLimitReached
		}
		p.OwnerIsPremium = true
	} else {
		profile, err := s.userClient.GetUserProfileByID(ctx, ownerID.String())
		if err != nil {
			s.log.Warn("CreateListing: failed to get user profile, defaulting owner_is_premium=false", "owner_id", ownerID, "error", err)
		} else {
			p.OwnerIsPremium = profile.IsPremium
		}
	}

	listing, err := s.repo.CreateListing(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("service.CreateListing: %w", err)
	}
	s.log.Info("listing created", "id", listing.ID, "owner_id", ownerID)
	s.resolveListingMedia(listing)
	return listing, nil
}

func (s *RentService) UpdateListing(ctx context.Context, callerID uuid.UUID, listingID uuid.UUID, p postgres.UpdateListingParams, attrs []postgres.ListingAttribute) (*postgres.Listing, error) {
	existing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return nil, err
	}
	if existing.OwnerID != callerID {
		return nil, postgres.ErrForbidden
	}

	if err = s.repo.UpdateListing(ctx, listingID, p); err != nil {
		return nil, fmt.Errorf("service.UpdateListing: %w", err)
	}
	if len(attrs) > 0 {
		if err = s.repo.ReplaceAttributes(ctx, listingID, attrs); err != nil {
			return nil, fmt.Errorf("service.UpdateListing attrs: %w", err)
		}
	}
	listing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return nil, err
	}
	s.resolveListingMedia(listing)
	return listing, nil
}

func (s *RentService) DeleteListing(ctx context.Context, callerID, listingID uuid.UUID) error {
	existing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return err
	}
	if existing.OwnerID != callerID {
		return postgres.ErrForbidden
	}

	if media, err := s.repo.GetMediaByListingID(ctx, listingID); err == nil {
		for _, m := range media {
			if delErr := s.storage.DeleteMedia(ctx, m.ObjectKey); delErr != nil {
				s.log.Warn("DeleteListing: storage cleanup failed", "key", m.ObjectKey, "err", delErr)
			}
		}
	}

	return s.repo.SetListingStatus(ctx, listingID, "deleted")
}

func (s *RentService) GetListing(ctx context.Context, listingID uuid.UUID) (*postgres.Listing, error) {
	listing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return nil, err
	}
	s.resolveListingMedia(listing)
	return listing, nil
}

func (s *RentService) SearchListings(ctx context.Context, p postgres.SearchListingsParams) ([]postgres.Listing, int64, error) {
	listings, total, err := s.repo.SearchListings(ctx, p)
	if err != nil {
		return nil, 0, err
	}
	for i := range listings {
		s.resolveListingMedia(&listings[i])
	}
	return listings, total, nil
}

func (s *RentService) GetMyListings(ctx context.Context, ownerID uuid.UUID, status *string, page, pageSize int32) ([]postgres.Listing, int64, error) {
	listings, total, err := s.repo.GetOwnerListings(ctx, postgres.GetOwnerListingsParams{
		OwnerID:  ownerID,
		Status:   status,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		return nil, 0, err
	}
	for i := range listings {
		s.resolveListingMedia(&listings[i])
	}
	return listings, total, nil
}

func (s *RentService) PauseListing(ctx context.Context, callerID, listingID uuid.UUID) (*postgres.Listing, error) {
	return s.setListingStatus(ctx, callerID, listingID, "paused", "active")
}

func (s *RentService) ResumeListing(ctx context.Context, callerID, listingID uuid.UUID) (*postgres.Listing, error) {
	return s.setListingStatus(ctx, callerID, listingID, "active", "paused")
}

func (s *RentService) setListingStatus(ctx context.Context, callerID, listingID uuid.UUID, newStatus, expectedStatus string) (*postgres.Listing, error) {
	existing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return nil, err
	}
	if existing.OwnerID != callerID {
		return nil, postgres.ErrForbidden
	}
	if existing.Status != expectedStatus {
		return nil, postgres.ErrInvalidState
	}
	if err = s.repo.SetListingStatus(ctx, listingID, newStatus); err != nil {
		return nil, err
	}
	existing.Status = newStatus
	s.resolveListingMedia(existing)
	return existing, nil
}

func (s *RentService) resolveListingMedia(l *postgres.Listing) {
	for i := range l.Media {
		l.Media[i].ObjectKey = s.storage.URL(l.Media[i].ObjectKey)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Media
// ═══════════════════════════════════════════════════════════════════════════════

// VideoUploadURL содержит presigned URL и objectKey для прямой загрузки видео в MinIO.
type VideoUploadURL struct {
	UploadURL string
	ObjectKey string
}

func (s *RentService) UploadPhoto(ctx context.Context, callerID, listingID uuid.UUID, data []byte, sortOrder int32) (*postgres.ListingMedia, error) {
	existing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return nil, err
	}
	if existing.OwnerID != callerID {
		return nil, postgres.ErrForbidden
	}

	count, err := s.repo.CountMediaByType(ctx, listingID, "photo")
	if err != nil {
		return nil, fmt.Errorf("service.UploadPhoto: count: %w", err)
	}
	if count >= s.mediaCfg.MaxPhotos {
		return nil, postgres.ErrMediaLimitReached
	}

	if sortOrder < 1 || int(sortOrder) > s.mediaCfg.MaxPhotos {
		return nil, postgres.ErrInvalidSortOrder
	}

	ct := http.DetectContentType(data)
	switch ct {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return nil, postgres.ErrUnsupportedFileType
	}

	compressed, err := compressPhoto(data)
	if err != nil {
		return nil, fmt.Errorf("service.UploadPhoto: compress: %w", err)
	}

	mediaID := uuid.New()
	objectKey, err := s.storage.UploadMedia(ctx, listingID, mediaID, compressed)
	if err != nil {
		return nil, fmt.Errorf("service.UploadPhoto: upload: %w", err)
	}

	m, err := s.repo.CreateMedia(ctx, listingID, objectKey, "photo", sortOrder)
	if err != nil {
		return nil, fmt.Errorf("service.UploadPhoto: db: %w", err)
	}
	m.ObjectKey = s.storage.URL(m.ObjectKey)
	return m, nil
}

func (s *RentService) GetVideoUploadURL(ctx context.Context, callerID, listingID uuid.UUID) (*VideoUploadURL, error) {
	existing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return nil, err
	}
	if existing.OwnerID != callerID {
		return nil, postgres.ErrForbidden
	}

	count, err := s.repo.CountMediaByType(ctx, listingID, "video")
	if err != nil {
		return nil, fmt.Errorf("service.GetVideoUploadURL: count: %w", err)
	}
	if count >= s.mediaCfg.MaxVideos {
		return nil, postgres.ErrMediaLimitReached
	}

	mediaID := uuid.New()
	objectKey := listingID.String() + "/" + mediaID.String() + ".mp4"

	uploadURL, err := s.storage.GenerateVideoUploadURL(ctx, objectKey)
	if err != nil {
		return nil, fmt.Errorf("service.GetVideoUploadURL: presign: %w", err)
	}
	return &VideoUploadURL{UploadURL: uploadURL, ObjectKey: objectKey}, nil
}

func (s *RentService) ConfirmVideoUpload(ctx context.Context, callerID, listingID uuid.UUID, objectKey string, sortOrder int32) (*postgres.ListingMedia, error) {
	existing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return nil, err
	}
	if existing.OwnerID != callerID {
		return nil, postgres.ErrForbidden
	}

	if !strings.HasPrefix(objectKey, listingID.String()+"/") {
		return nil, postgres.ErrForbidden
	}

	if sortOrder < 1 || int(sortOrder) > s.mediaCfg.MaxVideos {
		return nil, postgres.ErrInvalidSortOrder
	}

	exists, err := s.storage.ObjectExists(ctx, objectKey)
	if err != nil {
		return nil, fmt.Errorf("service.ConfirmVideoUpload: stat: %w", err)
	}
	if !exists {
		s.log.Warn("ConfirmVideoUpload: object not in MinIO — прямой PUT на presigned URL (шаг 2) скорее всего не выполнен",
			"object_key", objectKey, "listing_id", listingID, "caller_id", callerID)
		return nil, postgres.ErrNotFound
	}

	m, err := s.repo.CreateMedia(ctx, listingID, objectKey, "video", sortOrder)
	if err != nil {
		return nil, fmt.Errorf("service.ConfirmVideoUpload: db: %w", err)
	}
	m.ObjectKey = s.storage.URL(m.ObjectKey)
	return m, nil
}

func compressPhoto(data []byte) ([]byte, error) {
	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		return nil, fmt.Errorf("compressPhoto decode: %w", err)
	}
	img = imaging.Fit(img, 2048, 2048, imaging.Lanczos)
	var buf bytes.Buffer
	if err = imaging.Encode(&buf, img, imaging.JPEG, imaging.JPEGQuality(85)); err != nil {
		return nil, fmt.Errorf("compressPhoto encode: %w", err)
	}
	return buf.Bytes(), nil
}

func (s *RentService) DeleteMedia(ctx context.Context, callerID uuid.UUID, mediaID uuid.UUID) error {
	m, err := s.repo.GetMedia(ctx, mediaID)
	if err != nil {
		return err
	}
	listing, err := s.repo.GetListing(ctx, m.ListingID)
	if err != nil {
		return err
	}
	if listing.OwnerID != callerID {
		return postgres.ErrForbidden
	}
	if err = s.storage.DeleteMedia(ctx, m.ObjectKey); err != nil {
		return fmt.Errorf("service.DeleteMedia: storage: %w", err)
	}
	return s.repo.DeleteMedia(ctx, mediaID)
}

func (s *RentService) ReorderMedia(ctx context.Context, callerID, listingID uuid.UUID, mediaType string, items []postgres.ReorderItem) error {
	existing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return err
	}
	if existing.OwnerID != callerID {
		return postgres.ErrForbidden
	}
	if len(items) == 0 {
		return nil
	}

	maxOrder := int32(s.mediaCfg.MaxPhotos)
	if mediaType == "video" {
		maxOrder = int32(s.mediaCfg.MaxVideos)
	}

	seen := make(map[int32]struct{}, len(items))
	for _, item := range items {
		if item.SortOrder < 1 || item.SortOrder > maxOrder {
			return postgres.ErrInvalidSortOrder
		}
		if _, dup := seen[item.SortOrder]; dup {
			return postgres.ErrDuplicateSortOrder
		}
		seen[item.SortOrder] = struct{}{}
	}

	count, err := s.repo.CountMediaByType(ctx, listingID, mediaType)
	if err != nil {
		return fmt.Errorf("service.ReorderMedia: %w", err)
	}
	if count != len(items) {
		return postgres.ErrMediaCountMismatch
	}

	return s.repo.ReorderMedia(ctx, listingID, mediaType, items)
}

func (s *RentService) ReplaceAttributes(ctx context.Context, listingID uuid.UUID, attrs []postgres.ListingAttribute) error {
	return s.repo.ReplaceAttributes(ctx, listingID, attrs)
}

// ═══════════════════════════════════════════════════════════════════════════════
// Availability
// ═══════════════════════════════════════════════════════════════════════════════

func (s *RentService) SetAvailability(ctx context.Context, callerID, listingID uuid.UUID, periods []postgres.AvailabilityPeriod) error {
	existing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return err
	}
	if existing.OwnerID != callerID {
		return postgres.ErrForbidden
	}
	return s.repo.ReplaceAvailability(ctx, listingID, periods)
}

func (s *RentService) GetAvailableSlots(ctx context.Context, listingID uuid.UUID, date time.Time) ([]int32, error) {
	return s.repo.GetAvailableHours(ctx, listingID, date)
}

func (s *RentService) GetListingCalendar(ctx context.Context, listingID uuid.UUID, year, month int) ([]postgres.CalendarDay, error) {
	return s.repo.GetListingCalendar(ctx, listingID, year, month)
}

// ═══════════════════════════════════════════════════════════════════════════════
// Bookings
// ═══════════════════════════════════════════════════════════════════════════════

func (s *RentService) CreateBooking(ctx context.Context, renterID uuid.UUID, listingID uuid.UUID, quantity int32, start, end time.Time) (*postgres.Booking, error) {
	listing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return nil, err
	}
	if listing.OwnerID == renterID {
		return nil, fmt.Errorf("%w: cannot book own listing", postgres.ErrForbidden)
	}

	if err = s.repo.CheckAvailability(ctx, listingID, quantity, start, end, nil); err != nil {
		return nil, err
	}

	hours := end.Sub(start).Hours()
	totalPrice := float64(listing.PricePerHour) * float64(quantity) * hours

	var renterIsPremium bool
	if profile, err := s.userClient.GetUserProfileByID(ctx, renterID.String()); err == nil {
		renterIsPremium = profile.IsPremium
	} else {
		s.log.Warn("CreateBooking: failed to get renter profile, treating as non-premium", "renter_id", renterID, "error", err)
	}

	booking, err := s.repo.CreateBooking(ctx, postgres.CreateBookingParams{
		ListingID:       listingID,
		RenterID:        renterID,
		Quantity:        quantity,
		StartTime:       start,
		EndTime:         end,
		TotalPrice:      totalPrice,
		RenterIsPremium: renterIsPremium,
	})
	if err != nil {
		return nil, err
	}

	if s.publisher != nil {
		event := rabbitmq.BookingEvent{
			EventType:       "booking.created",
			BookingID:       booking.ID.String(),
			ListingID:       listing.ID.String(),
			ListingTitle:    listing.Title,
			RecipientUserID: listing.OwnerID.String(),
			ActorUserID:     renterID.String(),
			Role:            "owner",
			StartTime:       start.Format(time.RFC3339),
			EndTime:         end.Format(time.RFC3339),
		}
		if err = s.publisher.PublishBookingEvent(ctx, event); err != nil {
			s.log.Warn("failed to publish booking.created", "error", err)
		}
	}
	return booking, nil
}

func (s *RentService) GetBooking(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error) {
	b, err := s.repo.GetBooking(ctx, bookingID)
	if err != nil {
		return nil, err
	}
	// GetListingOwnerID не фильтрует по статусу — работает даже для удалённых объявлений.
	ownerID, err := s.repo.GetListingOwnerID(ctx, b.ListingID)
	if err != nil {
		return nil, err
	}
	if b.RenterID != callerID && ownerID != callerID {
		return nil, postgres.ErrForbidden
	}
	if b.Status == "active" {
		if ext, extErr := s.repo.GetPendingExtension(ctx, bookingID); extErr == nil {
			b.PendingExtension = ext
		}
	}
	s.fillBookingPhones(ctx, b, ownerID)
	if hasMyReview, err := s.repo.HasReview(ctx, b.ID, callerID); err != nil {
		s.log.Warn("GetBooking: failed to check review status", "booking_id", b.ID, "error", err)
	} else {
		b.HasMyReview = hasMyReview
	}
	return b, nil
}

// fillBookingPhones подставляет телефоны участников при статусах approved/active/completed.
func (s *RentService) fillBookingPhones(ctx context.Context, b *postgres.Booking, ownerID uuid.UUID) {
	if b.Status != "approved" && b.Status != "active" && b.Status != "completed" {
		return
	}
	if s.userClient == nil {
		return
	}
	if phone, err := s.userClient.GetUserPhone(ctx, ownerID.String()); err == nil {
		b.OwnerPhone = phone
	} else {
		s.log.Warn("fillBookingPhones: failed to get owner phone", "owner_id", ownerID, "error", err)
	}
	if phone, err := s.userClient.GetUserPhone(ctx, b.RenterID.String()); err == nil {
		b.RenterPhone = phone
	} else {
		s.log.Warn("fillBookingPhones: failed to get renter phone", "renter_id", b.RenterID, "error", err)
	}
}

func (s *RentService) GetRenterBookings(ctx context.Context, renterID uuid.UUID, status *string, page, pageSize int32) ([]postgres.BookingListItem, int64, error) {
	items, total, err := s.repo.ListBookings(ctx, postgres.ListBookingsParams{
		RenterID: &renterID,
		CallerID: &renterID,
		Status:   status,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		return nil, 0, err
	}
	s.transformCoverURLs(items)
	return items, total, nil
}

func (s *RentService) GetOwnerBookings(ctx context.Context, ownerID uuid.UUID, status *string, page, pageSize int32) ([]postgres.BookingListItem, int64, error) {
	items, total, err := s.repo.ListBookings(ctx, postgres.ListBookingsParams{
		OwnerID:  &ownerID,
		CallerID: &ownerID,
		Status:   status,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		return nil, 0, err
	}
	s.transformCoverURLs(items)
	return items, total, nil
}

func (s *RentService) GetListingBookings(ctx context.Context, callerID, listingID uuid.UUID, status *string, page, pageSize int32) ([]postgres.BookingListItem, int64, error) {
	listing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return nil, 0, err
	}
	if listing.OwnerID != callerID {
		return nil, 0, postgres.ErrForbidden
	}
	items, total, err := s.repo.ListBookings(ctx, postgres.ListBookingsParams{
		ListingID: &listingID,
		CallerID:  &callerID,
		Status:    status,
		Page:      page,
		PageSize:  pageSize,
	})
	if err != nil {
		return nil, 0, err
	}
	s.transformCoverURLs(items)
	return items, total, nil
}

func (s *RentService) transformCoverURLs(items []postgres.BookingListItem) {
	for i := range items {
		if items[i].Listing.CoverURL != "" {
			items[i].Listing.CoverURL = s.storage.URL(items[i].Listing.CoverURL)
		}
	}
}

func (s *RentService) ApproveBooking(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error) {
	b, l, err := s.transitionBooking(ctx, callerID, bookingID, "approved", nil, func(b *postgres.Booking, listing *postgres.Listing) error {
		if listing.OwnerID != callerID {
			return postgres.ErrForbidden
		}
		if b.Status != "pending" {
			return postgres.ErrInvalidState
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishBookingEvent(ctx, "booking.confirmed", b, l, callerID, b.RenterID)
	return b, nil
}

func (s *RentService) RejectBooking(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error) {
	b, l, err := s.transitionBooking(ctx, callerID, bookingID, "rejected", nil, func(b *postgres.Booking, listing *postgres.Listing) error {
		if listing.OwnerID != callerID {
			return postgres.ErrForbidden
		}
		if b.Status != "pending" {
			return postgres.ErrInvalidState
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishBookingEvent(ctx, "booking.rejected", b, l, callerID, b.RenterID)
	return b, nil
}

func (s *RentService) CancelBooking(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error) {
	isOwner := false
	cancelledBy := "renter"

	b, l, err := s.transitionBooking(ctx, callerID, bookingID, "cancelled", &cancelledBy, func(b *postgres.Booking, listing *postgres.Listing) error {
		isOwner = listing.OwnerID == callerID
		isRenter := b.RenterID == callerID
		if !isOwner && !isRenter {
			return postgres.ErrForbidden
		}
		switch b.Status {
		case "pending":
			if !isRenter {
				return postgres.ErrForbidden
			}
		case "approved":
			if time.Until(b.StartTime) <= 24*time.Hour {
				return postgres.ErrInvalidState
			}
		default:
			return postgres.ErrInvalidState
		}
		if isOwner {
			cancelledBy = "owner"
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	recipientID := l.OwnerID
	if isOwner {
		recipientID = b.RenterID
	}
	s.publishBookingEvent(ctx, "booking.cancelled", b, l, callerID, recipientID)
	return b, nil
}

func (s *RentService) MarkNoShow(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error) {
	b, l, err := s.transitionBooking(ctx, callerID, bookingID, "no_show", nil, func(b *postgres.Booking, listing *postgres.Listing) error {
		if listing.OwnerID != callerID {
			return postgres.ErrForbidden
		}
		if b.Status != "active" {
			return postgres.ErrInvalidState
		}
		if time.Since(b.StartTime) > 60*time.Minute {
			return postgres.ErrInvalidState
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishBookingEvent(ctx, "booking.no_show", b, l, callerID, b.RenterID)
	return b, nil
}

func (s *RentService) RequestExtension(ctx context.Context, callerID, bookingID uuid.UUID, newEndTime time.Time) (*postgres.BookingExtension, error) {
	b, err := s.repo.GetBooking(ctx, bookingID)
	if err != nil {
		return nil, err
	}
	if b.RenterID != callerID {
		return nil, postgres.ErrForbidden
	}
	if b.Status != "active" {
		return nil, postgres.ErrInvalidState
	}
	if !newEndTime.After(b.EndTime) {
		return nil, fmt.Errorf("%w: new end must be after current end", postgres.ErrInvalidState)
	}
	if !newEndTime.After(time.Now()) {
		return nil, fmt.Errorf("%w: new end must be in the future", postgres.ErrInvalidState)
	}
	if err = s.repo.CheckAvailability(ctx, b.ListingID, b.Quantity, b.EndTime, newEndTime, &b.ID); err != nil {
		return nil, err
	}
	ext, err := s.repo.CreateExtensionRequest(ctx, bookingID, newEndTime)
	if err != nil {
		return nil, err
	}
	listing, err := s.repo.GetListing(ctx, b.ListingID)
	if err == nil {
		s.publishBookingEvent(ctx, "booking.extension_requested", b, listing, b.RenterID, listing.OwnerID)
	}
	return ext, nil
}

func (s *RentService) ApproveExtension(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error) {
	b, err := s.repo.GetBooking(ctx, bookingID)
	if err != nil {
		return nil, err
	}
	listing, err := s.repo.GetListing(ctx, b.ListingID)
	if err != nil {
		return nil, err
	}
	if listing.OwnerID != callerID {
		return nil, postgres.ErrForbidden
	}
	if b.Status != "active" {
		return nil, postgres.ErrInvalidState
	}
	ext, err := s.repo.GetPendingExtension(ctx, bookingID)
	if err != nil {
		return nil, err
	}
	if ext == nil {
		return nil, postgres.ErrNotFound
	}
	// повторная проверка доступности — мог появиться конфликт за время ожидания
	if err = s.repo.CheckAvailability(ctx, b.ListingID, b.Quantity, b.EndTime, ext.NewEndTime, &b.ID); err != nil {
		return nil, err
	}
	updated, err := s.repo.ExtendBooking(ctx, bookingID, ext.NewEndTime)
	if err != nil {
		return nil, err
	}
	if _, err = s.repo.UpdateExtensionStatus(ctx, ext.ID, "approved"); err != nil {
		return nil, err
	}
	s.publishBookingEvent(ctx, "booking.extended", updated, listing, listing.OwnerID, b.RenterID)
	return updated, nil
}

func (s *RentService) RejectExtension(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.BookingExtension, error) {
	b, err := s.repo.GetBooking(ctx, bookingID)
	if err != nil {
		return nil, err
	}
	listing, err := s.repo.GetListing(ctx, b.ListingID)
	if err != nil {
		return nil, err
	}
	if listing.OwnerID != callerID {
		return nil, postgres.ErrForbidden
	}
	if b.Status != "active" {
		return nil, postgres.ErrInvalidState
	}
	ext, err := s.repo.GetPendingExtension(ctx, bookingID)
	if err != nil {
		return nil, err
	}
	if ext == nil {
		return nil, postgres.ErrNotFound
	}
	updated, err := s.repo.UpdateExtensionStatus(ctx, ext.ID, "rejected")
	if err != nil {
		return nil, err
	}
	s.publishBookingEvent(ctx, "booking.extension_rejected", b, listing, listing.OwnerID, b.RenterID)
	return updated, nil
}

// ═══════════════════════════════════════════════════════════════════════════════
// Reviews
// ═══════════════════════════════════════════════════════════════════════════════

func (s *RentService) CreateReview(ctx context.Context, callerID uuid.UUID, bookingID uuid.UUID, reviewType string, rating int32, comment string) (*postgres.Review, error) {
	b, err := s.repo.GetBooking(ctx, bookingID)
	if err != nil {
		return nil, err
	}
	listing, err := s.repo.GetListing(ctx, b.ListingID)
	if err != nil {
		return nil, err
	}

	var targetID *uuid.UUID
	switch reviewType {
	case "owner_to_renter":
		if listing.OwnerID != callerID {
			return nil, postgres.ErrForbidden
		}
		// owner оставляет отзыв при completed или no_show
		if b.Status != "completed" && b.Status != "no_show" {
			return nil, postgres.ErrInvalidState
		}
		targetID = &b.RenterID
	case "renter_to_listing":
		if b.RenterID != callerID {
			return nil, postgres.ErrForbidden
		}
		// renter оставляет отзыв при completed или если owner отменил approved-бронь
		ownerCancelled := b.Status == "cancelled" && b.CancelledBy != nil && *b.CancelledBy == "owner"
		if b.Status != "completed" && !ownerCancelled {
			return nil, postgres.ErrInvalidState
		}
	default:
		return nil, fmt.Errorf("unknown review_type %q", reviewType)
	}

	var authorIsPremium bool
	if profile, err := s.userClient.GetUserProfileByID(ctx, callerID.String()); err == nil {
		authorIsPremium = profile.IsPremium
	} else {
		s.log.Warn("CreateReview: failed to get author profile", "author_id", callerID, "error", err)
	}

	review, err := s.repo.CreateReview(ctx, postgres.CreateReviewParams{
		BookingID:       bookingID,
		ListingID:       b.ListingID,
		AuthorID:        callerID,
		TargetID:        targetID,
		ReviewType:      reviewType,
		Rating:          rating,
		Comment:         comment,
		AuthorIsPremium: authorIsPremium,
	})
	if err != nil {
		return nil, err
	}

	// Update listing rating for renter_to_listing reviews
	if reviewType == "renter_to_listing" {
		newCount := listing.ReviewCount + 1
		newAvg := (listing.AvgRating*float64(listing.ReviewCount) + float64(rating)) / float64(newCount)
		if err = s.repo.UpdateListingRating(ctx, b.ListingID, newAvg, newCount); err != nil {
			s.log.Warn("failed to update listing rating", "error", err, "listing_id", b.ListingID)
		}
	}

	if s.publisher != nil {
		var event rabbitmq.ReviewCreatedEvent
		switch reviewType {
		case "owner_to_renter":
			event = rabbitmq.ReviewCreatedEvent{
				UserID:       b.RenterID.String(),
				ActorUserID:  callerID.String(),
				Role:         "renter",
				Rating:       float64(rating),
				ListingID:    b.ListingID.String(),
				ListingTitle: listing.Title,
			}
		case "renter_to_listing":
			event = rabbitmq.ReviewCreatedEvent{
				UserID:       listing.OwnerID.String(),
				ActorUserID:  callerID.String(),
				Role:         "owner",
				Rating:       float64(rating),
				ListingID:    b.ListingID.String(),
				ListingTitle: listing.Title,
			}
		}
		if err = s.publisher.PublishReviewEvent(ctx, event); err != nil {
			s.log.Warn("failed to publish review.created", "error", err)
		}
	}

	return review, nil
}

func (s *RentService) GetListingReviews(ctx context.Context, listingID uuid.UUID, page, pageSize int32, sort string, ratingFilter []int32) ([]postgres.Review, int64, error) {
	return s.repo.ListListingReviews(ctx, listingID, page, pageSize, sort, ratingFilter)
}

func (s *RentService) GetUserReviews(ctx context.Context, userID uuid.UUID, page, pageSize int32, sort string, ratingFilter []int32) ([]postgres.Review, int64, error) {
	return s.repo.ListUserReviews(ctx, userID, page, pageSize, sort, ratingFilter)
}

// ═══════════════════════════════════════════════════════════════════════════════
// Auto-transitions
// ═══════════════════════════════════════════════════════════════════════════════

func (s *RentService) RunAutoTransitions(ctx context.Context) {
	if bookings, err := s.repo.ExpirePendingBookings(ctx); err != nil {
		s.log.Warn("ExpirePendingBookings failed", "error", err)
	} else {
		for i := range bookings {
			s.notifyAutoTransition(ctx, "booking.expired", &bookings[i])
		}
	}

	if bookings, err := s.repo.ActivateApprovedBookings(ctx); err != nil {
		s.log.Warn("ActivateApprovedBookings failed", "error", err)
	} else {
		for i := range bookings {
			s.notifyAutoTransition(ctx, "booking.active", &bookings[i])
		}
	}

	if bookings, err := s.repo.CompleteActiveBookings(ctx); err != nil {
		s.log.Warn("CompleteActiveBookings failed", "error", err)
	} else {
		for i := range bookings {
			s.notifyAutoTransition(ctx, "booking.completed", &bookings[i])
			// авто-отклонение pending extension, если владелец не успел ответить
			if _, extErr := s.repo.RejectPendingExtension(ctx, bookings[i].ID); extErr != nil {
				s.log.Warn("RejectPendingExtension failed", "error", extErr, "booking_id", bookings[i].ID)
			}
		}
	}
}

func (s *RentService) notifyAutoTransition(ctx context.Context, eventType string, b *postgres.Booking) {
	listing, err := s.repo.GetListing(ctx, b.ListingID)
	if err != nil {
		s.log.Warn("notifyAutoTransition: GetListing failed", "error", err, "listing_id", b.ListingID)
		return
	}
	s.publishBookingEvent(ctx, eventType, b, listing, listing.OwnerID, b.RenterID)
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func (s *RentService) transitionBooking(ctx context.Context, callerID, bookingID uuid.UUID, newStatus string, cancelledBy *string, validate func(*postgres.Booking, *postgres.Listing) error) (*postgres.Booking, *postgres.Listing, error) {
	b, err := s.repo.GetBooking(ctx, bookingID)
	if err != nil {
		return nil, nil, err
	}
	l, err := s.repo.GetListing(ctx, b.ListingID)
	if err != nil {
		return nil, nil, err
	}
	if err = validate(b, l); err != nil {
		return nil, nil, err
	}
	updated, err := s.repo.UpdateBookingStatus(ctx, bookingID, newStatus, cancelledBy)
	if err != nil {
		return nil, nil, err
	}
	return updated, l, nil
}

// HandleSubscriptionChanged обрабатывает событие subscription.changed из RabbitMQ.
// Обновляет owner_is_premium в объявлениях и renter_is_premium в активных бронях.
func (s *RentService) HandleSubscriptionChanged(ctx context.Context, event rabbitmq.SubscriptionChangedEvent) error {
	userID, err := uuid.Parse(event.UserID)
	if err != nil {
		return fmt.Errorf("HandleSubscriptionChanged: invalid user_id %q: %w", event.UserID, err)
	}
	if err = s.repo.UpdateOwnerPremiumStatus(ctx, userID, event.IsPremium); err != nil {
		return fmt.Errorf("HandleSubscriptionChanged: update listings: %w", err)
	}
	if err = s.repo.UpdateRenterPremiumInBookings(ctx, userID, event.IsPremium); err != nil {
		return fmt.Errorf("HandleSubscriptionChanged: update bookings: %w", err)
	}
	s.log.Info("premium status updated", "user_id", userID, "is_premium", event.IsPremium)
	return nil
}

// ─── Admin methods ────────────────────────────────────────────────────────────

func (s *RentService) AdminGetListing(ctx context.Context, listingID uuid.UUID) (*postgres.Listing, error) {
	const op = "service.RentService.AdminGetListing"

	l, err := s.repo.AdminGetListing(ctx, listingID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	for i := range l.Media {
		l.Media[i].ObjectKey = s.storage.URL(l.Media[i].ObjectKey)
	}
	return l, nil
}

func (s *RentService) AdminListListings(ctx context.Context, limit, offset int) ([]postgres.Listing, int64, error) {
	const op = "service.RentService.AdminListListings"

	listings, total, err := s.repo.AdminListListings(ctx, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", op, err)
	}
	for i := range listings {
		for j := range listings[i].Media {
			listings[i].Media[j].ObjectKey = s.storage.URL(listings[i].Media[j].ObjectKey)
		}
	}
	return listings, total, nil
}

func (s *RentService) AdminGetBooking(ctx context.Context, bookingID uuid.UUID) (*postgres.Booking, error) {
	const op = "service.RentService.AdminGetBooking"

	b, err := s.repo.GetBooking(ctx, bookingID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return b, nil
}

func (s *RentService) AdminListBookings(ctx context.Context, limit, offset int, status *string) ([]postgres.BookingListItem, int64, error) {
	const op = "service.RentService.AdminListBookings"

	items, total, err := s.repo.AdminListBookings(ctx, limit, offset, status)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", op, err)
	}
	for i := range items {
		if items[i].Listing.CoverURL != "" {
			items[i].Listing.CoverURL = s.storage.URL(items[i].Listing.CoverURL)
		}
	}
	return items, total, nil
}

func (s *RentService) AdminGetCategoriesWithCount(ctx context.Context) ([]postgres.CategoryWithCount, error) {
	const op = "service.RentService.AdminGetCategoriesWithCount"

	cats, err := s.repo.GetCategoriesWithCount(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return cats, nil
}

func (s *RentService) AdminCreateCategory(ctx context.Context, nameRu, nameEn string, parentID *int32, sortOrder int32) (*postgres.Category, error) {
	const op = "service.RentService.AdminCreateCategory"

	slug := generateSlug(nameEn)
	cat, err := s.repo.CreateCategory(ctx, nameRu, nameEn, slug, parentID, sortOrder)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return &cat, nil
}

func (s *RentService) AdminUpdateCategory(ctx context.Context, id int32, nameRu, nameEn string) (*postgres.Category, error) {
	const op = "service.RentService.AdminUpdateCategory"

	cat, err := s.repo.UpdateCategory(ctx, id, nameRu, nameEn)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return &cat, nil
}

func (s *RentService) AdminMigrateAndDeleteCategory(ctx context.Context, fromID, toID int32) (int64, error) {
	const op = "service.RentService.AdminMigrateAndDeleteCategory"

	count, err := s.repo.AdminMigrateAndDeleteCategory(ctx, fromID, toID)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return count, nil
}

func (s *RentService) AdminGetRentStats(ctx context.Context) (listingsByStatus map[string]int64, bookingsByStatus map[string]int64, totalRevenue float64, totalReviews int64, err error) {
	const op = "service.RentService.AdminGetRentStats"

	listingsByStatus, err = s.repo.CountListingsByStatus(ctx)
	if err != nil {
		return nil, nil, 0, 0, fmt.Errorf("%s: listings: %w", op, err)
	}
	bookingsByStatus, err = s.repo.CountBookingsByStatus(ctx)
	if err != nil {
		return nil, nil, 0, 0, fmt.Errorf("%s: bookings: %w", op, err)
	}
	totalRevenue, err = s.repo.SumCompletedRevenue(ctx)
	if err != nil {
		return nil, nil, 0, 0, fmt.Errorf("%s: revenue: %w", op, err)
	}
	totalReviews, err = s.repo.CountTotalReviews(ctx)
	if err != nil {
		return nil, nil, 0, 0, fmt.Errorf("%s: reviews: %w", op, err)
	}
	return listingsByStatus, bookingsByStatus, totalRevenue, totalReviews, nil
}

func (s *RentService) AdminDeleteListing(ctx context.Context, listingID uuid.UUID) (int64, error) {
	const op = "service.RentService.AdminDeleteListing"

	count, err := s.repo.AdminDeleteListingWithCascade(ctx, listingID)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return count, nil
}

func (s *RentService) AdminPauseUserListings(ctx context.Context, userID uuid.UUID) (int64, error) {
	const op = "service.RentService.AdminPauseUserListings"

	count, err := s.repo.AdminPauseUserListings(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return count, nil
}

func (s *RentService) AdminCancelUserBookings(ctx context.Context, userID uuid.UUID) (int64, error) {
	const op = "service.RentService.AdminCancelUserBookings"

	count, err := s.repo.AdminCancelUserBookings(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return count, nil
}

func (s *RentService) AdminListReviews(ctx context.Context, limit, offset int) ([]postgres.Review, int64, error) {
	const op = "service.RentService.AdminListReviews"

	reviews, total, err := s.repo.AdminListAllReviews(ctx, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", op, err)
	}
	return reviews, total, nil
}

func (s *RentService) AdminDeleteReview(ctx context.Context, reviewID uuid.UUID) error {
	const op = "service.RentService.AdminDeleteReview"

	rv, err := s.repo.AdminDeleteReview(ctx, reviewID)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if err = s.repo.RecalcListingRating(ctx, rv.ListingID); err != nil {
		s.log.Warn("AdminDeleteReview: failed to recalc listing rating", "error", err, "listing_id", rv.ListingID)
	}
	return nil
}

// generateSlug создаёт URL-safe slug из названия + timestamp суффикс для уникальности.
func generateSlug(name string) string {
	lower := strings.ToLower(name)
	var b strings.Builder
	for _, r := range lower {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_':
			b.WriteRune('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "category"
	}
	return fmt.Sprintf("%s-%d", s, time.Now().UnixNano())
}

func (s *RentService) publishBookingEvent(ctx context.Context, eventType string, b *postgres.Booking, l *postgres.Listing, actorID, recipientID uuid.UUID) {
	if s.publisher == nil {
		return
	}
	role := "owner"
	if recipientID == b.RenterID {
		role = "renter"
	}
	event := rabbitmq.BookingEvent{
		EventType:       eventType,
		BookingID:       b.ID.String(),
		ListingID:       l.ID.String(),
		ListingTitle:    l.Title,
		RecipientUserID: recipientID.String(),
		ActorUserID:     actorID.String(),
		Role:            role,
		StartTime:       b.StartTime.Format(time.RFC3339),
		EndTime:         b.EndTime.Format(time.RFC3339),
	}
	if err := s.publisher.PublishBookingEvent(ctx, event); err != nil {
		s.log.Warn("failed to publish booking event", "event_type", eventType, "error", err)
	}
}
