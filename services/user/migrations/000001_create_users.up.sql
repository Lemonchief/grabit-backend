CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE users (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    keycloak_id     UUID        NOT NULL UNIQUE,
    email           TEXT        NOT NULL,
    username        TEXT        UNIQUE,
    first_name      TEXT,
    last_name       TEXT,
    gender          TEXT        CHECK (gender IN ('male', 'female', 'other')),
    birth_date      DATE,
    phone           TEXT,
    language        TEXT NOT NULL DEFAULT 'ru' CHECK (language IN ('en', 'ru')),
    avatar_key      TEXT,
    -- profile_complete вычисляется в сервисном слое:
    --   username IS NOT NULL AND first_name IS NOT NULL AND last_name IS NOT NULL AND birth_date IS NOT NULL
    avg_rating_as_owner    NUMERIC(3,2) NOT NULL DEFAULT 0,
    review_count_as_owner  INT          NOT NULL DEFAULT 0,
    avg_rating_as_renter   NUMERIC(3,2) NOT NULL DEFAULT 0,
    review_count_as_renter INT          NOT NULL DEFAULT 0,
    subscription_tier       TEXT        NOT NULL DEFAULT 'free'
                            CHECK (subscription_tier IN ('free', 'premium')),
    subscription_expires_at TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at      TIMESTAMPTZ,
    blocked_at      TIMESTAMPTZ
);

-- Для поиска публичных профилей по username
CREATE UNIQUE INDEX idx_users_username ON users (username)
    WHERE deleted_at IS NULL;

-- Для lookup из BFF после SSO (keycloak_id → user)
CREATE INDEX idx_users_keycloak_id ON users (keycloak_id);

-- Для фоновой очистки незавершённых регистраций
CREATE INDEX idx_users_incomplete ON users (created_at)
    WHERE (username IS NULL OR first_name IS NULL OR last_name IS NULL OR birth_date IS NULL)
      AND deleted_at IS NULL;
