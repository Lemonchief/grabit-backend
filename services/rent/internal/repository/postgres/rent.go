package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ─── Sentinel errors ──────────────────────────────────────────────────────────

var (
	ErrNotFound            = errors.New("not found")
	ErrConflict            = errors.New("booking conflict")
	ErrForbidden           = errors.New("forbidden")
	ErrInvalidState        = errors.New("invalid state transition")
	ErrAlreadyReviewed     = errors.New("review already exists")
	ErrMediaLimitReached   = errors.New("media limit reached")
	ErrMediaCountMismatch  = errors.New("all existing media items must be included in reorder request")
	ErrInvalidSortOrder    = errors.New("invalid sort_order")
	ErrDuplicateSortOrder  = errors.New("sort_order already taken")
	ErrUnsupportedFileType = errors.New("unsupported file type: only JPEG, PNG, WebP allowed")
)

// ─── Models ───────────────────────────────────────────────────────────────────

type Category struct {
	ID        int32
	ParentID  *int32
	NameRu    string
	NameEn    string
	Slug      string
	SortOrder int32
}

type Listing struct {
	ID             uuid.UUID
	OwnerID        uuid.UUID
	Title          string
	Description    string
	CategoryID     int32
	Category       *Category
	PricePerHour   float64
	Quantity       int32
	BufferHours    int32
	Lat            *float64
	Lon            *float64
	Address        *string
	Status         string
	AvgRating      float64
	ReviewCount    int32
	OwnerIsPremium bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
	// Loaded separately
	Media          []ListingMedia
	Attributes     []ListingAttribute
	AvailableFrom  *time.Time
	AvailableUntil *time.Time
}

type ListingMedia struct {
	ID        uuid.UUID
	ListingID uuid.UUID
	ObjectKey string
	MediaType string
	SortOrder int32
}

type ListingAttribute struct {
	ID        uuid.UUID
	ListingID uuid.UUID
	Key       string
	Value     string
}

// WeekdayHours — карта "день недели" → список часов (1=пн, 7=вс).
type WeekdayHours map[string][]int32

type AvailabilityPeriod struct {
	ID           uuid.UUID
	ListingID    uuid.UUID
	ValidFrom    time.Time
	ValidUntil   time.Time
	WeekdayHours WeekdayHours
}

type Booking struct {
	ID               uuid.UUID
	ListingID        uuid.UUID
	RenterID         uuid.UUID
	Quantity         int32
	StartTime        time.Time
	EndTime          time.Time
	Status           string
	CancelledBy      *string
	TotalPrice       float64
	CreatedAt        time.Time
	UpdatedAt        time.Time
	PendingExtension *BookingExtension // заполняется только в GetBooking
	RenterIsPremium  bool
	OwnerPhone       string // заполняется сервисом при status in (approved,active,completed)
	RenterPhone      string // заполняется сервисом при status in (approved,active,completed)
	HasMyReview      bool
}

