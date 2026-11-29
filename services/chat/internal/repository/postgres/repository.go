package postgres

import (
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SystemSenderID — зарезервированный UUID для системных сообщений.
// UUID v4 всегда имеет '4' в третьей группе, поэтому коллизия невозможна.
var SystemSenderID = uuid.MustParse("00000000-0000-0000-0000-000000000000")

type Conversation struct {
	ID            uuid.UUID
	ListingID     uuid.UUID
	ListingTitle  string
	BookingID     *uuid.UUID
	RenterID      uuid.UUID
	OwnerID       uuid.UUID
	UnreadCount   int64
	LastMessage   *Message
	IsMuted       bool
	BlockedByMe   bool
	BlockedByThem bool
	CreatedAt     time.Time
	LastMessageAt *time.Time
}

type Message struct {
	ID             uuid.UUID
	ConversationID uuid.UUID
	SenderID       uuid.UUID
	MessageType    int16
	EventType      string
	Content        string
	ReferenceID    *uuid.UUID
	IsDeleted      bool
	IsEdited       bool
	SentAt         time.Time
	ReadAt         *time.Time
	EditedAt       *time.Time
	DeletedAt      *time.Time
}

type Repository struct {
	pool *pgxpool.Pool
	dsn  string
}

func New(pool *pgxpool.Pool, dsn string) *Repository {
	return &Repository{pool: pool, dsn: dsn}
}

func (r *Repository) DSN() string { return r.dsn }

func otherParticipant(c *Conversation, callerID uuid.UUID) uuid.UUID {
	if c.RenterID == callerID {
		return c.OwnerID
	}
	return c.RenterID
}
