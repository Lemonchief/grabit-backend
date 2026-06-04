CREATE TABLE conversations (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    listing_id      UUID NOT NULL,
    listing_title   TEXT NOT NULL DEFAULT '',
    booking_id      UUID,
    renter_id       UUID NOT NULL,
    owner_id        UUID NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_message_at TIMESTAMPTZ,
    UNIQUE (listing_id, renter_id)
);

CREATE TABLE messages (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id UUID NOT NULL REFERENCES conversations(id),
    sender_id       UUID NOT NULL,
    message_type    SMALLINT NOT NULL DEFAULT 0, -- 0=text, 1=system
    event_type      VARCHAR(32),
    content         TEXT NOT NULL CHECK (char_length(content) BETWEEN 1 AND 4000),
    reference_id    UUID,
    sent_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    read_at         TIMESTAMPTZ,
    deleted_at      TIMESTAMPTZ,
    edited_at       TIMESTAMPTZ
);

CREATE INDEX ON messages(conversation_id, sent_at DESC);

CREATE TABLE conversation_settings (
    conversation_id UUID NOT NULL REFERENCES conversations(id),
    user_id         UUID NOT NULL,
    is_muted        BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (conversation_id, user_id)
);

CREATE TABLE user_blocks (
    blocker_id  UUID NOT NULL,
    blocked_id  UUID NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (blocker_id, blocked_id)
);

CREATE OR REPLACE FUNCTION notify_message_change() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('chat_' || NEW.conversation_id::text, NEW.id::text);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER messages_notify
AFTER INSERT OR UPDATE OF deleted_at, edited_at, read_at ON messages
FOR EACH ROW EXECUTE FUNCTION notify_message_change();