type BookingExtension struct {
	ID         uuid.UUID
	BookingID  uuid.UUID
	NewEndTime time.Time
	Status     string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type BookingListingInfo struct {
	ListingID      uuid.UUID
	OwnerID        uuid.UUID
	Title          string
	PricePerHour   float64
	Address        *string
	Status         string
	AvgRating      float64
	ReviewCount    int32
	CoverURL       string // raw objectKey из БД; сервис заменяет на полный URL
	OwnerIsPremium bool
}

type BookingListItem struct {
	ID              uuid.UUID
	ListingID       uuid.UUID
	RenterID        uuid.UUID
	Quantity        int32
	StartTime       time.Time
	EndTime         time.Time
	Status          string
	CancelledBy     *string
	TotalPrice      float64
	RenterIsPremium bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
	Listing         BookingListingInfo
	HasMyReview     bool
}

type Review struct {
	ID              uuid.UUID
	BookingID       uuid.UUID
	ListingID       uuid.UUID
	AuthorID        uuid.UUID
	TargetID        *uuid.UUID
	ReviewType      string
	Rating          int32
	Comment         string
	AuthorIsPremium bool
	CreatedAt       time.Time
}

type CalendarDay struct {
	Date        string // YYYY-MM-DD
	Utilization *int32 // 0–100; nil если день вне расписания
}

// ─── Repository ───────────────────────────────────────────────────────────────

type Repository struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Categories
// ═══════════════════════════════════════════════════════════════════════════════

func (r *Repository) GetCategories(ctx context.Context, parentID *int32) ([]Category, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if parentID == nil {
		rows, err = r.db.Query(ctx,
			`SELECT id, parent_id, name_ru, name_en, slug, sort_order FROM categories ORDER BY sort_order, id`)
	} else {
		rows, err = r.db.Query(ctx,
			`SELECT id, parent_id, name_ru, name_en, slug, sort_order FROM categories WHERE parent_id = $1 ORDER BY sort_order, id`,
			*parentID)
	}
	if err != nil {
		return nil, fmt.Errorf("GetCategories: %w", err)
	}
	defer rows.Close()

	var cats []Category
	for rows.Next() {
		var c Category
		if err = rows.Scan(&c.ID, &c.ParentID, &c.NameRu, &c.NameEn, &c.Slug, &c.SortOrder); err != nil {
			return nil, fmt.Errorf("GetCategories scan: %w", err)
		}
		cats = append(cats, c)
	}
	return cats, rows.Err()
}

// ═══════════════════════════════════════════════════════════════════════════════
// Listings
// ═══════════════════════════════════════════════════════════════════════════════

type CreateListingParams struct {
	OwnerID        uuid.UUID
	Title          string
	Description    string
	CategoryID     int32
	PricePerHour   float64
	Quantity       int32
	BufferHours    int32
	Lat            *float64
	Lon            *float64
	Address        *string
	OwnerIsPremium bool
}

func (r *Repository) CreateListing(ctx context.Context, p CreateListingParams) (*Listing, error) {
	query := `
		INSERT INTO listings (owner_id, title, description, category_id, price_per_hour,
		                      quantity, buffer_hours, location, address, owner_is_premium)
		VALUES ($1, $2, $3, $4, $5, $6, $7,
		        CASE WHEN $8::double precision IS NOT NULL AND $9::double precision IS NOT NULL
		             THEN ST_SetSRID(ST_MakePoint($9, $8), 4326)::geography
		             ELSE NULL END,
		        $10, $11)
		RETURNING id, owner_id, title, description, category_id, price_per_hour,
		          quantity, buffer_hours,
		          ST_Y(location::geometry), ST_X(location::geometry),
		          address, status, avg_rating, review_count, owner_is_premium, created_at, updated_at`

	return r.scanListing(ctx, r.db.QueryRow(ctx, query,
		p.OwnerID, p.Title, p.Description, p.CategoryID, p.PricePerHour,
		p.Quantity, p.BufferHours, p.Lat, p.Lon, p.Address, p.OwnerIsPremium))
}

type UpdateListingParams struct {
	Title        *string
	Description  *string
	CategoryID   *int32
	PricePerHour *float64
	Quantity     *int32
	BufferHours  *int32
	Lat          *float64
	Lon          *float64
	Address      *string
}

func (r *Repository) UpdateListing(ctx context.Context, listingID uuid.UUID, p UpdateListingParams) error {
	query := `
		UPDATE listings SET
		    title         = COALESCE($2, title),
		    description   = COALESCE($3, description),
		    category_id   = COALESCE($4, category_id),
		    price_per_hour= COALESCE($5, price_per_hour),
		    quantity      = COALESCE($6, quantity),
		    buffer_hours  = COALESCE($7, buffer_hours),
		    location      = CASE WHEN $8::double precision IS NOT NULL AND $9::double precision IS NOT NULL
		                         THEN ST_SetSRID(ST_MakePoint($9, $8), 4326)::geography
		                         ELSE location END,
		    address       = COALESCE($10, address),
		    updated_at    = NOW()
		WHERE id = $1 AND status != 'deleted'`

	_, err := r.db.Exec(ctx, query,
		listingID, p.Title, p.Description, p.CategoryID, p.PricePerHour,
		p.Quantity, p.BufferHours, p.Lat, p.Lon, p.Address)
	return err
}

func (r *Repository) GetListing(ctx context.Context, listingID uuid.UUID) (*Listing, error) {
	query := `
		SELECT l.id, l.owner_id, l.title, l.description, l.category_id, l.price_per_hour,
		       l.quantity, l.buffer_hours,
		       ST_Y(l.location::geometry), ST_X(l.location::geometry),
		       l.address, l.status, l.avg_rating, l.review_count, l.owner_is_premium, l.created_at, l.updated_at,
		       c.id, c.parent_id, c.name_ru, c.name_en, c.slug, c.sort_order
		FROM listings l
		JOIN categories c ON c.id = l.category_id
		WHERE l.id = $1 AND l.status != 'deleted'`

	var l Listing
	var cat Category
	err := r.db.QueryRow(ctx, query, listingID).Scan(
		&l.ID, &l.OwnerID, &l.Title, &l.Description, &l.CategoryID, &l.PricePerHour,
		&l.Quantity, &l.BufferHours, &l.Lat, &l.Lon,
		&l.Address, &l.Status, &l.AvgRating, &l.ReviewCount, &l.OwnerIsPremium,
		&l.CreatedAt, &l.UpdatedAt,
		&cat.ID, &cat.ParentID, &cat.NameRu, &cat.NameEn, &cat.Slug, &cat.SortOrder,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("GetListing: %w", err)
	}
	l.Category = &cat

	if err = r.loadListingRelations(ctx, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

func (r *Repository) SetListingStatus(ctx context.Context, listingID uuid.UUID, status string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE listings SET status = $2, updated_at = NOW() WHERE id = $1 AND status != 'deleted'`,
		listingID, status)
	return err
}

type SearchListingsParams struct {
	Query      *string
	CategoryID *int32
	Lat        *float64
	Lon        *float64
	RadiusKm   *float64
	MinPrice   *float64
	MaxPrice   *float64
	OwnerID    *uuid.UUID // optional: filter by owner (public profile view)
	Page       int32
	PageSize   int32
	Sort       string // new|old|cheap|expensive|popular|highRating|lowRating
}

type GetOwnerListingsParams struct {
	OwnerID  uuid.UUID
	Status   *string // nil = active+paused (не deleted)
	Page     int32
	PageSize int32
}

func listingsSortClause(sort string) string {
	switch sort {
	case "old":
		return "l.created_at ASC,"
	case "cheap":
		return "l.price_per_hour ASC,"
	case "expensive":
		return "l.price_per_hour DESC,"
	case "popular":
		return "l.review_count DESC,"
	case "highRating":
		return "l.avg_rating DESC, l.review_count DESC,"
	case "lowRating":
		return "l.avg_rating ASC,"
	default:
		return ""
	}
}

func (r *Repository) SearchListings(ctx context.Context, p SearchListingsParams) ([]Listing, int64, error) {
	if p.PageSize <= 0 {
		p.PageSize = 20
	}
	if p.Page <= 0 {
		p.Page = 1
	}
	offset := (p.Page - 1) * p.PageSize

	// $1=CategoryID, $2=MinPrice, $3=MaxPrice, $4=OwnerID, $5=Query,
	// $6=Lat, $7=Lon, $8=RadiusKm, $9=PageSize, $10=offset
	query := fmt.Sprintf(`
		WITH RECURSIVE category_tree AS (
		    SELECT id FROM categories WHERE id = $1
		    UNION ALL
		    SELECT cat.id FROM categories cat
		    JOIN category_tree ct ON cat.parent_id = ct.id
		)
		SELECT l.id, l.owner_id, l.title, l.description, l.category_id, l.price_per_hour,
		       l.quantity, l.buffer_hours,
		       ST_Y(l.location::geometry), ST_X(l.location::geometry),
		       l.address, l.status, l.avg_rating, l.review_count, l.owner_is_premium, l.created_at, l.updated_at,
		       c.id, c.name_ru, c.name_en,
		       COUNT(*) OVER() AS total
		FROM listings l
		JOIN categories c ON c.id = l.category_id
		WHERE l.status = 'active'
		  AND ($1::int IS NULL OR l.category_id IN (SELECT id FROM category_tree))
		  AND ($2::double precision IS NULL OR l.price_per_hour >= $2)
		  AND ($3::double precision IS NULL OR l.price_per_hour <= $3)
		  AND ($4::uuid IS NULL OR l.owner_id = $4)
		  AND ($5::text IS NULL OR l.search_vector @@ plainto_tsquery('russian', $5))
		  AND ($6::double precision IS NULL OR $7::double precision IS NULL OR l.location IS NULL OR
		       ST_DWithin(l.location, ST_SetSRID(ST_MakePoint($7, $6), 4326)::geography, $8 * 1000))
		  AND EXISTS (
		      SELECT 1 FROM listing_availability la
		      WHERE la.listing_id = l.id AND la.valid_until >= CURRENT_DATE
		  )
		ORDER BY
		    l.owner_is_premium DESC,
		    %s
		    CASE WHEN $5::text IS NOT NULL THEN ts_rank(l.search_vector, plainto_tsquery('russian', $5)) END DESC NULLS LAST,
		    CASE WHEN $6::double precision IS NOT NULL AND $7::double precision IS NOT NULL AND l.location IS NOT NULL
		         THEN ST_Distance(l.location, ST_SetSRID(ST_MakePoint($7, $6), 4326)::geography) END ASC NULLS LAST,
		    l.created_at DESC
		LIMIT $9 OFFSET $10`, listingsSortClause(p.Sort))

	rows, err := r.db.Query(ctx, query,
		p.CategoryID, p.MinPrice, p.MaxPrice, p.OwnerID,
		p.Query, p.Lat, p.Lon, p.RadiusKm,
		p.PageSize, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("SearchListings: %w", err)
	}
	defer rows.Close()

	var listings []Listing
	var total int64
	for rows.Next() {
		var l Listing
		var cat Category
		if err = rows.Scan(
			&l.ID, &l.OwnerID, &l.Title, &l.Description, &l.CategoryID, &l.PricePerHour,
			&l.Quantity, &l.BufferHours, &l.Lat, &l.Lon,
			&l.Address, &l.Status, &l.AvgRating, &l.ReviewCount, &l.OwnerIsPremium,
			&l.CreatedAt, &l.UpdatedAt,
			&cat.ID, &cat.NameRu, &cat.NameEn,
			&total,
		); err != nil {
			return nil, 0, fmt.Errorf("SearchListings scan: %w", err)
		}
		l.Category = &cat
		listings = append(listings, l)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}
	if err = r.loadListingsBatchSummary(ctx, listings); err != nil {
		return nil, 0, err
	}
	return listings, total, nil
}

func (r *Repository) GetOwnerListings(ctx context.Context, p GetOwnerListingsParams) ([]Listing, int64, error) {
	if p.PageSize <= 0 {
		p.PageSize = 20
	}
	if p.Page <= 0 {
		p.Page = 1
	}
	offset := (p.Page - 1) * p.PageSize

	// $1=OwnerID, $2=Status, $3=PageSize, $4=offset
	query := `
		SELECT l.id, l.owner_id, l.title, l.description, l.category_id, l.price_per_hour,
		       l.quantity, l.buffer_hours,
		       ST_Y(l.location::geometry), ST_X(l.location::geometry),
		       l.address, l.status, l.avg_rating, l.review_count, l.owner_is_premium, l.created_at, l.updated_at,
		       c.id, c.name_ru, c.name_en,
		       COUNT(*) OVER() AS total
		FROM listings l
		JOIN categories c ON c.id = l.category_id
		WHERE l.owner_id = $1
		  AND ($2::text IS NULL OR l.status = $2)
		  AND l.status != 'deleted'
		ORDER BY l.created_at DESC
		LIMIT $3 OFFSET $4`

	rows, err := r.db.Query(ctx, query, p.OwnerID, p.Status, p.PageSize, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("GetOwnerListings: %w", err)
	}
	defer rows.Close()

	var listings []Listing
	var total int64
	for rows.Next() {
		var l Listing
		var cat Category
		if err = rows.Scan(
			&l.ID, &l.OwnerID, &l.Title, &l.Description, &l.CategoryID, &l.PricePerHour,
			&l.Quantity, &l.BufferHours, &l.Lat, &l.Lon,
			&l.Address, &l.Status, &l.AvgRating, &l.ReviewCount, &l.OwnerIsPremium,
			&l.CreatedAt, &l.UpdatedAt,
			&cat.ID, &cat.NameRu, &cat.NameEn,
			&total,
		); err != nil {
			return nil, 0, fmt.Errorf("GetOwnerListings scan: %w", err)
		}
		l.Category = &cat
		listings = append(listings, l)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}
	if err = r.loadListingsBatchSummary(ctx, listings); err != nil {
		return nil, 0, err
	}
	return listings, total, nil
}

// loadListingsBatchSummary загружает только фото (max 5 на объявление) без атрибутов — для списочных эндпоинтов.
func (r *Repository) loadListingsBatchSummary(ctx context.Context, listings []Listing) error {
	if len(listings) == 0 {
		return nil
	}

	ids := make([]uuid.UUID, len(listings))
	idx := make(map[uuid.UUID]int, len(listings))
	for i := range listings {
		ids[i] = listings[i].ID
		idx[listings[i].ID] = i
	}

	rows, err := r.db.Query(ctx, `
		SELECT id, listing_id, object_key, media_type, sort_order
		FROM (
			SELECT id, listing_id, object_key, media_type, sort_order,
			       ROW_NUMBER() OVER (PARTITION BY listing_id ORDER BY sort_order) AS rn
			FROM listing_media
			WHERE listing_id = ANY($1) AND media_type = 'photo'
		) sub
		WHERE rn <= 5
		ORDER BY listing_id, sort_order`, ids)
	if err != nil {
		return fmt.Errorf("loadListingsBatchSummary: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var m ListingMedia
		if err = rows.Scan(&m.ID, &m.ListingID, &m.ObjectKey, &m.MediaType, &m.SortOrder); err != nil {
			return fmt.Errorf("loadListingsBatchSummary scan: %w", err)
		}
		if i, ok := idx[m.ListingID]; ok {
			listings[i].Media = append(listings[i].Media, m)
		}
	}
	return rows.Err()
}

// loadListingsBatch загружает media и attributes для среза объявлений двумя запросами вместо N*2.
func (r *Repository) loadListingsBatch(ctx context.Context, listings []Listing) error {
	if len(listings) == 0 {
		return nil
	}

	ids := make([]uuid.UUID, len(listings))
	idx := make(map[uuid.UUID]int, len(listings))
	for i := range listings {
		ids[i] = listings[i].ID
		idx[listings[i].ID] = i
	}

	mediaRows, err := r.db.Query(ctx,
		`SELECT id, listing_id, object_key, media_type, sort_order FROM listing_media
		 WHERE listing_id = ANY($1) ORDER BY listing_id, sort_order`, ids)
	if err != nil {
		return fmt.Errorf("loadListingsBatch media: %w", err)
	}
	defer mediaRows.Close()
	for mediaRows.Next() {
		var m ListingMedia
		if err = mediaRows.Scan(&m.ID, &m.ListingID, &m.ObjectKey, &m.MediaType, &m.SortOrder); err != nil {
			return fmt.Errorf("loadListingsBatch media scan: %w", err)
		}
		if i, ok := idx[m.ListingID]; ok {
			listings[i].Media = append(listings[i].Media, m)
		}
	}
	if err = mediaRows.Err(); err != nil {
		return err
	}

	attrRows, err := r.db.Query(ctx,
		`SELECT id, listing_id, key, value FROM listing_attributes WHERE listing_id = ANY($1)`, ids)
	if err != nil {
		return fmt.Errorf("loadListingsBatch attrs: %w", err)
	}
	defer attrRows.Close()
	for attrRows.Next() {
		var a ListingAttribute
		if err = attrRows.Scan(&a.ID, &a.ListingID, &a.Key, &a.Value); err != nil {
			return fmt.Errorf("loadListingsBatch attrs scan: %w", err)
		}
		if i, ok := idx[a.ListingID]; ok {
			listings[i].Attributes = append(listings[i].Attributes, a)
		}
	}
	return attrRows.Err()
}

// ReplaceAttributes заменяет все атрибуты объявления.
func (r *Repository) ReplaceAttributes(ctx context.Context, listingID uuid.UUID, attrs []ListingAttribute) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("ReplaceAttributes begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if _, err = tx.Exec(ctx, `DELETE FROM listing_attributes WHERE listing_id = $1`, listingID); err != nil {
		return fmt.Errorf("ReplaceAttributes delete: %w", err)
	}
	for _, a := range attrs {
		if _, err = tx.Exec(ctx,
			`INSERT INTO listing_attributes (listing_id, key, value) VALUES ($1, $2, $3)`,
			listingID, a.Key, a.Value); err != nil {
			return fmt.Errorf("ReplaceAttributes insert: %w", err)
		}
	}
	return tx.Commit(ctx)
}

// ═══════════════════════════════════════════════════════════════════════════════
// Media
// ═══════════════════════════════════════════════════════════════════════════════

func (r *Repository) CreateMedia(ctx context.Context, listingID uuid.UUID, objectKey, mediaType string, sortOrder int32) (*ListingMedia, error) {
	var m ListingMedia
	err := r.db.QueryRow(ctx,
		`INSERT INTO listing_media (listing_id, object_key, media_type, sort_order) VALUES ($1,$2,$3,$4)
		 RETURNING id, listing_id, object_key, media_type, sort_order`,
		listingID, objectKey, mediaType, sortOrder,
	).Scan(&m.ID, &m.ListingID, &m.ObjectKey, &m.MediaType, &m.SortOrder)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrDuplicateSortOrder
		}
		return nil, fmt.Errorf("CreateMedia: %w", err)
	}
	return &m, nil
}

func (r *Repository) CountMediaByType(ctx context.Context, listingID uuid.UUID, mediaType string) (int, error) {
	var count int
	err := r.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM listing_media WHERE listing_id = $1 AND media_type = $2`,
		listingID, mediaType,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("CountMediaByType: %w", err)
	}
	return count, nil
}

func (r *Repository) GetMediaByListingID(ctx context.Context, listingID uuid.UUID) ([]*ListingMedia, error) {
	rows, err := r.db.Query(ctx,
		`SELECT id, listing_id, object_key, media_type, sort_order FROM listing_media WHERE listing_id = $1`,
		listingID,
	)
	if err != nil {
		return nil, fmt.Errorf("GetMediaByListingID: %w", err)
	}
	defer rows.Close()

	var media []*ListingMedia
	for rows.Next() {
		var m ListingMedia
		if err = rows.Scan(&m.ID, &m.ListingID, &m.ObjectKey, &m.MediaType, &m.SortOrder); err != nil {
			return nil, fmt.Errorf("GetMediaByListingID scan: %w", err)
		}
		media = append(media, &m)
	}
	return media, rows.Err()
}

func (r *Repository) GetMedia(ctx context.Context, mediaID uuid.UUID) (*ListingMedia, error) {
	var m ListingMedia
	err := r.db.QueryRow(ctx,
		`SELECT id, listing_id, object_key, media_type, sort_order FROM listing_media WHERE id = $1`,
		mediaID,
	).Scan(&m.ID, &m.ListingID, &m.ObjectKey, &m.MediaType, &m.SortOrder)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("GetMedia: %w", err)
	}
	return &m, nil
}

func (r *Repository) DeleteMedia(ctx context.Context, mediaID uuid.UUID) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM listing_media WHERE id = $1`, mediaID)
	if err != nil {
		return fmt.Errorf("DeleteMedia: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type ReorderItem struct {
	MediaID   uuid.UUID
	SortOrder int32
}

func (r *Repository) ReorderMedia(ctx context.Context, listingID uuid.UUID, mediaType string, items []ReorderItem) error {
	ids := make([]uuid.UUID, len(items))
	newOrders := make([]int32, len(items))
	for i, item := range items {
		ids[i] = item.MediaID
		newOrders[i] = item.SortOrder
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("ReorderMedia begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// Проверяем что все media_id принадлежат этому листингу и типу
	var count int
	if err = tx.QueryRow(ctx,
		`SELECT COUNT(*) FROM listing_media WHERE id = ANY($1) AND listing_id = $2 AND media_type = $3`,
		ids, listingID, mediaType,
	).Scan(&count); err != nil {
		return fmt.Errorf("ReorderMedia count: %w", err)
	}
	if count != len(items) {
		return ErrForbidden
	}

	// Фаза 1: временно сдвигаем sort_order в отрицательную зону, чтобы избежать
	// конфликтов UNIQUE при перестановке (e.g. 1↔2 без промежуточного состояния).
	if _, err = tx.Exec(ctx,
		`UPDATE listing_media SET sort_order = -(sort_order + 10000) WHERE id = ANY($1)`,
		ids,
	); err != nil {
		return fmt.Errorf("ReorderMedia phase1: %w", err)
	}

	// Фаза 2: выставляем финальные значения
	if _, err = tx.Exec(ctx,
		`UPDATE listing_media SET sort_order = new_vals.sort_order
		 FROM (SELECT unnest($1::uuid[]) AS id, unnest($2::int[]) AS sort_order) AS new_vals
		 WHERE listing_media.id = new_vals.id`,
		ids, newOrders,
	); err != nil {
		return fmt.Errorf("ReorderMedia phase2: %w", err)
	}

	return tx.Commit(ctx)
}

// ═══════════════════════════════════════════════════════════════════════════════
// Availability
// ═══════════════════════════════════════════════════════════════════════════════

func (r *Repository) ReplaceAvailability(ctx context.Context, listingID uuid.UUID, periods []AvailabilityPeriod) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("ReplaceAvailability begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if _, err = tx.Exec(ctx, `DELETE FROM listing_availability WHERE listing_id = $1`, listingID); err != nil {
		return fmt.Errorf("ReplaceAvailability delete: %w", err)
	}
	for _, p := range periods {
		whJSON, err := json.Marshal(p.WeekdayHours)
		if err != nil {
			return fmt.Errorf("ReplaceAvailability marshal: %w", err)
		}
		if _, err = tx.Exec(ctx,
			`INSERT INTO listing_availability (listing_id, valid_from, valid_until, weekday_hours)
			 VALUES ($1, $2, $3, $4)`,
			listingID, p.ValidFrom.Format("2006-01-02"), p.ValidUntil.Format("2006-01-02"), string(whJSON),
		); err != nil {
			return fmt.Errorf("ReplaceAvailability insert: %w", err)
		}
	}
	return tx.Commit(ctx)
}

// GetAvailableHours возвращает список доступных часов (0-23) для указанного дня.
// Учитывает расписание объявления и существующие бронирования с buffer_hours.
func (r *Repository) GetAvailableHours(ctx context.Context, listingID uuid.UUID, date time.Time) ([]int32, error) {
	// Weekday по ISO 8601: 1=пн, 7=вс
	wd := int(date.Weekday())
	if wd == 0 {
		wd = 7
	}
	weekdayStr := strconv.Itoa(wd)

	dateStr := date.Format("2006-01-02")

	query := `
		WITH listing_info AS (
		    SELECT quantity, buffer_hours FROM listings WHERE id = $1 AND status = 'active'
		),
		schedule_hours AS (
		    SELECT jsonb_array_elements(weekday_hours->$2)::int AS hour
		    FROM listing_availability
		    WHERE listing_id = $1
		      AND valid_from  <= $3::date
		      AND valid_until >= $3::date
		),
		hour_bookings AS (
		    SELECT sh.hour,
		           COALESCE(SUM(b.quantity), 0) AS booked_qty
		    FROM schedule_hours sh
		    LEFT JOIN bookings b ON b.listing_id = $1
		        AND b.status IN ('pending', 'approved', 'active')
		        AND tstzrange(
		                lower(b.booking_range),
		                upper(b.booking_range) + ((SELECT buffer_hours FROM listing_info) || ' hours')::interval,
		                '[)'
		            ) && tstzrange(
		                ($3::date + (sh.hour || ' hours')::interval)::timestamptz,
		                ($3::date + ((sh.hour + 1) || ' hours')::interval)::timestamptz,
		                '[)'
		            )
		    GROUP BY sh.hour
		)
		SELECT hour FROM hour_bookings
		WHERE booked_qty < (SELECT quantity FROM listing_info)
		ORDER BY hour`

	rows, err := r.db.Query(ctx, query, listingID, weekdayStr, dateStr)
	if err != nil {
		return nil, fmt.Errorf("GetAvailableHours: %w", err)
	}
	defer rows.Close()

	var hours []int32
	for rows.Next() {
		var h int32
		if err = rows.Scan(&h); err != nil {
			return nil, fmt.Errorf("GetAvailableHours scan: %w", err)
		}
		hours = append(hours, h)
	}
	return hours, rows.Err()
}

// GetListingCalendar возвращает процент загруженности объявления на каждый день месяца.
// Utilization = round(fully_booked_hours / scheduled_hours * 100), nil если день вне расписания.
func (r *Repository) GetListingCalendar(ctx context.Context, listingID uuid.UUID, year, month int) ([]CalendarDay, error) {
	query := `
		WITH
		listing_info AS (
		    SELECT quantity, buffer_hours FROM listings WHERE id = $1
		),
		month_dates AS (
		    SELECT generate_series(
		        make_date($2::int, $3::int, 1),
		        make_date($2::int, $3::int, 1) + interval '1 month' - interval '1 day',
		        interval '1 day'
		    )::date AS d
		),
		date_schedule AS (
		    SELECT md.d AS date, la.weekday_hours
		    FROM month_dates md
		    JOIN LATERAL (
		        SELECT weekday_hours
		        FROM listing_availability
		        WHERE listing_id = $1
		          AND valid_from  <= md.d
		          AND valid_until >= md.d
		        ORDER BY valid_from DESC
		        LIMIT 1
		    ) la ON true
		),
		day_hours AS (
		    SELECT ds.date, elem::int AS hour
		    FROM date_schedule ds
		    CROSS JOIN LATERAL
		        jsonb_array_elements(ds.weekday_hours->EXTRACT(ISODOW FROM ds.date)::int::text) AS elem
		),
		hour_load AS (
		    SELECT dh.date, dh.hour,
		           COALESCE(SUM(b.quantity), 0) AS booked_qty,
		           li.quantity
		    FROM day_hours dh
		    CROSS JOIN listing_info li
		    LEFT JOIN bookings b ON
		        b.listing_id = $1
		        AND b.status IN ('pending', 'approved', 'active')
		        AND tstzrange(
		                lower(b.booking_range),
		                upper(b.booking_range) + (li.buffer_hours || ' hours')::interval,
		                '[)'
		            ) && tstzrange(
		                (dh.date + (dh.hour || ' hours')::interval)::timestamptz,
		                (dh.date + ((dh.hour + 1) || ' hours')::interval)::timestamptz,
		                '[)'
		            )
		    GROUP BY dh.date, dh.hour, li.quantity
		),
		day_summary AS (
		    SELECT
		        date,
		        COUNT(*)::int                                                AS scheduled_hours,
		        COUNT(*) FILTER (WHERE booked_qty >= quantity)::int         AS fully_booked_hours
		    FROM hour_load
		    GROUP BY date
		)
		SELECT
		    md.d::text AS date,
		    CASE
		        WHEN ds.scheduled_hours IS NULL OR ds.scheduled_hours = 0 THEN NULL
		        ELSE ROUND(ds.fully_booked_hours::numeric / ds.scheduled_hours * 100)::int
		    END AS utilization
		FROM month_dates md
		LEFT JOIN day_summary ds ON ds.date = md.d
		ORDER BY md.d`

	rows, err := r.db.Query(ctx, query, listingID, year, month)
	if err != nil {
		return nil, fmt.Errorf("GetListingCalendar: %w", err)
	}
	defer rows.Close()

	var days []CalendarDay
	for rows.Next() {
		var d CalendarDay
		if err = rows.Scan(&d.Date, &d.Utilization); err != nil {
			return nil, fmt.Errorf("GetListingCalendar scan: %w", err)
		}
		days = append(days, d)
	}
	return days, rows.Err()
}

// ═══════════════════════════════════════════════════════════════════════════════
// Bookings
// ═══════════════════════════════════════════════════════════════════════════════

// CheckAvailability возвращает ошибку ErrConflict если запрошенный диапазон занят.
func (r *Repository) CheckAvailability(ctx context.Context, listingID uuid.UUID, quantity int32, start, end time.Time, excludeBookingID *uuid.UUID) error {
	query := `
		SELECT COALESCE(SUM(b.quantity), 0) AS booked_qty
		FROM bookings b
		JOIN listings l ON l.id = b.listing_id
		WHERE b.listing_id = $1
		  AND b.status IN ('pending', 'approved', 'active')
		  AND ($5::uuid IS NULL OR b.id != $5)
		  AND tstzrange(
		          lower(b.booking_range),
		          upper(b.booking_range) + (l.buffer_hours || ' hours')::interval,
		          '[)'
		      ) && tstzrange($2::timestamptz, $3::timestamptz, '[)')
		HAVING COALESCE(SUM(b.quantity), 0) + $4 > (SELECT quantity FROM listings WHERE id = $1)`

	var sum int64
	err := r.db.QueryRow(ctx, query, listingID, start, end, quantity, excludeBookingID).Scan(&sum)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // no conflicting rows → available
	}
	if err != nil {
		return fmt.Errorf("CheckAvailability: %w", err)
	}
	return ErrConflict
}

type CreateBookingParams struct {
	ListingID       uuid.UUID
	RenterID        uuid.UUID
	Quantity        int32
	StartTime       time.Time
	EndTime         time.Time
	TotalPrice      float64
	RenterIsPremium bool
}

func (r *Repository) CreateBooking(ctx context.Context, p CreateBookingParams) (*Booking, error) {
	query := `
		INSERT INTO bookings (listing_id, renter_id, quantity, booking_range, total_price, renter_is_premium)
		VALUES ($1, $2, $3, tstzrange($4, $5, '[)'), $6, $7)
		RETURNING id, listing_id, renter_id, quantity,
		          lower(booking_range), upper(booking_range),
		          status, cancelled_by, total_price, renter_is_premium, created_at, updated_at`

	return r.scanBooking(ctx, r.db.QueryRow(ctx, query,
		p.ListingID, p.RenterID, p.Quantity, p.StartTime, p.EndTime, p.TotalPrice, p.RenterIsPremium))
}

func (r *Repository) GetBooking(ctx context.Context, bookingID uuid.UUID) (*Booking, error) {
	return r.scanBooking(ctx, r.db.QueryRow(ctx, `
		SELECT id, listing_id, renter_id, quantity,
		       lower(booking_range), upper(booking_range),
		       status, cancelled_by, total_price, renter_is_premium, created_at, updated_at
		FROM bookings WHERE id = $1`, bookingID))
}

type ListBookingsParams struct {
	ListingID *uuid.UUID
	RenterID  *uuid.UUID
	OwnerID   *uuid.UUID
	Status    *string
	Page      int32
	PageSize  int32
	CallerID  *uuid.UUID
}

func (r *Repository) ListBookings(ctx context.Context, p ListBookingsParams) ([]BookingListItem, int64, error) {
	if p.PageSize <= 0 {
		p.PageSize = 20
	}
	if p.Page <= 0 {
		p.Page = 1
	}
	offset := (p.Page - 1) * p.PageSize

	rows, err := r.db.Query(ctx, `
		SELECT b.id, b.listing_id, b.renter_id, b.quantity,
		       lower(b.booking_range), upper(b.booking_range),
		       b.status, b.cancelled_by, b.total_price, b.renter_is_premium, b.created_at, b.updated_at,
		       l.owner_id, l.title, l.price_per_hour, l.address, l.status,
		       l.avg_rating, l.review_count, l.owner_is_premium,
		       (SELECT object_key FROM listing_media
		        WHERE listing_id = l.id AND media_type = 'photo'
		        ORDER BY sort_order ASC LIMIT 1) AS cover_key,
		       COALESCE((
		           SELECT TRUE FROM reviews
		           WHERE booking_id = b.id AND author_id = $7
		           LIMIT 1
		       ), FALSE) AS has_my_review,
		       COUNT(*) OVER() AS total
		FROM bookings b
		JOIN listings l ON l.id = b.listing_id
		WHERE ($1::uuid IS NULL OR b.listing_id = $1)
		  AND ($2::uuid IS NULL OR b.renter_id  = $2)
		  AND ($3::uuid IS NULL OR l.owner_id   = $3)
		  AND ($4::text IS NULL OR b.status     = $4)
		ORDER BY upper(b.booking_range) ASC
		LIMIT $5 OFFSET $6`,
		p.ListingID, p.RenterID, p.OwnerID, p.Status, p.PageSize, offset, p.CallerID)
	if err != nil {
		return nil, 0, fmt.Errorf("ListBookings: %w", err)
	}
	defer rows.Close()

	var items []BookingListItem
	var total int64
	for rows.Next() {
		var b BookingListItem
		var coverKey *string
		if err = rows.Scan(
			&b.ID, &b.ListingID, &b.RenterID, &b.Quantity,
			&b.StartTime, &b.EndTime,
			&b.Status, &b.CancelledBy, &b.TotalPrice, &b.RenterIsPremium, &b.CreatedAt, &b.UpdatedAt,
			&b.Listing.OwnerID, &b.Listing.Title, &b.Listing.PricePerHour,
			&b.Listing.Address, &b.Listing.Status,
			&b.Listing.AvgRating, &b.Listing.ReviewCount, &b.Listing.OwnerIsPremium,
			&coverKey, &b.HasMyReview, &total,
		); err != nil {
			return nil, 0, fmt.Errorf("ListBookings scan: %w", err)
		}
		b.Listing.ListingID = b.ListingID
		if coverKey != nil {
			b.Listing.CoverURL = *coverKey
		}
		items = append(items, b)
	}
	return items, total, rows.Err()
}

func (r *Repository) HasReview(ctx context.Context, bookingID, authorID uuid.UUID) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM reviews WHERE booking_id=$1 AND author_id=$2)`,
		bookingID, authorID,
	).Scan(&exists)
	return exists, err
}

