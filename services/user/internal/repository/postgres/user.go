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

type User struct {
	ID                    uuid.UUID
	KeycloakID            uuid.UUID
	Email                 string
	Username              *string
	FirstName             *string
	LastName              *string
	Gender                *string
	BirthDate             *time.Time
	Phone                 *string
	Language              string
	AvatarKey             *string
	AvgRatingAsOwner      float64
	ReviewCountAsOwner    int32
	AvgRatingAsRenter     float64
	ReviewCountAsRenter   int32
	SubscriptionTier      string
	SubscriptionExpiresAt *time.Time
	CreatedAt             time.Time
	UpdatedAt             time.Time
	DeletedAt             *time.Time
	BlockedAt             *time.Time
}

// IsProfileComplete — единый критерий завершённости профиля.
// Должен совпадать с критерием очистки в DeleteIncompleteOlderThan.
func (u *User) IsProfileComplete() bool {
	return u.Username != nil && u.FirstName != nil && u.LastName != nil && u.BirthDate != nil
}

// IsPremium — true если подписка активна и не истекла.
func (u *User) IsPremium() bool {
	return u.SubscriptionTier == "premium" &&
		u.SubscriptionExpiresAt != nil &&
		u.SubscriptionExpiresAt.After(time.Now())
}

var ErrNotFound = errors.New("user not found")
var ErrUsernameTaken = errors.New("username already taken")
var ErrDeleted = errors.New("user account is deleted")
var ErrBlocked = errors.New("user account is blocked")

type CompleteProfileParams struct {
	Username  string
	FirstName string
	LastName  string
	BirthDate time.Time
	Gender    *string
	Phone     *string
}

type UpdateProfileParams struct {
	FirstName *string
	LastName  *string
	Gender    *string
	BirthDate *time.Time
	Phone     *string
}

type UserRepository struct {
	db *pgxpool.Pool
}

func NewUserRepository(db *pgxpool.Pool) *UserRepository {
	return &UserRepository{db: db}
}

// Upsert создаёт или обновляет пользователя по keycloak_id.
// Email обновляется всегда — Keycloak является источником истины.
// Возвращает ErrDeleted если аккаунт мягко удалён.
func (r *UserRepository) Upsert(ctx context.Context, keycloakID uuid.UUID, email, language string) (*User, error) {
	const op = "postgres.UserRepository.Upsert"

	query := `
		INSERT INTO users (keycloak_id, email, language)
		VALUES ($1, $2, $3)
		ON CONFLICT (keycloak_id) DO UPDATE
			SET email = EXCLUDED.email, updated_at = NOW()
		RETURNING id, keycloak_id, email, username, first_name, last_name,
		          gender, birth_date, phone, language, avatar_key,
		          avg_rating_as_owner, review_count_as_owner,
		          avg_rating_as_renter, review_count_as_renter,
		          subscription_tier, subscription_expires_at,
		          created_at, updated_at, deleted_at, blocked_at
	`

	u, err := r.scanUser(ctx, op, r.db.QueryRow(ctx, query, keycloakID, email, language))
	if err != nil {
		return nil, err
	}
	if u.DeletedAt != nil {
		return nil, ErrDeleted
	}
	if u.BlockedAt != nil {
		return nil, ErrBlocked
	}
	return u, nil
}

// GetByKeycloakID ищет пользователя по keycloak_id. Возвращает ErrNotFound если не найден.
func (r *UserRepository) GetByKeycloakID(ctx context.Context, keycloakID uuid.UUID) (*User, error) {
	const op = "postgres.UserRepository.GetByKeycloakID"

	query := `
		SELECT id, keycloak_id, email, username, first_name, last_name,
		       gender, birth_date, phone, language, avatar_key,
		       avg_rating_as_owner, review_count_as_owner,
		       avg_rating_as_renter, review_count_as_renter,
		       subscription_tier, subscription_expires_at,
		       created_at, updated_at, deleted_at, blocked_at
		FROM users
		WHERE keycloak_id = $1 AND deleted_at IS NULL
	`

	return r.scanUser(ctx, op, r.db.QueryRow(ctx, query, keycloakID))
}

// GetByID ищет активного пользователя по internal UUID.
func (r *UserRepository) GetByID(ctx context.Context, id uuid.UUID) (*User, error) {
	const op = "postgres.UserRepository.GetByID"

	query := `
		SELECT id, keycloak_id, email, username, first_name, last_name,
		       gender, birth_date, phone, language, avatar_key,
		       avg_rating_as_owner, review_count_as_owner,
		       avg_rating_as_renter, review_count_as_renter,
		       subscription_tier, subscription_expires_at,
		       created_at, updated_at, deleted_at, blocked_at
		FROM users
		WHERE id = $1 AND deleted_at IS NULL
	`

	return r.scanUser(ctx, op, r.db.QueryRow(ctx, query, id))
}

