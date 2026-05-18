DROP TABLE IF EXISTS reviews;
DROP TABLE IF EXISTS bookings;
DROP TABLE IF EXISTS listing_attributes;
DROP TABLE IF EXISTS listing_media;
DROP TABLE IF EXISTS listing_availability;
DROP TRIGGER IF EXISTS trg_listings_search_vector ON listings;
DROP FUNCTION IF EXISTS listings_search_vector_update;
DROP TABLE IF EXISTS listings;
DROP TABLE IF EXISTS categories;