func (r *Repository) UpdateBookingStatus(ctx context.Context, bookingID uuid.UUID, status string, cancelledBy *string) (*Booking, error) {
	return r.scanBooking(ctx, r.db.QueryRow(ctx, `
		UPDATE bookings
		SET status       = $2,
		    cancelled_by = CASE WHEN $3::text IS NOT NULL THEN $3 ELSE cancelled_by END,
		    updated_at   = NOW()
		WHERE id = $1
		RETURNING id, listing_id, renter_id, quantity,
		          lower(booking_range), upper(booking_range),
		          status, cancelled_by, total_price, renter_is_premium, created_at, updated_at`,
		bookingID, status, cancelledBy))
}

// ExpirePendingBookings переводит pending→cancelled(system) если created_at < NOW()-24h.
func (r *Repository) ExpirePendingBookings(ctx context.Context) ([]Booking, error) {
	rows, err := r.db.Query(ctx, `
		UPDATE bookings
		SET status       = 'cancelled',
		    cancelled_by = 'system',
		    updated_at   = NOW()
		WHERE status = 'pending'
		  AND created_at < NOW() - INTERVAL '24 hours'
		RETURNING id, listing_id, renter_id, quantity,
		          lower(booking_range), upper(booking_range),
		          status, cancelled_by, total_price, renter_is_premium, created_at, updated_at`)
	if err != nil {
		return nil, fmt.Errorf("ExpirePendingBookings: %w", err)
	}
	defer rows.Close()
	return scanBookingRows(rows)
}

