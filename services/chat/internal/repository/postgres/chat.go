package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ── Conversations ─────────────────────────────────────────────────────────────

func (r *Repository) GetOrCreateConversation(ctx context.Context, listingID, ownerID, renterID uuid.UUID, listingTitle string) (*Conversation, error) {
	const q = `
		INSERT INTO conversations (listing_id, listing_title, renter_id, owner_id)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (listing_id, renter_id) DO UPDATE
		    SET listing_title = EXCLUDED.listing_title
		RETURNING id, listing_id, listing_title, booking_id, renter_id, owner_id, created_at, last_message_at`

	row := r.pool.QueryRow(ctx, q, listingID, listingTitle, renterID, ownerID)
	return scanConversation(row)
}

func (r *Repository) AttachBooking(ctx context.Context, listingID, renterID, ownerID uuid.UUID, listingTitle string, bookingID uuid.UUID) (*Conversation, error) {
	const q = `
		INSERT INTO conversations (listing_id, listing_title, renter_id, owner_id, booking_id)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (listing_id, renter_id) DO UPDATE
		    SET booking_id = EXCLUDED.booking_id,
		        listing_title = EXCLUDED.listing_title
		RETURNING id, listing_id, listing_title, booking_id, renter_id, owner_id, created_at, last_message_at`

	row := r.pool.QueryRow(ctx, q, listingID, listingTitle, renterID, ownerID, bookingID)
	return scanConversation(row)
}

func (r *Repository) GetConversation(ctx context.Context, conversationID uuid.UUID) (*Conversation, error) {
	const q = `
		SELECT id, listing_id, listing_title, booking_id, renter_id, owner_id, created_at, last_message_at
		FROM conversations WHERE id = $1`

	row := r.pool.QueryRow(ctx, q, conversationID)
	return scanConversation(row)
}

func (r *Repository) GetConversationByParticipants(ctx context.Context, listingID, renterID uuid.UUID) (*Conversation, error) {
	const q = `
		SELECT id, listing_id, listing_title, booking_id, renter_id, owner_id, created_at, last_message_at
		FROM conversations WHERE listing_id = $1 AND renter_id = $2`

	row := r.pool.QueryRow(ctx, q, listingID, renterID)
	return scanConversation(row)
}