// GetByUsername ищет активного пользователя по username.
func (r *UserRepository) GetByUsername(ctx context.Context, username string) (*User, error) {
	const op = "postgres.UserRepository.GetByUsername"

	query := `
		SELECT id, keycloak_id, email, username, first_name, last_name,
		       gender, birth_date, phone, language, avatar_key,
		       avg_rating_as_owner, review_count_as_owner,
		       avg_rating_as_renter, review_count_as_renter,
		       subscription_tier, subscription_expires_at,
		       created_at, updated_at, deleted_at, blocked_at
		FROM users
		WHERE username = $1 AND deleted_at IS NULL
	`

	return r.scanUser(ctx, op, r.db.QueryRow(ctx, query, username))
}

// IsUsernameTaken проверяет занятость username среди активных пользователей.
func (r *UserRepository) IsUsernameTaken(ctx context.Context, username string) (bool, error) {
	const op = "postgres.UserRepository.IsUsernameTaken"

	var exists bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM users WHERE username = $1 AND deleted_at IS NULL)`,
		username,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("%s: %w", op, err)
	}
	return exists, nil
}

// CompleteProfile заполняет профиль впервые и возвращает обновлённого пользователя.
func (r *UserRepository) CompleteProfile(ctx context.Context, keycloakID uuid.UUID, p CompleteProfileParams) (*User, error) {
	const op = "postgres.UserRepository.CompleteProfile"

	query := `
		UPDATE users
		SET username   = $1,
		    first_name = $2,
		    last_name  = $3,
		    birth_date = $4,
		    gender     = $5,
		    phone      = $6,
		    updated_at = NOW()
		WHERE keycloak_id = $7 AND deleted_at IS NULL
		RETURNING id, keycloak_id, email, username, first_name, last_name,
		          gender, birth_date, phone, language, avatar_key,
		          avg_rating_as_owner, review_count_as_owner,
		          avg_rating_as_renter, review_count_as_renter,
		          subscription_tier, subscription_expires_at,
		          created_at, updated_at, deleted_at, blocked_at
	`

	return r.scanUser(ctx, op, r.db.QueryRow(ctx, query,
		p.Username, p.FirstName, p.LastName, p.BirthDate,
		p.Gender, p.Phone, keycloakID,
	))
}

// UpdateProfile обновляет только переданные (не nil) поля профиля.
func (r *UserRepository) UpdateProfile(ctx context.Context, keycloakID uuid.UUID, p UpdateProfileParams) (*User, error) {
	const op = "postgres.UserRepository.UpdateProfile"

	query := `
		UPDATE users
		SET first_name = COALESCE($1, first_name),
		    last_name  = COALESCE($2, last_name),
		    gender     = COALESCE($3, gender),
		    birth_date = COALESCE($4, birth_date),
		    phone      = COALESCE($5, phone),
		    updated_at = NOW()
		WHERE keycloak_id = $6 AND deleted_at IS NULL
		RETURNING id, keycloak_id, email, username, first_name, last_name,
		          gender, birth_date, phone, language, avatar_key,
		          avg_rating_as_owner, review_count_as_owner,
		          avg_rating_as_renter, review_count_as_renter,
		          subscription_tier, subscription_expires_at,
		          created_at, updated_at, deleted_at, blocked_at
	`

	return r.scanUser(ctx, op, r.db.QueryRow(ctx, query,
		p.FirstName, p.LastName, p.Gender, p.BirthDate, p.Phone, keycloakID,
	))
}

// UpdateAvatarKey сохраняет objectKey аватара.
func (r *UserRepository) UpdateAvatarKey(ctx context.Context, keycloakID uuid.UUID, avatarKey string) (*User, error) {
	const op = "postgres.UserRepository.UpdateAvatarKey"

	query := `
		UPDATE users SET avatar_key = $1, updated_at = NOW()
		WHERE keycloak_id = $2 AND deleted_at IS NULL
		RETURNING id, keycloak_id, email, username, first_name, last_name,
		          gender, birth_date, phone, language, avatar_key,
		          avg_rating_as_owner, review_count_as_owner,
		          avg_rating_as_renter, review_count_as_renter,
		          subscription_tier, subscription_expires_at,
		          created_at, updated_at, deleted_at, blocked_at
	`

	return r.scanUser(ctx, op, r.db.QueryRow(ctx, query, avatarKey, keycloakID))
}

// RemoveAvatarKey обнуляет avatar_key.
func (r *UserRepository) RemoveAvatarKey(ctx context.Context, keycloakID uuid.UUID) error {
	const op = "postgres.UserRepository.RemoveAvatarKey"

	_, err := r.db.Exec(ctx,
		`UPDATE users SET avatar_key = NULL, updated_at = NOW() WHERE keycloak_id = $1 AND deleted_at IS NULL`,
		keycloakID,
	)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// SoftDelete выставляет deleted_at = NOW().
func (r *UserRepository) SoftDelete(ctx context.Context, keycloakID uuid.UUID) error {
	const op = "postgres.UserRepository.SoftDelete"

	tag, err := r.db.Exec(ctx,
		`UPDATE users SET deleted_at = NOW() WHERE keycloak_id = $1 AND deleted_at IS NULL`,
		keycloakID,
	)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	return nil
}

// UpdateRating пересчитывает рейтинг пользователя (вызывается из RabbitMQ consumer).
// role: "owner" | "renter"
func (r *UserRepository) UpdateRating(ctx context.Context, userID uuid.UUID, role string, newAvg float64, newCount int32) error {
	const op = "postgres.UserRepository.UpdateRating"

	var query string
	switch role {
	case "owner":
		query = `UPDATE users SET avg_rating_as_owner = $1, review_count_as_owner = $2, updated_at = NOW() WHERE id = $3`
	case "renter":
		query = `UPDATE users SET avg_rating_as_renter = $1, review_count_as_renter = $2, updated_at = NOW() WHERE id = $3`
	default:
		return fmt.Errorf("%s: unknown role %q", op, role)
	}

	_, err := r.db.Exec(ctx, query, newAvg, newCount, userID)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// DeleteIncompleteOlderThan удаляет пользователей с незавершённым профилем
// старше указанного количества дней. Возвращает количество удалённых строк.
func (r *UserRepository) DeleteIncompleteOlderThan(ctx context.Context, days int) (int64, error) {
	const op = "postgres.UserRepository.DeleteIncompleteOlderThan"

	tag, err := r.db.Exec(ctx, `
		DELETE FROM users
		WHERE (username IS NULL OR first_name IS NULL OR last_name IS NULL OR birth_date IS NULL)
		  AND deleted_at IS NULL
		  AND created_at < NOW() - ($1 || ' days')::INTERVAL
	`, days)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return tag.RowsAffected(), nil
}

// UpdateLanguage обновляет язык интерфейса пользователя.
func (r *UserRepository) UpdateLanguage(ctx context.Context, keycloakID uuid.UUID, language string) (*User, error) {
	const op = "postgres.UserRepository.UpdateLanguage"

	query := `
		UPDATE users SET language = $1, updated_at = NOW()
		WHERE keycloak_id = $2 AND deleted_at IS NULL
		RETURNING id, keycloak_id, email, username, first_name, last_name,
		          gender, birth_date, phone, language, avatar_key,
		          avg_rating_as_owner, review_count_as_owner,
		          avg_rating_as_renter, review_count_as_renter,
		          subscription_tier, subscription_expires_at,
		          created_at, updated_at, deleted_at, blocked_at
	`

	return r.scanUser(ctx, op, r.db.QueryRow(ctx, query, language, keycloakID))
}

// ActivateSubscription устанавливает premium-подписку до указанного времени.
func (r *UserRepository) ActivateSubscription(ctx context.Context, keycloakID uuid.UUID, expiresAt time.Time) error {
	const op = "postgres.UserRepository.ActivateSubscription"

	tag, err := r.db.Exec(ctx, `
		UPDATE users
		SET subscription_tier = 'premium', subscription_expires_at = $1, updated_at = NOW()
		WHERE keycloak_id = $2 AND deleted_at IS NULL
	`, expiresAt, keycloakID)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	return nil
}

// ResetExpiredSubscriptions сбрасывает истёкшие подписки в 'free'
// и возвращает internal UUID затронутых пользователей.
func (r *UserRepository) ResetExpiredSubscriptions(ctx context.Context) ([]uuid.UUID, error) {
	const op = "postgres.UserRepository.ResetExpiredSubscriptions"

	rows, err := r.db.Query(ctx, `
		UPDATE users
		SET subscription_tier = 'free', subscription_expires_at = NULL, updated_at = NOW()
		WHERE subscription_tier = 'premium'
		  AND subscription_expires_at <= NOW()
		  AND deleted_at IS NULL
		RETURNING id
	`)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("%s: scan: %w", op, err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ─── Admin methods ────────────────────────────────────────────────────────────

// ListUsers возвращает всех пользователей (включая удалённых и заблокированных) для admin-панели.
func (r *UserRepository) ListUsers(ctx context.Context, limit, offset int) ([]User, int64, error) {
	const op = "postgres.UserRepository.ListUsers"

	rows, err := r.db.Query(ctx, `
		SELECT id, keycloak_id, email, username, first_name, last_name,
		       gender, birth_date, phone, language, avatar_key,
		       avg_rating_as_owner, review_count_as_owner,
		       avg_rating_as_renter, review_count_as_renter,
		       subscription_tier, subscription_expires_at,
		       created_at, updated_at, deleted_at, blocked_at
		FROM users
		ORDER BY created_at DESC
		LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		var u User
		if err = rows.Scan(
			&u.ID, &u.KeycloakID, &u.Email,
			&u.Username, &u.FirstName, &u.LastName,
			&u.Gender, &u.BirthDate, &u.Phone, &u.Language, &u.AvatarKey,
			&u.AvgRatingAsOwner, &u.ReviewCountAsOwner,
			&u.AvgRatingAsRenter, &u.ReviewCountAsRenter,
			&u.SubscriptionTier, &u.SubscriptionExpiresAt,
			&u.CreatedAt, &u.UpdatedAt, &u.DeletedAt, &u.BlockedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("%s: scan: %w", op, err)
		}
		users = append(users, u)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("%s: rows: %w", op, err)
	}

	var total int64
	if err = r.db.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("%s: count: %w", op, err)
	}
	return users, total, nil
}