// ActivateApprovedBookings переводит approved→active когда наступил start_time.
func (r *Repository) ActivateApprovedBookings(ctx context.Context) ([]Booking, error) {
	rows, err := r.db.Query(ctx, `
		UPDATE bookings
		SET status     = 'active',
		    updated_at = NOW()
		WHERE status = 'approved'
		  AND lower(booking_range) <= NOW()
		RETURNING id, listing_id, renter_id, quantity,
		          lower(booking_range), upper(booking_range),
		          status, cancelled_by, total_price, renter_is_premium, created_at, updated_at`)
	if err != nil {
		return nil, fmt.Errorf("ActivateApprovedBookings: %w", err)
	}
	defer rows.Close()
	return scanBookingRows(rows)
}

// CompleteActiveBookings переводит active→completed когда наступил end_time.
func (r *Repository) CompleteActiveBookings(ctx context.Context) ([]Booking, error) {
	rows, err := r.db.Query(ctx, `
		UPDATE bookings
		SET status     = 'completed',
		    updated_at = NOW()
		WHERE status = 'active'
		  AND upper(booking_range) <= NOW()
		RETURNING id, listing_id, renter_id, quantity,
		          lower(booking_range), upper(booking_range),
		          status, cancelled_by, total_price, renter_is_premium, created_at, updated_at`)
	if err != nil {
		return nil, fmt.Errorf("CompleteActiveBookings: %w", err)
	}
	defer rows.Close()
	return scanBookingRows(rows)
}

