CREATE EXTENSION IF NOT EXISTS "pgcrypto";
CREATE EXTENSION IF NOT EXISTS "postgis";
CREATE EXTENSION IF NOT EXISTS "btree_gist";

-- ─── Категории ────────────────────────────────────────────────────────────────

CREATE TABLE categories (
    id          SERIAL PRIMARY KEY,
    parent_id   INT REFERENCES categories(id),
    name_ru     TEXT NOT NULL,
    name_en     TEXT NOT NULL,
    slug        TEXT NOT NULL UNIQUE,
    sort_order  INT  NOT NULL DEFAULT 0
);

-- ─── Объявления ───────────────────────────────────────────────────────────────

CREATE TABLE listings (
    id              UUID          PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id        UUID          NOT NULL,
    title           TEXT          NOT NULL,
    description     TEXT          NOT NULL DEFAULT '',
    category_id     INT           NOT NULL REFERENCES categories(id),
    price_per_hour  NUMERIC(10,2) NOT NULL CHECK (price_per_hour > 0),
    quantity        INT           NOT NULL DEFAULT 1 CHECK (quantity > 0),
    buffer_hours    INT           NOT NULL DEFAULT 0 CHECK (buffer_hours >= 0),
    location        GEOGRAPHY(POINT, 4326),
    address         TEXT,
    status          TEXT          NOT NULL DEFAULT 'active'
                    CHECK (status IN ('active', 'paused', 'deleted')),
    avg_rating       NUMERIC(3,2)  NOT NULL DEFAULT 0,
    review_count     INT           NOT NULL DEFAULT 0,
    owner_is_premium BOOLEAN       NOT NULL DEFAULT false,
    search_vector    TSVECTOR,
    created_at       TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_listings_owner    ON listings(owner_id) WHERE status != 'deleted';
CREATE INDEX idx_listings_category ON listings(category_id) WHERE status = 'active';
CREATE INDEX idx_listings_location ON listings USING GIST(location) WHERE status = 'active';
CREATE INDEX idx_listings_fts      ON listings USING GIN(search_vector);

CREATE FUNCTION listings_search_vector_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.search_vector := to_tsvector('russian', coalesce(NEW.title, '') || ' ' || coalesce(NEW.description, ''));
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_listings_search_vector
    BEFORE INSERT OR UPDATE OF title, description ON listings
    FOR EACH ROW EXECUTE FUNCTION listings_search_vector_update();

-- ─── Расписание доступности ───────────────────────────────────────────────────

-- weekday_hours: JSON-объект {"1":[9,10,11],"2":[9,10,11]} (1=пн, 7=вс)
CREATE TABLE listing_availability (
    id            UUID  PRIMARY KEY DEFAULT gen_random_uuid(),
    listing_id    UUID  NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
    valid_from    DATE  NOT NULL,
    valid_until   DATE  NOT NULL,
    weekday_hours JSONB NOT NULL,
    CHECK (valid_until > valid_from)
);

CREATE INDEX idx_availability_listing ON listing_availability(listing_id);

-- ─── Медиа ────────────────────────────────────────────────────────────────────

CREATE TABLE listing_media (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    listing_id  UUID NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
    object_key  TEXT NOT NULL,
    media_type  TEXT NOT NULL CHECK (media_type IN ('photo', 'video')),
    sort_order  INT  NOT NULL,
    CONSTRAINT uq_media_sort_order UNIQUE (listing_id, media_type, sort_order)
);

CREATE INDEX idx_media_listing ON listing_media(listing_id);

-- ─── Атрибуты ─────────────────────────────────────────────────────────────────

CREATE TABLE listing_attributes (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    listing_id  UUID NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
    key         TEXT NOT NULL,
    value       TEXT NOT NULL
);

CREATE INDEX idx_attributes_listing ON listing_attributes(listing_id);

-- ─── Бронирования ─────────────────────────────────────────────────────────────

-- booking_range: [start_time, end_time) — целые часы UTC.
-- Конфликты проверяются с учётом buffer_hours:
--   [start, end + buffer) && requested_range
CREATE TABLE bookings (
    id            UUID          PRIMARY KEY DEFAULT gen_random_uuid(),
    listing_id    UUID          NOT NULL REFERENCES listings(id),
    renter_id     UUID          NOT NULL,
    quantity      INT           NOT NULL DEFAULT 1 CHECK (quantity > 0),
    booking_range TSTZRANGE     NOT NULL,
    status        TEXT          NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending', 'approved', 'rejected', 'active', 'completed', 'cancelled', 'no_show')),
    cancelled_by      TEXT          CHECK (cancelled_by IN ('owner', 'renter', 'system')),
    total_price       NUMERIC(12,2) NOT NULL,
    renter_is_premium BOOLEAN       NOT NULL DEFAULT false,
    created_at        TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_bookings_listing ON bookings(listing_id, status);
CREATE INDEX idx_bookings_renter  ON bookings(renter_id);
CREATE INDEX idx_bookings_range   ON bookings USING GIST(listing_id, booking_range)
    WHERE status IN ('pending', 'approved', 'active');

-- ─── Запросы на продление ────────────────────────────────────────────────────

CREATE TABLE booking_extensions (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id   UUID        NOT NULL REFERENCES bookings(id),
    new_end_time TIMESTAMPTZ NOT NULL,
    status       TEXT        NOT NULL DEFAULT 'pending'
                 CHECK (status IN ('pending', 'approved', 'rejected')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- не более одного pending-запроса на бронь одновременно
CREATE UNIQUE INDEX booking_extensions_one_pending ON booking_extensions(booking_id) WHERE status = 'pending';
CREATE INDEX idx_extensions_booking ON booking_extensions(booking_id);

-- ─── Отзывы ───────────────────────────────────────────────────────────────────

-- review_type: 'owner_to_renter' — владелец оценивает арендатора
--              'renter_to_listing' — арендатор оценивает объявление
CREATE TABLE reviews (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id  UUID NOT NULL REFERENCES bookings(id),
    listing_id  UUID NOT NULL REFERENCES listings(id),
    author_id   UUID NOT NULL,
    target_id   UUID,
    review_type       TEXT    NOT NULL CHECK (review_type IN ('owner_to_renter', 'renter_to_listing')),
    rating            INT     NOT NULL CHECK (rating BETWEEN 1 AND 5),
    comment           TEXT    NOT NULL DEFAULT '',
    author_is_premium BOOLEAN NOT NULL DEFAULT false,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (booking_id, review_type)
);

CREATE INDEX idx_reviews_listing ON reviews(listing_id);
CREATE INDEX idx_reviews_target  ON reviews(target_id);