// BlockUser выставляет blocked_at = NOW() для пользователя по internal UUID.
func (r *UserRepository) BlockUser(ctx context.Context, id uuid.UUID) error {
	const op = "postgres.UserRepository.BlockUser"
	tag, err := r.db.Exec(ctx,
		`UPDATE users SET blocked_at = NOW(), updated_at = NOW() WHERE id = $1 AND deleted_at IS NULL`,
		id)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	return nil
}

// UnblockUser сбрасывает blocked_at = NULL для пользователя по internal UUID.
func (r *UserRepository) UnblockUser(ctx context.Context, id uuid.UUID) error {
	const op = "postgres.UserRepository.UnblockUser"
	tag, err := r.db.Exec(ctx,
		`UPDATE users SET blocked_at = NULL, updated_at = NOW() WHERE id = $1 AND deleted_at IS NULL`,
		id)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	return nil
}

// CountUsersCreatedAfter возвращает кол-во пользователей, зарегистрированных после указанного времени.
func (r *UserRepository) CountUsersCreatedAfter(ctx context.Context, t time.Time) (int64, error) {
	const op = "postgres.UserRepository.CountUsersCreatedAfter"
	var count int64
	err := r.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM users WHERE created_at >= $1 AND deleted_at IS NULL`, t,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return count, nil
}

// CountBlockedUsers возвращает кол-во активных (не удалённых) заблокированных пользователей.
func (r *UserRepository) CountBlockedUsers(ctx context.Context) (int64, error) {
	const op = "postgres.UserRepository.CountBlockedUsers"
	var count int64
	err := r.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM users WHERE blocked_at IS NOT NULL AND deleted_at IS NULL`,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return count, nil
}