// ═══════════════════════════════════════════════════════════════════════════════
// Booking Extensions
// ═══════════════════════════════════════════════════════════════════════════════

func (r *Repository) CreateExtensionRequest(ctx context.Context, bookingID uuid.UUID, newEndTime time.Time) (*BookingExtension, error) {
	var ext BookingExtension
	err := r.db.QueryRow(ctx, `
		INSERT INTO booking_extensions (booking_id, new_end_time)
		VALUES ($1, $2)
		RETURNING id, booking_id, new_end_time, status, created_at, updated_at`,
		bookingID, newEndTime).
		Scan(&ext.ID, &ext.BookingID, &ext.NewEndTime, &ext.Status, &ext.CreatedAt, &ext.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, fmt.Errorf("%w: extension already pending", ErrConflict)
		}
		return nil, fmt.Errorf("CreateExtensionRequest: %w", err)
	}
	return &ext, nil
}

// GetPendingExtension возвращает nil, nil если pending-запроса нет.
func (r *Repository) GetPendingExtension(ctx context.Context, bookingID uuid.UUID) (*BookingExtension, error) {
	var ext BookingExtension
	err := r.db.QueryRow(ctx, `
		SELECT id, booking_id, new_end_time, status, created_at, updated_at
		FROM booking_extensions
		WHERE booking_id = $1 AND status = 'pending'`,
		bookingID).
		Scan(&ext.ID, &ext.BookingID, &ext.NewEndTime, &ext.Status, &ext.CreatedAt, &ext.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("GetPendingExtension: %w", err)
	}
	return &ext, nil
}

func (r *Repository) UpdateExtensionStatus(ctx context.Context, extensionID uuid.UUID, status string) (*BookingExtension, error) {
	var ext BookingExtension
	err := r.db.QueryRow(ctx, `
		UPDATE booking_extensions
		SET status = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, booking_id, new_end_time, status, created_at, updated_at`,
		extensionID, status).
		Scan(&ext.ID, &ext.BookingID, &ext.NewEndTime, &ext.Status, &ext.CreatedAt, &ext.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("UpdateExtensionStatus: %w", err)
	}
	return &ext, nil
}

// RejectPendingExtension отклоняет pending-запрос на продление для брони.
// Возвращает nil, nil если pending-запроса не было.
func (r *Repository) RejectPendingExtension(ctx context.Context, bookingID uuid.UUID) (*BookingExtension, error) {
	var ext BookingExtension
	err := r.db.QueryRow(ctx, `
		UPDATE booking_extensions
		SET status = 'rejected', updated_at = NOW()
		WHERE booking_id = $1 AND status = 'pending'
		RETURNING id, booking_id, new_end_time, status, created_at, updated_at`,
		bookingID).
		Scan(&ext.ID, &ext.BookingID, &ext.NewEndTime, &ext.Status, &ext.CreatedAt, &ext.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("RejectPendingExtension: %w", err)
	}
	return &ext, nil
}

func scanBookingRows(rows pgx.Rows) ([]Booking, error) {
	var bookings []Booking
	for rows.Next() {
		var b Booking
		if err := rows.Scan(
			&b.ID, &b.ListingID, &b.RenterID, &b.Quantity,
			&b.StartTime, &b.EndTime,
			&b.Status, &b.CancelledBy, &b.TotalPrice, &b.RenterIsPremium, &b.CreatedAt, &b.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanBookingRows: %w", err)
		}
		bookings = append(bookings, b)
	}
	return bookings, rows.Err()
}

