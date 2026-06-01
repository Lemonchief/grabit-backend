package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/GrabIt-org/grabit-backend/services/rent/internal/client/rabbitmq"
	"github.com/GrabIt-org/grabit-backend/services/rent/internal/repository/postgres"
	"github.com/google/uuid"
)

// ─── Interfaces ───────────────────────────────────────────────────────────────

type RentRepository interface {
	// Categories
	GetCategories(ctx context.Context, parentID *int32) ([]postgres.Category, error)

	// Listings
	CreateListing(ctx context.Context, p postgres.CreateListingParams) (*postgres.Listing, error)
	UpdateListing(ctx context.Context, listingID uuid.UUID, p postgres.UpdateListingParams) error
	GetListing(ctx context.Context, listingID uuid.UUID) (*postgres.Listing, error)
	SetListingStatus(ctx context.Context, listingID uuid.UUID, status string) error
	SearchListings(ctx context.Context, p postgres.SearchListingsParams) ([]postgres.Listing, int64, error)
	ReplaceAttributes(ctx context.Context, listingID uuid.UUID, attrs []postgres.ListingAttribute) error

	// Media
	CreateMedia(ctx context.Context, listingID uuid.UUID, url, mediaType string, sortOrder int32) (*postgres.ListingMedia, error)
	GetMedia(ctx context.Context, mediaID uuid.UUID) (*postgres.ListingMedia, error)
	DeleteMedia(ctx context.Context, mediaID uuid.UUID) error

	// Availability
	ReplaceAvailability(ctx context.Context, listingID uuid.UUID, periods []postgres.AvailabilityPeriod) error
	GetAvailableHours(ctx context.Context, listingID uuid.UUID, date time.Time) ([]int32, error)

	// Bookings
	CheckAvailability(ctx context.Context, listingID uuid.UUID, quantity int32, start, end time.Time, excludeID *uuid.UUID) error
	CreateBooking(ctx context.Context, p postgres.CreateBookingParams) (*postgres.Booking, error)
	GetBooking(ctx context.Context, bookingID uuid.UUID) (*postgres.Booking, error)
	ListBookings(ctx context.Context, p postgres.ListBookingsParams) ([]postgres.Booking, int64, error)
	UpdateBookingStatus(ctx context.Context, bookingID uuid.UUID, status string) (*postgres.Booking, error)
	ExtendBooking(ctx context.Context, bookingID uuid.UUID, newEnd time.Time) (*postgres.Booking, error)

	// Reviews
	CreateReview(ctx context.Context, p postgres.CreateReviewParams) (*postgres.Review, error)
	ListReviews(ctx context.Context, p postgres.ListReviewsParams) ([]postgres.Review, int64, error)
	UpdateListingRating(ctx context.Context, listingID uuid.UUID, newAvg float64, newCount int32) error
}

type MediaStorage interface {
	UploadMedia(ctx context.Context, listingID, mediaID uuid.UUID, data []byte) (string, error)
	DeleteMedia(ctx context.Context, objectKey string) error
	URL(objectKey string) string
}

type EventPublisher interface {
	PublishBookingEvent(ctx context.Context, event rabbitmq.BookingEvent) error
	PublishReviewEvent(ctx context.Context, event rabbitmq.ReviewCreatedEvent) error
}

// ─── Service ──────────────────────────────────────────────────────────────────

type RentService struct {
	log       *slog.Logger
	repo      RentRepository
	storage   MediaStorage
	publisher EventPublisher
}