// CountDeletedUsers возвращает кол-во мягко удалённых пользователей.
func (r *UserRepository) CountDeletedUsers(ctx context.Context) (int64, error) {
	const op = "postgres.UserRepository.CountDeletedUsers"
	var count int64
	err := r.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM users WHERE deleted_at IS NOT NULL`,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return count, nil
}

// AdminSetPremium устанавливает подписку по internal UUID.
// tier: "premium"|"free", expiresAt: nil для "free".
func (r *UserRepository) AdminSetPremium(ctx context.Context, id uuid.UUID, tier string, expiresAt *time.Time) error {
	const op = "postgres.UserRepository.AdminSetPremium"

	tag, err := r.db.Exec(ctx,
		`UPDATE users SET subscription_tier=$2, subscription_expires_at=$3, updated_at=NOW()
		 WHERE id=$1 AND deleted_at IS NULL`,
		id, tier, expiresAt)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	return nil
}

// GetPhone возвращает номер телефона пользователя по internal UUID.
func (r *UserRepository) GetPhone(ctx context.Context, id uuid.UUID) (string, error) {
	const op = "postgres.UserRepository.GetPhone"

	var phone *string
	err := r.db.QueryRow(ctx,
		`SELECT phone FROM users WHERE id = $1 AND deleted_at IS NULL`, id,
	).Scan(&phone)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", op, err)
	}
	if phone == nil {
		return "", nil
	}
	return *phone, nil
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func (r *UserRepository) scanUser(ctx context.Context, op string, row pgx.Row) (*User, error) {
	var u User
	err := row.Scan(
		&u.ID, &u.KeycloakID, &u.Email,
		&u.Username, &u.FirstName, &u.LastName,
		&u.Gender, &u.BirthDate, &u.Phone, &u.Language, &u.AvatarKey,
		&u.AvgRatingAsOwner, &u.ReviewCountAsOwner,
		&u.AvgRatingAsRenter, &u.ReviewCountAsRenter,
		&u.SubscriptionTier, &u.SubscriptionExpiresAt,
		&u.CreatedAt, &u.UpdatedAt, &u.DeletedAt, &u.BlockedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: scan: %w", op, err)
	}
	return &u, nil
}