func (r *Repository) ExtendBooking(ctx context.Context, bookingID uuid.UUID, newEnd time.Time) (*Booking, error) {
	return r.scanBooking(ctx, r.db.QueryRow(ctx, `
		UPDATE bookings
		SET booking_range = tstzrange(lower(booking_range), $2, '[)'),
		    updated_at    = NOW()
		WHERE id = $1
		RETURNING id, listing_id, renter_id, quantity,
		          lower(booking_range), upper(booking_range),
		          status, cancelled_by, total_price, renter_is_premium, created_at, updated_at`,
		bookingID, newEnd))
}

// ═══════════════════════════════════════════════════════════════════════════════
// Reviews
// ═══════════════════════════════════════════════════════════════════════════════

type CreateReviewParams struct {
	BookingID       uuid.UUID
	ListingID       uuid.UUID
	AuthorID        uuid.UUID
	TargetID        *uuid.UUID
	ReviewType      string
	Rating          int32
	Comment         string
	AuthorIsPremium bool
}

func (r *Repository) CreateReview(ctx context.Context, p CreateReviewParams) (*Review, error) {
	var rev Review
	err := r.db.QueryRow(ctx, `
		INSERT INTO reviews (booking_id, listing_id, author_id, target_id, review_type, rating, comment, author_is_premium)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, booking_id, listing_id, author_id, target_id, review_type, rating, comment, author_is_premium, created_at`,
		p.BookingID, p.ListingID, p.AuthorID, p.TargetID, p.ReviewType, p.Rating, p.Comment, p.AuthorIsPremium,
	).Scan(&rev.ID, &rev.BookingID, &rev.ListingID, &rev.AuthorID, &rev.TargetID,
		&rev.ReviewType, &rev.Rating, &rev.Comment, &rev.AuthorIsPremium, &rev.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrAlreadyReviewed
		}
		return nil, fmt.Errorf("CreateReview: %w", err)
	}
	return &rev, nil
}

func reviewsOrderBy(sort string) string {
	switch sort {
	case "old":
		return "ORDER BY created_at ASC"
	case "high":
		return "ORDER BY rating DESC, created_at DESC"
	case "low":
		return "ORDER BY rating ASC, created_at DESC"
	default:
		return "ORDER BY created_at DESC"
	}
}

func (r *Repository) ListListingReviews(ctx context.Context, listingID uuid.UUID, page, pageSize int32, sort string, ratingFilter []int32) ([]Review, int64, error) {
	if pageSize <= 0 {
		pageSize = 20
	}
	if page <= 0 {
		page = 1
	}
	offset := (page - 1) * pageSize

	var (
		query string
		args  []any
	)
	if len(ratingFilter) > 0 {
		query = fmt.Sprintf(`
			SELECT id, booking_id, listing_id, author_id, target_id,
			       review_type, rating, comment, author_is_premium, created_at,
			       COUNT(*) OVER() AS total
			FROM reviews
			WHERE listing_id = $1 AND review_type = 'renter_to_listing' AND rating = ANY($4)
			%s
			LIMIT $2 OFFSET $3`, reviewsOrderBy(sort))
		args = []any{listingID, pageSize, offset, ratingFilter}
	} else {
		query = fmt.Sprintf(`
			SELECT id, booking_id, listing_id, author_id, target_id,
			       review_type, rating, comment, author_is_premium, created_at,
			       COUNT(*) OVER() AS total
			FROM reviews
			WHERE listing_id = $1 AND review_type = 'renter_to_listing'
			%s
			LIMIT $2 OFFSET $3`, reviewsOrderBy(sort))
		args = []any{listingID, pageSize, offset}
	}

	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("ListListingReviews: %w", err)
	}
	defer rows.Close()

	return scanReviews(rows)
}

func (r *Repository) ListUserReviews(ctx context.Context, userID uuid.UUID, page, pageSize int32, sort string, ratingFilter []int32) ([]Review, int64, error) {
	if pageSize <= 0 {
		pageSize = 20
	}
	if page <= 0 {
		page = 1
	}
	offset := (page - 1) * pageSize

	var (
		query string
		args  []any
	)
	if len(ratingFilter) > 0 {
		query = fmt.Sprintf(`
			SELECT id, booking_id, listing_id, author_id, target_id,
			       review_type, rating, comment, author_is_premium, created_at,
			       COUNT(*) OVER() AS total
			FROM reviews
			WHERE target_id = $1 AND review_type = 'owner_to_renter' AND rating = ANY($4)
			%s
			LIMIT $2 OFFSET $3`, reviewsOrderBy(sort))
		args = []any{userID, pageSize, offset, ratingFilter}
	} else {
		query = fmt.Sprintf(`
			SELECT id, booking_id, listing_id, author_id, target_id,
			       review_type, rating, comment, author_is_premium, created_at,
			       COUNT(*) OVER() AS total
			FROM reviews
			WHERE target_id = $1 AND review_type = 'owner_to_renter'
			%s
			LIMIT $2 OFFSET $3`, reviewsOrderBy(sort))
		args = []any{userID, pageSize, offset}
	}

	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("ListUserReviews: %w", err)
	}
	defer rows.Close()

	return scanReviews(rows)
}

func scanReviews(rows pgx.Rows) ([]Review, int64, error) {
	var reviews []Review
	var total int64
	for rows.Next() {
		var rv Review
		if err := rows.Scan(
			&rv.ID, &rv.BookingID, &rv.ListingID, &rv.AuthorID, &rv.TargetID,
			&rv.ReviewType, &rv.Rating, &rv.Comment, &rv.AuthorIsPremium, &rv.CreatedAt, &total,
		); err != nil {
			return nil, 0, fmt.Errorf("scanReviews: %w", err)
		}
		reviews = append(reviews, rv)
	}
	return reviews, total, rows.Err()
}

// UpdateListingRating пересчитывает рейтинг объявления при новом отзыве.
func (r *Repository) UpdateListingRating(ctx context.Context, listingID uuid.UUID, newAvg float64, newCount int32) error {
	_, err := r.db.Exec(ctx,
		`UPDATE listings SET avg_rating = $2, review_count = $3, updated_at = NOW() WHERE id = $1`,
		listingID, newAvg, newCount)
	if err != nil {
		return fmt.Errorf("UpdateListingRating: %w", err)
	}
	return nil
}