func New(log *slog.Logger, repo RentRepository, storage MediaStorage, publisher EventPublisher) *RentService {
	return &RentService{log: log, repo: repo, storage: storage, publisher: publisher}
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
	return s.SearchListings(ctx, postgres.SearchListingsParams{
		OwnerID:  &ownerID,
		Status:   status,
		Page:     page,
		PageSize: pageSize,
	})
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

func (s *RentService) UploadMedia(ctx context.Context, callerID, listingID uuid.UUID, data []byte, sortOrder int32) (*postgres.ListingMedia, error) {
	existing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return nil, err
	}
	if existing.OwnerID != callerID {
		return nil, postgres.ErrForbidden
	}

	mediaID := uuid.New()
	objectKey, err := s.storage.UploadMedia(ctx, listingID, mediaID, data)
	if err != nil {
		return nil, fmt.Errorf("service.UploadMedia: upload: %w", err)
	}

	// тип определяется MinIO клиентом по magic bytes; .mp4 → video, остальное → photo
	mediaType := "photo"
	if len(objectKey) > 4 && objectKey[len(objectKey)-4:] == ".mp4" {
		mediaType = "video"
	}

	m, err := s.repo.CreateMedia(ctx, listingID, objectKey, mediaType, sortOrder)
	if err != nil {
		return nil, fmt.Errorf("service.UploadMedia: db: %w", err)
	}
	m.ObjectKey = s.storage.URL(m.ObjectKey)
	return m, nil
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

	booking, err := s.repo.CreateBooking(ctx, postgres.CreateBookingParams{
		ListingID:  listingID,
		RenterID:   renterID,
		Quantity:   quantity,
		StartTime:  start,
		EndTime:    end,
		TotalPrice: totalPrice,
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
	if !s.isBookingParticipant(ctx, callerID, b) {
		return nil, postgres.ErrForbidden
	}
	return b, nil
}

func (s *RentService) GetMyBookings(ctx context.Context, renterID uuid.UUID, status *string, page, pageSize int32) ([]postgres.Booking, int64, error) {
	return s.repo.ListBookings(ctx, postgres.ListBookingsParams{
		RenterID: &renterID,
		Status:   status,
		Page:     page,
		PageSize: pageSize,
	})
}

func (s *RentService) GetListingBookings(ctx context.Context, callerID, listingID uuid.UUID, status *string, page, pageSize int32) ([]postgres.Booking, int64, error) {
	listing, err := s.repo.GetListing(ctx, listingID)
	if err != nil {
		return nil, 0, err
	}
	if listing.OwnerID != callerID {
		return nil, 0, postgres.ErrForbidden
	}
	return s.repo.ListBookings(ctx, postgres.ListBookingsParams{
		ListingID: &listingID,
		Status:    status,
		Page:      page,
		PageSize:  pageSize,
	})
}

func (s *RentService) ApproveBooking(ctx context.Context, callerID, bookingID uuid.UUID) (*postgres.Booking, error) {
	b, l, err := s.transitionBooking(ctx, callerID, bookingID, "approved", func(b *postgres.Booking, listing *postgres.Listing) error {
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
	b, l, err := s.transitionBooking(ctx, callerID, bookingID, "rejected", func(b *postgres.Booking, listing *postgres.Listing) error {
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
	b, l, err := s.transitionBooking(ctx, callerID, bookingID, "cancelled", func(b *postgres.Booking, listing *postgres.Listing) error {
		if !s.isBookingParticipant(ctx, callerID, b) {
			return postgres.ErrForbidden
		}
		if b.Status != "pending" && b.Status != "approved" {
			return postgres.ErrInvalidState
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	recipientID := l.OwnerID
	if callerID == l.OwnerID {
		recipientID = b.RenterID
	}
	s.publishBookingEvent(ctx, "booking.cancelled", b, l, callerID, recipientID)
	return b, nil
}

func (s *RentService) ExtendBooking(ctx context.Context, callerID, bookingID uuid.UUID, newEnd time.Time) (*postgres.Booking, error) {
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
	if !newEnd.After(b.EndTime) {
		return nil, fmt.Errorf("%w: new end must be after current end", postgres.ErrInvalidState)
	}

	// Check availability for the extension period (excluding this booking itself)
	if err = s.repo.CheckAvailability(ctx, b.ListingID, b.Quantity, b.EndTime, newEnd, &b.ID); err != nil {
		return nil, err
	}
	return s.repo.ExtendBooking(ctx, bookingID, newEnd)
}

// ═══════════════════════════════════════════════════════════════════════════════
// Reviews
// ═══════════════════════════════════════════════════════════════════════════════

func (s *RentService) CreateReview(ctx context.Context, callerID uuid.UUID, bookingID uuid.UUID, reviewType string, rating int32, comment string) (*postgres.Review, error) {
	b, err := s.repo.GetBooking(ctx, bookingID)
	if err != nil {
		return nil, err
	}
	if b.Status != "completed" {
		return nil, fmt.Errorf("%w: booking must be completed to review", postgres.ErrInvalidState)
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
		targetID = &b.RenterID
	case "renter_to_listing":
		if b.RenterID != callerID {
			return nil, postgres.ErrForbidden
		}
		// targetID = nil (review targets the listing, not a user)
	default:
		return nil, fmt.Errorf("unknown review_type %q", reviewType)
	}

	review, err := s.repo.CreateReview(ctx, postgres.CreateReviewParams{
		BookingID:  bookingID,
		ListingID:  b.ListingID,
		AuthorID:   callerID,
		TargetID:   targetID,
		ReviewType: reviewType,
		Rating:     rating,
		Comment:    comment,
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

func (s *RentService) GetListingReviews(ctx context.Context, listingID uuid.UUID, page, pageSize int32) ([]postgres.Review, int64, error) {
	return s.repo.ListReviews(ctx, postgres.ListReviewsParams{
		ListingID: &listingID,
		Page:      page,
		PageSize:  pageSize,
	})
}

func (s *RentService) GetUserReviews(ctx context.Context, userID uuid.UUID, page, pageSize int32) ([]postgres.Review, int64, error) {
	return s.repo.ListReviews(ctx, postgres.ListReviewsParams{
		TargetID: &userID,
		Page:     page,
		PageSize: pageSize,
	})
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func (s *RentService) transitionBooking(ctx context.Context, callerID, bookingID uuid.UUID, newStatus string, validate func(*postgres.Booking, *postgres.Listing) error) (*postgres.Booking, *postgres.Listing, error) {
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
	updated, err := s.repo.UpdateBookingStatus(ctx, bookingID, newStatus)
	if err != nil {
		return nil, nil, err
	}
	return updated, l, nil
}

func (s *RentService) publishBookingEvent(ctx context.Context, eventType string, b *postgres.Booking, l *postgres.Listing, actorID, recipientID uuid.UUID) {
	if s.publisher == nil {
		return
	}
	event := rabbitmq.BookingEvent{
		EventType:       eventType,
		BookingID:       b.ID.String(),
		ListingID:       l.ID.String(),
		ListingTitle:    l.Title,
		RecipientUserID: recipientID.String(),
		ActorUserID:     actorID.String(),
		StartTime:       b.StartTime.Format(time.RFC3339),
		EndTime:         b.EndTime.Format(time.RFC3339),
	}
	if err := s.publisher.PublishBookingEvent(ctx, event); err != nil {
		s.log.Warn("failed to publish booking event", "event_type", eventType, "error", err)
	}
}

func (s *RentService) isBookingParticipant(_ context.Context, callerID uuid.UUID, b *postgres.Booking) bool {
	return b.RenterID == callerID
}
