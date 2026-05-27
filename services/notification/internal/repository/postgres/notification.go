package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("not found")

// ─── Models ───────────────────────────────────────────────────────────────────

type Notification struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	EventType string
	Title     string
	Body      string
	Data      string // JSON string
	IsRead    bool
	ReadAt    *time.Time
	CreatedAt time.Time
}

type DeviceToken struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Token     string
	Platform  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type WebPushSubscription struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Endpoint  string
	P256DH    string
	Auth      string
	UserAgent *string
	CreatedAt time.Time
}

type NotificationPreferences struct {
	UserID             uuid.UUID
	EmailEnabled       bool
	MobilePushEnabled  bool
	BrowserPushEnabled bool
	InboxEnabled       bool
	UpdatedAt          time.Time
}

// ─── Repository ───────────────────────────────────────────────────────────────

type Repository struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// ── Notifications ─────────────────────────────────────────────────────────────

func (r *Repository) InsertNotification(ctx context.Context, n Notification) (*Notification, error) {
	const op = "postgres.Repository.InsertNotification"

	query := `
		INSERT INTO notifications (user_id, event_type, title, body, data)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, user_id, event_type, title, body, data, is_read, read_at, created_at
	`

	var out Notification
	err := r.db.QueryRow(ctx, query, n.UserID, n.EventType, n.Title, n.Body, n.Data).Scan(
		&out.ID, &out.UserID, &out.EventType, &out.Title, &out.Body,
		&out.Data, &out.IsRead, &out.ReadAt, &out.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return &out, nil
}

func (r *Repository) GetNotifications(ctx context.Context, userID uuid.UUID, onlyUnread bool, limit, offset int32) ([]*Notification, int64, error) {
	const op = "postgres.Repository.GetNotifications"

	whereExtra := ""
	if onlyUnread {
		whereExtra = " AND is_read = FALSE"
	}

	countQuery := `SELECT COUNT(*) FROM notifications WHERE user_id = $1` + whereExtra
	var total int64
	if err := r.db.QueryRow(ctx, countQuery, userID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("%s: count: %w", op, err)
	}

	query := `
		SELECT id, user_id, event_type, title, body, data, is_read, read_at, created_at
		FROM notifications
		WHERE user_id = $1` + whereExtra + `
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`

	rows, err := r.db.Query(ctx, query, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: query: %w", op, err)
	}
	defer rows.Close()

	var items []*Notification
	for rows.Next() {
		var n Notification
		if err = rows.Scan(
			&n.ID, &n.UserID, &n.EventType, &n.Title, &n.Body,
			&n.Data, &n.IsRead, &n.ReadAt, &n.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("%s: scan: %w", op, err)
		}
		items = append(items, &n)
	}
	return items, total, nil
}

func (r *Repository) MarkAsRead(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) error {
	const op = "postgres.Repository.MarkAsRead"

	_, err := r.db.Exec(ctx, `
		UPDATE notifications
		SET is_read = TRUE, read_at = NOW()
		WHERE user_id = $1 AND id = ANY($2) AND is_read = FALSE
	`, userID, ids)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (r *Repository) MarkAllAsRead(ctx context.Context, userID uuid.UUID) error {
	const op = "postgres.Repository.MarkAllAsRead"

	_, err := r.db.Exec(ctx, `
		UPDATE notifications SET is_read = TRUE, read_at = NOW()
		WHERE user_id = $1 AND is_read = FALSE
	`, userID)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (r *Repository) GetUnreadCount(ctx context.Context, userID uuid.UUID) (int64, error) {
	const op = "postgres.Repository.GetUnreadCount"

	var count int64
	err := r.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND is_read = FALSE`,
		userID,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return count, nil
}

// ── Device Tokens ─────────────────────────────────────────────────────────────

func (r *Repository) UpsertDeviceToken(ctx context.Context, userID uuid.UUID, token, platform string) error {
	const op = "postgres.Repository.UpsertDeviceToken"

	_, err := r.db.Exec(ctx, `
		INSERT INTO device_tokens (user_id, token, platform)
		VALUES ($1, $2, $3)
		ON CONFLICT (token) DO UPDATE
			SET user_id = EXCLUDED.user_id, platform = EXCLUDED.platform, updated_at = NOW()
	`, userID, token, platform)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (r *Repository) DeleteDeviceToken(ctx context.Context, userID uuid.UUID, token string) error {
	const op = "postgres.Repository.DeleteDeviceToken"

	_, err := r.db.Exec(ctx,
		`DELETE FROM device_tokens WHERE user_id = $1 AND token = $2`,
		userID, token,
	)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (r *Repository) DeleteDeviceTokenByToken(ctx context.Context, token string) error {
	const op = "postgres.Repository.DeleteDeviceTokenByToken"

	_, err := r.db.Exec(ctx, `DELETE FROM device_tokens WHERE token = $1`, token)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (r *Repository) GetDeviceTokensByUserID(ctx context.Context, userID uuid.UUID) ([]*DeviceToken, error) {
	const op = "postgres.Repository.GetDeviceTokensByUserID"

	rows, err := r.db.Query(ctx,
		`SELECT id, user_id, token, platform, created_at, updated_at FROM device_tokens WHERE user_id = $1`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	var tokens []*DeviceToken
	for rows.Next() {
		var t DeviceToken
		if err = rows.Scan(&t.ID, &t.UserID, &t.Token, &t.Platform, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, fmt.Errorf("%s: scan: %w", op, err)
		}
		tokens = append(tokens, &t)
	}
	return tokens, nil
}

// ── Web Push Subscriptions ────────────────────────────────────────────────────

func (r *Repository) InsertWebPushSubscription(ctx context.Context, userID uuid.UUID, endpoint, p256dh, auth string, userAgent *string) (*WebPushSubscription, error) {
	const op = "postgres.Repository.InsertWebPushSubscription"

	query := `
		INSERT INTO web_push_subscriptions (user_id, endpoint, p256dh, auth, user_agent)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (endpoint) DO UPDATE
			SET user_id = EXCLUDED.user_id, p256dh = EXCLUDED.p256dh,
			    auth = EXCLUDED.auth, user_agent = EXCLUDED.user_agent
		RETURNING id, user_id, endpoint, p256dh, auth, user_agent, created_at
	`

	var sub WebPushSubscription
	err := r.db.QueryRow(ctx, query, userID, endpoint, p256dh, auth, userAgent).Scan(
		&sub.ID, &sub.UserID, &sub.Endpoint, &sub.P256DH, &sub.Auth, &sub.UserAgent, &sub.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return &sub, nil
}

func (r *Repository) DeleteWebPushSubscription(ctx context.Context, userID uuid.UUID, subscriptionID uuid.UUID) error {
	const op = "postgres.Repository.DeleteWebPushSubscription"

	_, err := r.db.Exec(ctx,
		`DELETE FROM web_push_subscriptions WHERE user_id = $1 AND id = $2`,
		userID, subscriptionID,
	)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (r *Repository) DeleteWebPushSubscriptionByEndpoint(ctx context.Context, endpoint string) error {
	const op = "postgres.Repository.DeleteWebPushSubscriptionByEndpoint"

	_, err := r.db.Exec(ctx, `DELETE FROM web_push_subscriptions WHERE endpoint = $1`, endpoint)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (r *Repository) GetWebPushSubscriptionsByUserID(ctx context.Context, userID uuid.UUID) ([]*WebPushSubscription, error) {
	const op = "postgres.Repository.GetWebPushSubscriptionsByUserID"

	rows, err := r.db.Query(ctx,
		`SELECT id, user_id, endpoint, p256dh, auth, user_agent, created_at FROM web_push_subscriptions WHERE user_id = $1`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	var subs []*WebPushSubscription
	for rows.Next() {
		var s WebPushSubscription
		if err = rows.Scan(&s.ID, &s.UserID, &s.Endpoint, &s.P256DH, &s.Auth, &s.UserAgent, &s.CreatedAt); err != nil {
			return nil, fmt.Errorf("%s: scan: %w", op, err)
		}
		subs = append(subs, &s)
	}
	return subs, nil
}

// ── Preferences ───────────────────────────────────────────────────────────────

var defaultPreferences = NotificationPreferences{
	EmailEnabled:       true,
	MobilePushEnabled:  true,
	BrowserPushEnabled: true,
	InboxEnabled:       true,
}

func (r *Repository) GetPreferencesOrDefault(ctx context.Context, userID uuid.UUID) (*NotificationPreferences, error) {
	const op = "postgres.Repository.GetPreferencesOrDefault"

	var p NotificationPreferences
	err := r.db.QueryRow(ctx,
		`SELECT user_id, email_enabled, mobile_push_enabled, browser_push_enabled, inbox_enabled, updated_at
		 FROM notification_preferences WHERE user_id = $1`,
		userID,
	).Scan(&p.UserID, &p.EmailEnabled, &p.MobilePushEnabled, &p.BrowserPushEnabled, &p.InboxEnabled, &p.UpdatedAt)

	if errors.Is(err, pgx.ErrNoRows) {
		p = defaultPreferences
		p.UserID = userID
		p.UpdatedAt = time.Now()
		return &p, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return &p, nil
}

func (r *Repository) UpsertPreferences(ctx context.Context, userID uuid.UUID, emailEnabled, mobilePushEnabled, browserPushEnabled, inboxEnabled *bool) (*NotificationPreferences, error) {
	const op = "postgres.Repository.UpsertPreferences"

	query := `
		INSERT INTO notification_preferences (user_id, email_enabled, mobile_push_enabled, browser_push_enabled, inbox_enabled)
		VALUES ($1, TRUE, TRUE, TRUE, TRUE)
		ON CONFLICT (user_id) DO UPDATE SET
			email_enabled        = COALESCE($2, notification_preferences.email_enabled),
			mobile_push_enabled  = COALESCE($3, notification_preferences.mobile_push_enabled),
			browser_push_enabled = COALESCE($4, notification_preferences.browser_push_enabled),
			inbox_enabled        = COALESCE($5, notification_preferences.inbox_enabled),
			updated_at           = NOW()
		RETURNING user_id, email_enabled, mobile_push_enabled, browser_push_enabled, inbox_enabled, updated_at
	`

	var p NotificationPreferences
	err := r.db.QueryRow(ctx, query, userID, emailEnabled, mobilePushEnabled, browserPushEnabled, inboxEnabled).Scan(
		&p.UserID, &p.EmailEnabled, &p.MobilePushEnabled, &p.BrowserPushEnabled, &p.InboxEnabled, &p.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return &p, nil
}