// CountActiveListingsByOwner возвращает количество активных объявлений владельца.
func (r *Repository) CountActiveListingsByOwner(ctx context.Context, ownerID uuid.UUID) (int64, error) {
	var count int64
	err := r.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM listings WHERE owner_id = $1 AND status != 'deleted'`,
		ownerID,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("CountActiveListingsByOwner: %w", err)
	}
	return count, nil
}

// UpdateOwnerPremiumStatus обновляет owner_is_premium для всех объявлений владельца.
func (r *Repository) UpdateOwnerPremiumStatus(ctx context.Context, ownerID uuid.UUID, isPremium bool) error {
	_, err := r.db.Exec(ctx,
		`UPDATE listings SET owner_is_premium = $2, updated_at = NOW() WHERE owner_id = $1 AND status != 'deleted'`,
		ownerID, isPremium,
	)
	if err != nil {
		return fmt.Errorf("UpdateOwnerPremiumStatus: %w", err)
	}
	return nil
}

func (r *Repository) UpdateRenterPremiumInBookings(ctx context.Context, renterID uuid.UUID, isPremium bool) error {
	_, err := r.db.Exec(ctx,
		`UPDATE bookings SET renter_is_premium = $2, updated_at = NOW()
		 WHERE renter_id = $1 AND status IN ('pending', 'approved', 'active')`,
		renterID, isPremium,
	)
	if err != nil {
		return fmt.Errorf("UpdateRenterPremiumInBookings: %w", err)
	}
	return nil
}

// ═══════════════════════════════════════════════════════════════════════════════
// Helpers
// ═══════════════════════════════════════════════════════════════════════════════

func (r *Repository) scanListing(ctx context.Context, row pgx.Row) (*Listing, error) {
	var l Listing
	err := row.Scan(
		&l.ID, &l.OwnerID, &l.Title, &l.Description, &l.CategoryID, &l.PricePerHour,
		&l.Quantity, &l.BufferHours, &l.Lat, &l.Lon,
		&l.Address, &l.Status, &l.AvgRating, &l.ReviewCount, &l.OwnerIsPremium,
		&l.CreatedAt, &l.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanListing: %w", err)
	}
	return &l, nil
}

func (r *Repository) scanBooking(ctx context.Context, row pgx.Row) (*Booking, error) {
	var b Booking
	err := row.Scan(
		&b.ID, &b.ListingID, &b.RenterID, &b.Quantity,
		&b.StartTime, &b.EndTime,
		&b.Status, &b.CancelledBy, &b.TotalPrice, &b.RenterIsPremium, &b.CreatedAt, &b.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanBooking: %w", err)
	}
	return &b, nil
}

// ═══════════════════════════════════════════════════════════════════════════════
// Admin
// ═══════════════════════════════════════════════════════════════════════════════

type CategoryWithCount struct {
	Category
	ListingCount int64
}

// AdminGetListing возвращает объявление по ID без фильтра по статусу (включая deleted).
func (r *Repository) AdminGetListing(ctx context.Context, listingID uuid.UUID) (*Listing, error) {
	query := `
		SELECT l.id, l.owner_id, l.title, l.description, l.category_id, l.price_per_hour,
		       l.quantity, l.buffer_hours,
		       ST_Y(l.location::geometry), ST_X(l.location::geometry),
		       l.address, l.status, l.avg_rating, l.review_count, l.owner_is_premium, l.created_at, l.updated_at,
		       c.id, c.parent_id, c.name_ru, c.name_en, c.slug, c.sort_order
		FROM listings l
		JOIN categories c ON c.id = l.category_id
		WHERE l.id = $1`

	var l Listing
	var cat Category
	err := r.db.QueryRow(ctx, query, listingID).Scan(
		&l.ID, &l.OwnerID, &l.Title, &l.Description, &l.CategoryID, &l.PricePerHour,
		&l.Quantity, &l.BufferHours, &l.Lat, &l.Lon,
		&l.Address, &l.Status, &l.AvgRating, &l.ReviewCount, &l.OwnerIsPremium,
		&l.CreatedAt, &l.UpdatedAt,
		&cat.ID, &cat.ParentID, &cat.NameRu, &cat.NameEn, &cat.Slug, &cat.SortOrder,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("AdminGetListing: %w", err)
	}
	l.Category = &cat
	if err = r.loadListingRelations(ctx, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// AdminListListings возвращает все объявления (включая deleted) для admin-панели.
func (r *Repository) AdminListListings(ctx context.Context, limit, offset int) ([]Listing, int64, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, owner_id, title, description, category_id, price_per_hour,
		       quantity, buffer_hours,
		       ST_Y(location::geometry), ST_X(location::geometry),
		       address, status, avg_rating, review_count, owner_is_premium, created_at, updated_at,
		       COUNT(*) OVER() AS total
		FROM listings
		ORDER BY created_at DESC
		LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("AdminListListings: %w", err)
	}
	defer rows.Close()

	var listings []Listing
	var total int64
	for rows.Next() {
		var l Listing
		if err = rows.Scan(
			&l.ID, &l.OwnerID, &l.Title, &l.Description, &l.CategoryID, &l.PricePerHour,
			&l.Quantity, &l.BufferHours, &l.Lat, &l.Lon,
			&l.Address, &l.Status, &l.AvgRating, &l.ReviewCount, &l.OwnerIsPremium,
			&l.CreatedAt, &l.UpdatedAt, &total,
		); err != nil {
			return nil, 0, fmt.Errorf("AdminListListings scan: %w", err)
		}
		listings = append(listings, l)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}
	if err = r.loadListingsBatchSummary(ctx, listings); err != nil {
		return nil, 0, err
	}
	return listings, total, nil
}

// AdminListBookings возвращает все бронирования с опциональной фильтрацией по статусу.
func (r *Repository) AdminListBookings(ctx context.Context, limit, offset int, status *string) ([]BookingListItem, int64, error) {
	rows, err := r.db.Query(ctx, `
		SELECT b.id, b.listing_id, b.renter_id, b.quantity,
		       lower(b.booking_range), upper(b.booking_range),
		       b.status, b.cancelled_by, b.total_price, b.renter_is_premium, b.created_at, b.updated_at,
		       l.owner_id, l.title, l.price_per_hour, l.address, l.status,
		       l.avg_rating, l.review_count, l.owner_is_premium,
		       (SELECT object_key FROM listing_media
		        WHERE listing_id = l.id AND media_type = 'photo'
		        ORDER BY sort_order ASC LIMIT 1) AS cover_key,
		       COUNT(*) OVER() AS total
		FROM bookings b
		JOIN listings l ON l.id = b.listing_id
		WHERE ($1::text IS NULL OR b.status = $1)
		ORDER BY b.created_at DESC
		LIMIT $2 OFFSET $3`, status, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("AdminListBookings: %w", err)
	}
	defer rows.Close()

	var items []BookingListItem
	var total int64
	for rows.Next() {
		var b BookingListItem
		var coverKey *string
		if err = rows.Scan(
			&b.ID, &b.ListingID, &b.RenterID, &b.Quantity,
			&b.StartTime, &b.EndTime,
			&b.Status, &b.CancelledBy, &b.TotalPrice, &b.RenterIsPremium, &b.CreatedAt, &b.UpdatedAt,
			&b.Listing.OwnerID, &b.Listing.Title, &b.Listing.PricePerHour,
			&b.Listing.Address, &b.Listing.Status,
			&b.Listing.AvgRating, &b.Listing.ReviewCount, &b.Listing.OwnerIsPremium,
			&coverKey, &total,
		); err != nil {
			return nil, 0, fmt.Errorf("AdminListBookings scan: %w", err)
		}
		b.Listing.ListingID = b.ListingID
		if coverKey != nil {
			b.Listing.CoverURL = *coverKey
		}
		items = append(items, b)
	}
	return items, total, rows.Err()
}

// GetCategoriesWithCount возвращает все категории с кол-вом активных объявлений.
func (r *Repository) GetCategoriesWithCount(ctx context.Context) ([]CategoryWithCount, error) {
	rows, err := r.db.Query(ctx, `
		SELECT c.id, c.parent_id, c.name_ru, c.name_en, c.slug, c.sort_order,
		       COUNT(l.id) FILTER (WHERE l.status != 'deleted') AS listing_count
		FROM categories c
		LEFT JOIN listings l ON l.category_id = c.id
		GROUP BY c.id
		ORDER BY c.sort_order, c.id`)
	if err != nil {
		return nil, fmt.Errorf("GetCategoriesWithCount: %w", err)
	}
	defer rows.Close()

	var cats []CategoryWithCount
	for rows.Next() {
		var c CategoryWithCount
		if err = rows.Scan(&c.ID, &c.ParentID, &c.NameRu, &c.NameEn, &c.Slug, &c.SortOrder, &c.ListingCount); err != nil {
			return nil, fmt.Errorf("GetCategoriesWithCount scan: %w", err)
		}
		cats = append(cats, c)
	}
	return cats, rows.Err()
}

// CreateCategory создаёт новую категорию.
func (r *Repository) CreateCategory(ctx context.Context, nameRu, nameEn, slug string, parentID *int32, sortOrder int32) (Category, error) {
	var c Category
	err := r.db.QueryRow(ctx, `
		INSERT INTO categories (name_ru, name_en, slug, parent_id, sort_order)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, parent_id, name_ru, name_en, slug, sort_order`,
		nameRu, nameEn, slug, parentID, sortOrder,
	).Scan(&c.ID, &c.ParentID, &c.NameRu, &c.NameEn, &c.Slug, &c.SortOrder)
	if err != nil {
		return Category{}, fmt.Errorf("CreateCategory: %w", err)
	}
	return c, nil
}

// UpdateCategory обновляет name_ru и name_en категории по ID.
func (r *Repository) UpdateCategory(ctx context.Context, id int32, nameRu, nameEn string) (Category, error) {
	var c Category
	err := r.db.QueryRow(ctx, `
		UPDATE categories SET name_ru = $2, name_en = $3
		WHERE id = $1
		RETURNING id, parent_id, name_ru, name_en, slug, sort_order`,
		id, nameRu, nameEn,
	).Scan(&c.ID, &c.ParentID, &c.NameRu, &c.NameEn, &c.Slug, &c.SortOrder)
	if errors.Is(err, pgx.ErrNoRows) {
		return Category{}, ErrNotFound
	}
	if err != nil {
		return Category{}, fmt.Errorf("UpdateCategory: %w", err)
	}
	return c, nil
}

// AdminMigrateAndDeleteCategory атомарно переносит объявления из fromID в toID и удаляет fromID.
func (r *Repository) AdminMigrateAndDeleteCategory(ctx context.Context, fromID, toID int32) (int64, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("AdminMigrateAndDeleteCategory begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	tag, err := tx.Exec(ctx,
		`UPDATE listings SET category_id = $2 WHERE category_id = $1 AND status != 'deleted'`,
		fromID, toID)
	if err != nil {
		return 0, fmt.Errorf("AdminMigrateAndDeleteCategory update: %w", err)
	}
	migrated := tag.RowsAffected()

	_, err = tx.Exec(ctx, `DELETE FROM categories WHERE id = $1`, fromID)
	if err != nil {
		return 0, fmt.Errorf("AdminMigrateAndDeleteCategory delete: %w", err)
	}

	if err = tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("AdminMigrateAndDeleteCategory commit: %w", err)
	}
	return migrated, nil
}

// CountListingsByStatus возвращает карту status → count.
func (r *Repository) CountListingsByStatus(ctx context.Context) (map[string]int64, error) {
	rows, err := r.db.Query(ctx, `SELECT status, COUNT(*) FROM listings GROUP BY status`)
	if err != nil {
		return nil, fmt.Errorf("CountListingsByStatus: %w", err)
	}
	defer rows.Close()

	result := make(map[string]int64)
	for rows.Next() {
		var s string
		var n int64
		if err = rows.Scan(&s, &n); err != nil {
			return nil, fmt.Errorf("CountListingsByStatus scan: %w", err)
		}
		result[s] = n
	}
	return result, rows.Err()
}

// CountBookingsByStatus возвращает карту status → count.
func (r *Repository) CountBookingsByStatus(ctx context.Context) (map[string]int64, error) {
	rows, err := r.db.Query(ctx, `SELECT status, COUNT(*) FROM bookings GROUP BY status`)
	if err != nil {
		return nil, fmt.Errorf("CountBookingsByStatus: %w", err)
	}
	defer rows.Close()

	result := make(map[string]int64)
	for rows.Next() {
		var s string
		var n int64
		if err = rows.Scan(&s, &n); err != nil {
			return nil, fmt.Errorf("CountBookingsByStatus scan: %w", err)
		}
		result[s] = n
	}
	return result, rows.Err()
}

// SumCompletedRevenue возвращает сумму total_price всех completed-бронирований.
func (r *Repository) SumCompletedRevenue(ctx context.Context) (float64, error) {
	var total float64
	err := r.db.QueryRow(ctx,
		`SELECT COALESCE(SUM(total_price), 0) FROM bookings WHERE status = 'completed'`,
	).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("SumCompletedRevenue: %w", err)
	}
	return total, nil
}

// CountTotalReviews возвращает общее кол-во отзывов.
func (r *Repository) CountTotalReviews(ctx context.Context) (int64, error) {
	var n int64
	err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM reviews`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("CountTotalReviews: %w", err)
	}
	return n, nil
}