// GetConversations возвращает диалоги пользователя с агрегированными полями.
func (r *Repository) GetConversations(ctx context.Context, callerID uuid.UUID, listingID *uuid.UUID, limit, offset int) ([]*Conversation, error) {
	args := []any{callerID, callerID, limit, offset}
	listingFilter := ""
	if listingID != nil {
		listingFilter = " AND c.listing_id = $5"
		args = append(args, *listingID)
	}

	q := fmt.Sprintf(`
		SELECT
		    c.id, c.listing_id, c.listing_title, c.booking_id, c.renter_id, c.owner_id,
		    c.created_at, c.last_message_at,
		    COALESCE(unread.cnt, 0) AS unread_count,
		    COALESCE(cs.is_muted, false) AS is_muted,
		    (bme.blocked_id IS NOT NULL)   AS blocked_by_me,
		    (bthem.blocked_id IS NOT NULL) AS blocked_by_them,
		    lm.id, lm.sender_id, lm.message_type, lm.event_type, lm.content, lm.reference_id,
		    lm.sent_at, lm.read_at, lm.edited_at, lm.deleted_at
		FROM conversations c
		LEFT JOIN LATERAL (
		    SELECT COUNT(*)::bigint AS cnt
		    FROM messages m
		    WHERE m.conversation_id = c.id
		      AND m.message_type = 0
		      AND m.read_at IS NULL
		      AND m.sender_id != $1
		      AND m.deleted_at IS NULL
		) unread ON true
		LEFT JOIN conversation_settings cs
		    ON cs.conversation_id = c.id AND cs.user_id = $1
		LEFT JOIN user_blocks bme
		    ON bme.blocker_id = $1
		    AND bme.blocked_id = CASE WHEN c.renter_id = $1 THEN c.owner_id ELSE c.renter_id END
		LEFT JOIN user_blocks bthem
		    ON bthem.blocked_id = $1
		    AND bthem.blocker_id = CASE WHEN c.renter_id = $1 THEN c.owner_id ELSE c.renter_id END
		LEFT JOIN LATERAL (
		    SELECT id, sender_id, message_type, event_type, content, reference_id,
		           sent_at, read_at, edited_at, deleted_at
		    FROM messages WHERE conversation_id = c.id ORDER BY sent_at DESC LIMIT 1
		) lm ON true
		WHERE (c.renter_id = $2 OR c.owner_id = $2)%s
		ORDER BY c.last_message_at DESC NULLS LAST
		LIMIT $3 OFFSET $4`, listingFilter)

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("GetConversations: %w", err)
	}
	defer rows.Close()

	var result []*Conversation
	for rows.Next() {
		c := &Conversation{}
		var bookingID *uuid.UUID
		var lastMessageAt *time.Time
		var lmID, lmSenderID *uuid.UUID
		var lmType *int16
		var lmEventType, lmContent *string
		var lmRefID *uuid.UUID
		var lmSentAt *time.Time
		var lmReadAt, lmEditedAt, lmDeletedAt *time.Time

		err = rows.Scan(
			&c.ID, &c.ListingID, &c.ListingTitle, &bookingID,
			&c.RenterID, &c.OwnerID, &c.CreatedAt, &lastMessageAt,
			&c.UnreadCount, &c.IsMuted, &c.BlockedByMe, &c.BlockedByThem,
			&lmID, &lmSenderID, &lmType, &lmEventType, &lmContent, &lmRefID,
			&lmSentAt, &lmReadAt, &lmEditedAt, &lmDeletedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("GetConversations scan: %w", err)
		}
		c.BookingID = bookingID
		c.LastMessageAt = lastMessageAt
		if lmID != nil {
			c.LastMessage = &Message{
				ID:             *lmID,
				ConversationID: c.ID,
				SenderID:       *lmSenderID,
				MessageType:    *lmType,
				SentAt:         *lmSentAt,
				ReadAt:         lmReadAt,
				EditedAt:       lmEditedAt,
				DeletedAt:      lmDeletedAt,
			}
			if lmEventType != nil {
				c.LastMessage.EventType = *lmEventType
			}
			if lmContent != nil {
				c.LastMessage.Content = *lmContent
			}
			if lmRefID != nil {
				c.LastMessage.ReferenceID = lmRefID
			}
			c.LastMessage.IsDeleted = lmDeletedAt != nil
			c.LastMessage.IsEdited = lmEditedAt != nil
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

func (r *Repository) GetUnreadCount(ctx context.Context, callerID uuid.UUID) (int64, error) {
	const q = `
		SELECT COUNT(*)
		FROM messages m
		JOIN conversations c ON c.id = m.conversation_id
		WHERE (c.renter_id = $1 OR c.owner_id = $1)
		  AND m.sender_id != $1
		  AND m.message_type = 0
		  AND m.read_at IS NULL
		  AND m.deleted_at IS NULL`

	var count int64
	if err := r.pool.QueryRow(ctx, q, callerID).Scan(&count); err != nil {
		return 0, fmt.Errorf("GetUnreadCount: %w", err)
	}
	return count, nil
}

// EnrichConversationBlockMute заполняет is_muted, blocked_by_me, blocked_by_them для одного диалога.
func (r *Repository) EnrichConversationBlockMute(ctx context.Context, c *Conversation, callerID uuid.UUID) error {
	other := otherParticipant(c, callerID)
	const q = `
		SELECT
		    COALESCE((SELECT is_muted FROM conversation_settings WHERE conversation_id=$1 AND user_id=$2), false),
		    EXISTS(SELECT 1 FROM user_blocks WHERE blocker_id=$2 AND blocked_id=$3),
		    EXISTS(SELECT 1 FROM user_blocks WHERE blocker_id=$3 AND blocked_id=$2)`
	return r.pool.QueryRow(ctx, q, c.ID, callerID, other).Scan(&c.IsMuted, &c.BlockedByMe, &c.BlockedByThem)
}

// ── Messages ──────────────────────────────────────────────────────────────────

func (r *Repository) GetMessage(ctx context.Context, messageID uuid.UUID) (*Message, error) {
	const q = `
		SELECT id, conversation_id, sender_id, message_type, COALESCE(event_type,''), content,
		       reference_id, sent_at, read_at, edited_at, deleted_at
		FROM messages WHERE id = $1`

	row := r.pool.QueryRow(ctx, q, messageID)
	return scanMessage(row)
}

func (r *Repository) GetMessages(ctx context.Context, conversationID uuid.UUID, limit int, beforeID, afterID *uuid.UUID) ([]*Message, error) {
	var q string
	var args []any

	base := `
		SELECT id, conversation_id, sender_id, message_type, COALESCE(event_type,''), content,
		       reference_id, sent_at, read_at, edited_at, deleted_at
		FROM messages WHERE conversation_id = $1`

	if beforeID != nil {
		q = base + ` AND sent_at < (SELECT sent_at FROM messages WHERE id = $2)
			ORDER BY sent_at DESC LIMIT $3`
		args = []any{conversationID, *beforeID, limit}
	} else if afterID != nil {
		q = base + ` AND sent_at > (SELECT sent_at FROM messages WHERE id = $2)
			ORDER BY sent_at DESC LIMIT $3`
		args = []any{conversationID, *afterID, limit}
	} else {
		q = base + ` ORDER BY sent_at DESC LIMIT $2`
		args = []any{conversationID, limit}
	}

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("GetMessages: %w", err)
	}
	defer rows.Close()

	var result []*Message
	for rows.Next() {
		m, err := scanMessageRow(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

func (r *Repository) InsertMessage(ctx context.Context, m *Message) (*Message, error) {
	const q = `
		INSERT INTO messages (conversation_id, sender_id, message_type, event_type, content, reference_id)
		VALUES ($1, $2, $3, NULLIF($4,''), $5, $6)
		RETURNING id, conversation_id, sender_id, message_type, COALESCE(event_type,''), content,
		          reference_id, sent_at, read_at, edited_at, deleted_at`

	row := r.pool.QueryRow(ctx, q,
		m.ConversationID, m.SenderID, m.MessageType, m.EventType, m.Content, m.ReferenceID)
	inserted, err := scanMessage(row)
	if err != nil {
		return nil, fmt.Errorf("InsertMessage: %w", err)
	}

	// Обновляем last_message_at в диалоге.
	_, _ = r.pool.Exec(ctx,
		`UPDATE conversations SET last_message_at = $1 WHERE id = $2`,
		inserted.SentAt, inserted.ConversationID)

	return inserted, nil
}

func (r *Repository) SoftDeleteMessage(ctx context.Context, messageID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE messages SET deleted_at = NOW() WHERE id = $1 AND deleted_at IS NULL`,
		messageID)
	if err != nil {
		return fmt.Errorf("SoftDeleteMessage: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("message not found or already deleted")
	}
	return nil
}

func (r *Repository) EditMessage(ctx context.Context, messageID uuid.UUID, content string) (*Message, error) {
	const q = `
		UPDATE messages SET content = $1, edited_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL
		RETURNING id, conversation_id, sender_id, message_type, COALESCE(event_type,''), content,
		          reference_id, sent_at, read_at, edited_at, deleted_at`

	row := r.pool.QueryRow(ctx, q, content, messageID)
	m, err := scanMessage(row)
	if err != nil {
		return nil, fmt.Errorf("EditMessage: %w", err)
	}
	return m, nil
}

// MarkRead помечает как прочитанные все TEXT-сообщения до lastMessageID включительно.
// Возвращает новый счётчик непрочитанных для callerID в этом диалоге.
func (r *Repository) MarkRead(ctx context.Context, conversationID, callerID uuid.UUID, lastMessageID uuid.UUID) (int64, error) {
	const updateQ = `
		UPDATE messages SET read_at = NOW()
		WHERE conversation_id = $1
		  AND sender_id != $2
		  AND message_type = 0
		  AND read_at IS NULL
		  AND deleted_at IS NULL
		  AND sent_at <= (SELECT sent_at FROM messages WHERE id = $3)`

	if _, err := r.pool.Exec(ctx, updateQ, conversationID, callerID, lastMessageID); err != nil {
		return 0, fmt.Errorf("MarkRead update: %w", err)
	}

	const countQ = `
		SELECT COUNT(*) FROM messages
		WHERE conversation_id = $1
		  AND sender_id != $2
		  AND message_type = 0
		  AND read_at IS NULL
		  AND deleted_at IS NULL`

	var count int64
	if err := r.pool.QueryRow(ctx, countQ, conversationID, callerID).Scan(&count); err != nil {
		return 0, fmt.Errorf("MarkRead count: %w", err)
	}
	return count, nil
}

func (r *Repository) CountRecentMessages(ctx context.Context, conversationID, senderID uuid.UUID, window time.Duration) (int, error) {
	const q = `
		SELECT COUNT(*) FROM messages
		WHERE conversation_id = $1 AND sender_id = $2 AND sent_at > NOW() - $3::interval`

	var count int
	err := r.pool.QueryRow(ctx, q, conversationID, senderID, window.String()).Scan(&count)
	return count, err
}

// ── Block / Mute ──────────────────────────────────────────────────────────────

func (r *Repository) BlockUser(ctx context.Context, blockerID, blockedID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO user_blocks (blocker_id, blocked_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		blockerID, blockedID)
	return err
}

func (r *Repository) UnblockUser(ctx context.Context, blockerID, blockedID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`DELETE FROM user_blocks WHERE blocker_id = $1 AND blocked_id = $2`,
		blockerID, blockedID)
	return err
}

func (r *Repository) GetBlockedUsers(ctx context.Context, blockerID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT blocked_id FROM user_blocks WHERE blocker_id = $1`,
		blockerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *Repository) IsBlocked(ctx context.Context, blockerID, blockedID uuid.UUID) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM user_blocks WHERE blocker_id = $1 AND blocked_id = $2)`,
		blockerID, blockedID).Scan(&exists)
	return exists, err
}

func (r *Repository) UpsertMute(ctx context.Context, conversationID, userID uuid.UUID, muted bool) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO conversation_settings (conversation_id, user_id, is_muted)
		VALUES ($1, $2, $3)
		ON CONFLICT (conversation_id, user_id) DO UPDATE SET is_muted = EXCLUDED.is_muted`,
		conversationID, userID, muted)
	return err
}

func (r *Repository) IsMuted(ctx context.Context, conversationID, userID uuid.UUID) (bool, error) {
	var muted bool
	err := r.pool.QueryRow(ctx,
		`SELECT COALESCE((SELECT is_muted FROM conversation_settings WHERE conversation_id=$1 AND user_id=$2), false)`,
		conversationID, userID).Scan(&muted)
	return muted, err
}

// ── LISTEN/NOTIFY ─────────────────────────────────────────────────────────────

// ListenConversation открывает отдельный pgx.Conn (вне пула) и LISTEN на канал диалога.
// Возвращает канал message IDs и функцию для закрытия соединения.
func (r *Repository) ListenConversation(ctx context.Context, conversationID uuid.UUID) (<-chan string, func(), error) {
	conn, err := pgx.Connect(ctx, r.dsn)
	if err != nil {
		return nil, nil, fmt.Errorf("pgx.Connect: %w", err)
	}

	channel := "chat_" + conversationID.String()
	if _, err = conn.Exec(ctx, "LISTEN "+channel); err != nil {
		conn.Close(ctx)
		return nil, nil, fmt.Errorf("LISTEN: %w", err)
	}

	ch := make(chan string, 16)
	listenerCtx, cancel := context.WithCancel(ctx)

	go func() {
		defer conn.Close(context.Background())
		defer close(ch)
		for {
			notif, err := conn.WaitForNotification(listenerCtx)
			if err != nil {
				return
			}
			select {
			case ch <- notif.Payload:
			case <-listenerCtx.Done():
				return
			}
		}
	}()

	return ch, cancel, nil
}

// ── Scan helpers ──────────────────────────────────────────────────────────────

type scanner interface {
	Scan(dest ...any) error
}

func scanConversation(row scanner) (*Conversation, error) {
	c := &Conversation{}
	var bookingID *uuid.UUID
	var lastMessageAt *time.Time
	err := row.Scan(
		&c.ID, &c.ListingID, &c.ListingTitle, &bookingID,
		&c.RenterID, &c.OwnerID, &c.CreatedAt, &lastMessageAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.BookingID = bookingID
	c.LastMessageAt = lastMessageAt
	return c, nil
}

func scanMessage(row scanner) (*Message, error) {
	m := &Message{}
	err := row.Scan(
		&m.ID, &m.ConversationID, &m.SenderID, &m.MessageType, &m.EventType, &m.Content,
		&m.ReferenceID, &m.SentAt, &m.ReadAt, &m.EditedAt, &m.DeletedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m.IsDeleted = m.DeletedAt != nil
	m.IsEdited = m.EditedAt != nil
	return m, nil
}

func scanMessageRow(rows pgx.Rows) (*Message, error) {
	m := &Message{}
	err := rows.Scan(
		&m.ID, &m.ConversationID, &m.SenderID, &m.MessageType, &m.EventType, &m.Content,
		&m.ReferenceID, &m.SentAt, &m.ReadAt, &m.EditedAt, &m.DeletedAt,
	)
	if err != nil {
		return nil, err
	}
	m.IsDeleted = m.DeletedAt != nil
	m.IsEdited = m.EditedAt != nil
	return m, nil
}