// GetListingOwnerID возвращает owner_id объявления без фильтра по статусу.
// Используется для авторизации в GetBooking когда объявление может быть удалено.
func (r *Repository) GetListingOwnerID(ctx context.Context, listingID uuid.UUID) (uuid.UUID, error) {
	var ownerID uuid.UUID
	err := r.db.QueryRow(ctx, `SELECT owner_id FROM listings WHERE id = $1`, listingID).Scan(&ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("GetListingOwnerID: %w", err)
	}
	return ownerID, nil
}

// AdminDeleteListingWithCascade мягко удаляет объявление и отменяет его pending/approved бронирования.
func (r *Repository) AdminDeleteListingWithCascade(ctx context.Context, listingID uuid.UUID) (int64, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("AdminDeleteListingWithCascade begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	tag, err := tx.Exec(ctx,
		`UPDATE listings SET status = 'deleted', updated_at = NOW() WHERE id = $1 AND status != 'deleted'`,
		listingID)
	if err != nil {
		return 0, fmt.Errorf("AdminDeleteListingWithCascade delete listing: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return 0, ErrNotFound
	}

	tag, err = tx.Exec(ctx,
		`UPDATE bookings SET status = 'cancelled', cancelled_by = 'system', updated_at = NOW()
		 WHERE listing_id = $1 AND status IN ('pending', 'approved')`,
		listingID)
	if err != nil {
		return 0, fmt.Errorf("AdminDeleteListingWithCascade cancel bookings: %w", err)
	}

	if err = tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("AdminDeleteListingWithCascade commit: %w", err)
	}
	return tag.RowsAffected(), nil
}

// AdminPauseUserListings переводит все active-объявления пользователя в paused.
func (r *Repository) AdminPauseUserListings(ctx context.Context, ownerID uuid.UUID) (int64, error) {
	tag, err := r.db.Exec(ctx,
		`UPDATE listings SET status = 'paused', updated_at = NOW()
		 WHERE owner_id = $1 AND status = 'active'`,
		ownerID)
	if err != nil {
		return 0, fmt.Errorf("AdminPauseUserListings: %w", err)
	}
	return tag.RowsAffected(), nil
}

// AdminCancelUserBookings отменяет pending/approved бронирования пользователя в обеих ролях.
func (r *Repository) AdminCancelUserBookings(ctx context.Context, userID uuid.UUID) (int64, error) {
	tag, err := r.db.Exec(ctx,
		`UPDATE bookings SET status = 'cancelled', cancelled_by = 'system', updated_at = NOW()
		 WHERE status IN ('pending', 'approved')
		   AND (renter_id = $1
		        OR listing_id IN (SELECT id FROM listings WHERE owner_id = $1))`,
		userID)
	if err != nil {
		return 0, fmt.Errorf("AdminCancelUserBookings: %w", err)
	}
	return tag.RowsAffected(), nil
}

// AdminListAllReviews возвращает все отзывы с пагинацией для admin-панели.
func (r *Repository) AdminListAllReviews(ctx context.Context, limit, offset int) ([]Review, int64, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, booking_id, listing_id, author_id, target_id,
		       review_type, rating, comment, author_is_premium, created_at,
		       COUNT(*) OVER() AS total
		FROM reviews
		ORDER BY created_at DESC
		LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("AdminListAllReviews: %w", err)
	}
	defer rows.Close()

	var reviews []Review
	var total int64
	for rows.Next() {
		var rv Review
		if err = rows.Scan(
			&rv.ID, &rv.BookingID, &rv.ListingID, &rv.AuthorID, &rv.TargetID,
			&rv.ReviewType, &rv.Rating, &rv.Comment, &rv.AuthorIsPremium, &rv.CreatedAt, &total,
		); err != nil {
			return nil, 0, fmt.Errorf("AdminListAllReviews scan: %w", err)
		}
		reviews = append(reviews, rv)
	}
	return reviews, total, rows.Err()
}

// AdminDeleteReview удаляет отзыв по ID, возвращает listing_id для пересчёта рейтинга.
func (r *Repository) AdminDeleteReview(ctx context.Context, reviewID uuid.UUID) (*Review, error) {
	var rv Review
	err := r.db.QueryRow(ctx, `
		DELETE FROM reviews WHERE id = $1
		RETURNING id, booking_id, listing_id, author_id, target_id,
		          review_type, rating, comment, author_is_premium, created_at`,
		reviewID,
	).Scan(
		&rv.ID, &rv.BookingID, &rv.ListingID, &rv.AuthorID, &rv.TargetID,
		&rv.ReviewType, &rv.Rating, &rv.Comment, &rv.AuthorIsPremium, &rv.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("AdminDeleteReview: %w", err)
	}
	return &rv, nil
}

// RecalcListingRating пересчитывает рейтинг объявления напрямую по текущим отзывам.
func (r *Repository) RecalcListingRating(ctx context.Context, listingID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		UPDATE listings SET
			avg_rating   = COALESCE((SELECT AVG(rating) FROM reviews WHERE listing_id = $1 AND review_type = 'renter_to_listing'), 0),
			review_count = (SELECT COUNT(*) FROM reviews WHERE listing_id = $1 AND review_type = 'renter_to_listing'),
			updated_at   = NOW()
		WHERE id = $1`, listingID)
	if err != nil {
		return fmt.Errorf("RecalcListingRating: %w", err)
	}
	return nil
}

func (r *Repository) loadListingRelations(ctx context.Context, l *Listing) error {
	// Media
	mediaRows, err := r.db.Query(ctx,
		`SELECT id, listing_id, object_key, media_type, sort_order FROM listing_media
		 WHERE listing_id = $1 ORDER BY sort_order`, l.ID)
	if err != nil {
		return fmt.Errorf("loadListingRelations media: %w", err)
	}
	defer mediaRows.Close()
	for mediaRows.Next() {
		var m ListingMedia
		if err = mediaRows.Scan(&m.ID, &m.ListingID, &m.ObjectKey, &m.MediaType, &m.SortOrder); err != nil {
			return fmt.Errorf("loadListingRelations media scan: %w", err)
		}
		l.Media = append(l.Media, m)
	}
	if err = mediaRows.Err(); err != nil {
		return err
	}

	// Attributes
	attrRows, err := r.db.Query(ctx,
		`SELECT id, listing_id, key, value FROM listing_attributes WHERE listing_id = $1`, l.ID)
	if err != nil {
		return fmt.Errorf("loadListingRelations attrs: %w", err)
	}
	defer attrRows.Close()
	for attrRows.Next() {
		var a ListingAttribute
		if err = attrRows.Scan(&a.ID, &a.ListingID, &a.Key, &a.Value); err != nil {
			return fmt.Errorf("loadListingRelations attrs scan: %w", err)
		}
		l.Attributes = append(l.Attributes, a)
	}
	if err = attrRows.Err(); err != nil {
		return err
	}

	// Availability bounds: earliest bookable date and latest end date across current/future periods.
	// GREATEST(..., CURRENT_DATE) ensures available_from is never in the past.
	if err = r.db.QueryRow(ctx, `
		SELECT GREATEST(MIN(valid_from), CURRENT_DATE), MAX(valid_until)
		FROM listing_availability
		WHERE listing_id = $1 AND valid_until >= CURRENT_DATE
	`, l.ID).Scan(&l.AvailableFrom, &l.AvailableUntil); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("loadListingRelations availability: %w", err)
	}
	return nil
}

func isUniqueViolation(err error) bool {
	return err != nil && (fmt.Sprintf("%s", err) == "ERROR: duplicate key value violates unique constraint" ||
		containsStr(err.Error(), "unique constraint") ||
		containsStr(err.Error(), "23505"))
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && containsSubStr(s, sub))
}

func containsSubStr(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
