package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/GrabIt-org/grabit-backend/services/user/internal/client/rabbitmq"
	"github.com/GrabIt-org/grabit-backend/services/user/internal/repository/postgres"
	"github.com/google/uuid"
)

// ─── Interfaces ───────────────────────────────────────────────────────────────

type UserRepository interface {
	Upsert(ctx context.Context, keycloakID uuid.UUID, email, language string) (*postgres.User, error)
	UpdateLanguage(ctx context.Context, keycloakID uuid.UUID, language string) (*postgres.User, error)
	GetByKeycloakID(ctx context.Context, keycloakID uuid.UUID) (*postgres.User, error)
	GetByID(ctx context.Context, id uuid.UUID) (*postgres.User, error)
	GetByUsername(ctx context.Context, username string) (*postgres.User, error)
	IsUsernameTaken(ctx context.Context, username string) (bool, error)
	CompleteProfile(ctx context.Context, keycloakID uuid.UUID, p postgres.CompleteProfileParams) (*postgres.User, error)
	UpdateProfile(ctx context.Context, keycloakID uuid.UUID, p postgres.UpdateProfileParams) (*postgres.User, error)
	UpdateAvatarKey(ctx context.Context, keycloakID uuid.UUID, avatarKey string) (*postgres.User, error)
	RemoveAvatarKey(ctx context.Context, keycloakID uuid.UUID) error
	SoftDelete(ctx context.Context, keycloakID uuid.UUID) error
	UpdateRating(ctx context.Context, userID uuid.UUID, role string, newAvg float64, newCount int32) error
	DeleteIncompleteOlderThan(ctx context.Context, days int) (int64, error)
	ActivateSubscription(ctx context.Context, keycloakID uuid.UUID, expiresAt time.Time) error
	ResetExpiredSubscriptions(ctx context.Context) ([]uuid.UUID, error)
	// Admin methods
	ListUsers(ctx context.Context, limit, offset int) ([]postgres.User, int64, error)
	BlockUser(ctx context.Context, id uuid.UUID) error
	UnblockUser(ctx context.Context, id uuid.UUID) error
	CountUsersCreatedAfter(ctx context.Context, t time.Time) (int64, error)
	CountBlockedUsers(ctx context.Context) (int64, error)
	CountDeletedUsers(ctx context.Context) (int64, error)
	AdminSetPremium(ctx context.Context, id uuid.UUID, tier string, expiresAt *time.Time) error
	GetPhone(ctx context.Context, id uuid.UUID) (string, error)
}

type AvatarStorage interface {
	UploadAvatar(ctx context.Context, userID uuid.UUID, data []byte) (string, error)
	DeleteAvatar(ctx context.Context, userID uuid.UUID) error
	URL(objectKey string) string
}

type SubscriptionPublisher interface {
	PublishSubscriptionChanged(ctx context.Context, event rabbitmq.SubscriptionChangedEvent) error
}

// ─── Service ──────────────────────────────────────────────────────────────────

type UserService struct {
	log       *slog.Logger
	repo      UserRepository
	storage   AvatarStorage
	publisher SubscriptionPublisher
}

func NewUserService(log *slog.Logger, repo UserRepository, storage AvatarStorage, publisher SubscriptionPublisher) *UserService {
	return &UserService{log: log, repo: repo, storage: storage, publisher: publisher}
}

// CreateUser выполняет upsert по keycloak_id и возвращает внутренний ID и флаг завершённости профиля.
func (s *UserService) CreateUser(ctx context.Context, keycloakID uuid.UUID, email, language string) (userID string, profileComplete bool, err error) {
	const op = "service.UserService.CreateUser"

	user, err := s.repo.Upsert(ctx, keycloakID, email, language)
	if err != nil {
		s.log.Error("upsert failed", "op", op, "keycloak_id", keycloakID, "error", err)
		return "", false, fmt.Errorf("%s: %w", op, err)
	}

	s.log.Info("user upserted", "user_id", user.ID, "keycloak_id", keycloakID, "profile_complete", user.IsProfileComplete())
	return user.ID.String(), user.IsProfileComplete(), nil
}

// UpdateLanguage обновляет язык интерфейса пользователя.
func (s *UserService) UpdateLanguage(ctx context.Context, keycloakID uuid.UUID, language string) (*postgres.User, error) {
	const op = "service.UserService.UpdateLanguage"

	user, err := s.repo.UpdateLanguage(ctx, keycloakID, language)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	s.resolveAvatarURL(user)
	return user, nil
}

// CompleteProfile заполняет профиль впервые.
func (s *UserService) CompleteProfile(ctx context.Context, keycloakID uuid.UUID, p postgres.CompleteProfileParams) (*postgres.User, error) {
	const op = "service.UserService.CompleteProfile"

	taken, err := s.repo.IsUsernameTaken(ctx, p.Username)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	if taken {
		return nil, fmt.Errorf("%s: %w", op, postgres.ErrUsernameTaken)
	}

	user, err := s.repo.CompleteProfile(ctx, keycloakID, p)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	s.log.Info("profile completed", "user_id", user.ID, "username", p.Username)
	s.resolveAvatarURL(user)
	return user, nil
}

// UpdateProfile обновляет изменяемые поля профиля.
func (s *UserService) UpdateProfile(ctx context.Context, keycloakID uuid.UUID, p postgres.UpdateProfileParams) (*postgres.User, error) {
	const op = "service.UserService.UpdateProfile"

	user, err := s.repo.UpdateProfile(ctx, keycloakID, p)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	s.resolveAvatarURL(user)
	return user, nil
}

// GetMe возвращает полный профиль пользователя по keycloak_id.
func (s *UserService) GetMe(ctx context.Context, keycloakID uuid.UUID) (*postgres.User, error) {
	const op = "service.UserService.GetMe"

	user, err := s.repo.GetByKeycloakID(ctx, keycloakID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	s.resolveAvatarURL(user)
	return user, nil
}

// GetUserProfile возвращает публичный профиль по username.
func (s *UserService) GetUserProfile(ctx context.Context, username string) (*postgres.User, error) {
	const op = "service.UserService.GetUserProfile"

	user, err := s.repo.GetByUsername(ctx, username)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	s.resolveAvatarURL(user)
	return user, nil
}

// GetUserProfileByID возвращает профиль пользователя по internal UUID.
func (s *UserService) GetUserProfileByID(ctx context.Context, id uuid.UUID) (*postgres.User, error) {
	const op = "service.UserService.GetUserProfileByID"

	user, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	s.resolveAvatarURL(user)
	return user, nil
}

// UploadAvatar загружает аватар в MinIO и сохраняет objectKey в БД.
func (s *UserService) UploadAvatar(ctx context.Context, keycloakID uuid.UUID, data []byte) (*postgres.User, error) {
	const op = "service.UserService.UploadAvatar"

	existing, err := s.repo.GetByKeycloakID(ctx, keycloakID)
	if err != nil {
		return nil, fmt.Errorf("%s: get user: %w", op, err)
	}

	objectKey, err := s.storage.UploadAvatar(ctx, existing.ID, data)
	if err != nil {
		return nil, fmt.Errorf("%s: upload: %w", op, err)
	}

	user, err := s.repo.UpdateAvatarKey(ctx, keycloakID, objectKey)
	if err != nil {
		return nil, fmt.Errorf("%s: update key: %w", op, err)
	}

	s.log.Info("avatar uploaded", "user_id", existing.ID, "object_key", objectKey)
	s.resolveAvatarURL(user)
	return user, nil
}

// resolveAvatarURL заменяет AvatarKey на полный публичный URL.
func (s *UserService) resolveAvatarURL(u *postgres.User) {
	if u.AvatarKey != nil {
		url := s.storage.URL(*u.AvatarKey)
		u.AvatarKey = &url
	}
}

// RemoveAvatar удаляет аватар из MinIO и обнуляет URL в БД.
func (s *UserService) RemoveAvatar(ctx context.Context, keycloakID uuid.UUID) error {
	const op = "service.UserService.RemoveAvatar"

	existing, err := s.repo.GetByKeycloakID(ctx, keycloakID)
	if err != nil {
		return fmt.Errorf("%s: get user: %w", op, err)
	}

	if err = s.storage.DeleteAvatar(ctx, existing.ID); err != nil {
		return fmt.Errorf("%s: delete from minio: %w", op, err)
	}

	if err = s.repo.RemoveAvatarKey(ctx, keycloakID); err != nil {
		return fmt.Errorf("%s: update db: %w", op, err)
	}
	return nil
}

// DeleteUser выполняет мягкое удаление аккаунта.
func (s *UserService) DeleteUser(ctx context.Context, keycloakID uuid.UUID) error {
	const op = "service.UserService.DeleteUser"

	if err := s.repo.SoftDelete(ctx, keycloakID); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	s.log.Info("user soft-deleted", "keycloak_id", keycloakID)
	return nil
}

// CheckUsername проверяет доступность username.
func (s *UserService) CheckUsername(ctx context.Context, username string) (bool, error) {
	const op = "service.UserService.CheckUsername"

	taken, err := s.repo.IsUsernameTaken(ctx, username)
	if err != nil {
		return false, fmt.Errorf("%s: %w", op, err)
	}
	return !taken, nil
}

// HandleReviewCreated обрабатывает событие из RabbitMQ.
// Пересчитывает рейтинг: new_avg = (old_avg * old_count + rating) / (old_count + 1).
func (s *UserService) HandleReviewCreated(ctx context.Context, event rabbitmq.ReviewCreatedEvent) error {
	const op = "service.UserService.HandleReviewCreated"

	userID, err := uuid.Parse(event.UserID)
	if err != nil {
		return fmt.Errorf("%s: invalid user_id %q: %w", op, event.UserID, err)
	}

	user, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("%s: get user: %w", op, err)
	}

	var oldAvg float64
	var oldCount int32
	switch event.Role {
	case "owner":
		oldAvg = user.AvgRatingAsOwner
		oldCount = user.ReviewCountAsOwner
	case "renter":
		oldAvg = user.AvgRatingAsRenter
		oldCount = user.ReviewCountAsRenter
	default:
		return fmt.Errorf("%s: unknown role %q", op, event.Role)
	}

	newCount := oldCount + 1
	newAvg := (oldAvg*float64(oldCount) + event.Rating) / float64(newCount)

	if err = s.repo.UpdateRating(ctx, user.ID, event.Role, newAvg, newCount); err != nil {
		return fmt.Errorf("%s: update rating: %w", op, err)
	}
	return nil
}

var ErrInvalidPlan = errors.New("invalid subscription plan")

// planDuration возвращает длительность подписки по плану.
// Единственное место, где определяются сроки: weekly=7d, monthly=30d, quarterly=90d, yearly=365d.
func planDuration(plan string) (time.Duration, bool) {
	switch plan {
	case "weekly":
		return 7 * 24 * time.Hour, true
	case "monthly":
		return 30 * 24 * time.Hour, true
	case "quarterly":
		return 90 * 24 * time.Hour, true
	case "yearly":
		return 365 * 24 * time.Hour, true
	}
	return 0, false
}

// ActivateSubscription активирует premium-подписку. plan: "weekly"|"monthly"|"quarterly"|"yearly".
func (s *UserService) ActivateSubscription(ctx context.Context, keycloakID uuid.UUID, plan string) error {
	const op = "service.UserService.ActivateSubscription"

	dur, ok := planDuration(plan)
	if !ok {
		return fmt.Errorf("%s: %w: %q", op, ErrInvalidPlan, plan)
	}

	expiresAt := time.Now().Add(dur)
	if err := s.repo.ActivateSubscription(ctx, keycloakID, expiresAt); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}

	user, err := s.repo.GetByKeycloakID(ctx, keycloakID)
	if err != nil {
		return fmt.Errorf("%s: get user after activate: %w", op, err)
	}

	if err = s.publisher.PublishSubscriptionChanged(ctx, rabbitmq.SubscriptionChangedEvent{
		UserID:    user.ID.String(),
		IsPremium: true,
	}); err != nil {
		s.log.Warn("failed to publish subscription.changed", "user_id", user.ID, "error", err)
	}

	s.log.Info("subscription activated", "user_id", user.ID, "plan", plan, "expires_at", expiresAt)
	return nil
}

// AdminGetUserRecord возвращает полную admin-запись пользователя по internal ID (с keycloak_id).
func (s *UserService) AdminGetUserRecord(ctx context.Context, id uuid.UUID) (*postgres.User, error) {
	const op = "service.UserService.AdminGetUserRecord"

	user, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	s.resolveAvatarURL(user)
	return user, nil
}

// AdminListUsers возвращает страницу пользователей (включая удалённых) для admin-панели.
func (s *UserService) AdminListUsers(ctx context.Context, limit, offset int) ([]postgres.User, int64, error) {
	const op = "service.UserService.AdminListUsers"

	users, total, err := s.repo.ListUsers(ctx, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", op, err)
	}
	for i := range users {
		s.resolveAvatarURL(&users[i])
	}
	return users, total, nil
}

// AdminBlockUser блокирует пользователя в БД (blocked_at = NOW()).
func (s *UserService) AdminBlockUser(ctx context.Context, id uuid.UUID) error {
	const op = "service.UserService.AdminBlockUser"

	if err := s.repo.BlockUser(ctx, id); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	s.log.Info("user blocked by admin", "user_id", id)
	return nil
}

// AdminUnblockUser снимает блокировку пользователя в БД (blocked_at = NULL).
func (s *UserService) AdminUnblockUser(ctx context.Context, id uuid.UUID) error {
	const op = "service.UserService.AdminUnblockUser"

	if err := s.repo.UnblockUser(ctx, id); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	s.log.Info("user unblocked by admin", "user_id", id)
	return nil
}

// AdminGetUserStats возвращает агрегированную статистику по пользователям.
func (s *UserService) AdminGetUserStats(ctx context.Context) (totalUsers, newUsers7d, blockedUsers, deletedUsers int64, err error) {
	const op = "service.UserService.AdminGetUserStats"

	// limit=1 достаточно — COUNT(*) OVER() оконная функция считает total до LIMIT.
	_, totalUsers, err = s.repo.ListUsers(ctx, 1, 0)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("%s: total: %w", op, err)
	}

	newUsers7d, err = s.repo.CountUsersCreatedAfter(ctx, time.Now().AddDate(0, 0, -7))
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("%s: new_7d: %w", op, err)
	}

	blockedUsers, err = s.repo.CountBlockedUsers(ctx)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("%s: blocked: %w", op, err)
	}

	deletedUsers, err = s.repo.CountDeletedUsers(ctx)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("%s: deleted: %w", op, err)
	}

	return totalUsers, newUsers7d, blockedUsers, deletedUsers, nil
}

// AdminSetPremium устанавливает или снимает premium-подписку по internal UUID.
// plan: "weekly"|"monthly"|"quarterly"|"yearly"|"free"
func (s *UserService) AdminSetPremium(ctx context.Context, id uuid.UUID, plan string) error {
	const op = "service.UserService.AdminSetPremium"

	var tier string
	var expiresAt *time.Time
	if plan == "free" {
		tier = "free"
	} else {
		dur, ok := planDuration(plan)
		if !ok {
			return fmt.Errorf("%s: %w: %q", op, ErrInvalidPlan, plan)
		}
		t := time.Now().Add(dur)
		tier, expiresAt = "premium", &t
	}

	if err := s.repo.AdminSetPremium(ctx, id, tier, expiresAt); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}

	isPremium := plan != "free"
	if err := s.publisher.PublishSubscriptionChanged(ctx, rabbitmq.SubscriptionChangedEvent{
		UserID:    id.String(),
		IsPremium: isPremium,
	}); err != nil {
		s.log.Warn("AdminSetPremium: failed to publish subscription.changed", "user_id", id, "error", err)
	}

	s.log.Info("admin set premium", "user_id", id, "plan", plan)
	return nil
}

// GetUserPhone возвращает номер телефона пользователя по internal UUID.
func (s *UserService) GetUserPhone(ctx context.Context, id uuid.UUID) (string, error) {
	const op = "service.UserService.GetUserPhone"

	phone, err := s.repo.GetPhone(ctx, id)
	if err != nil {
		return "", fmt.Errorf("%s: %w", op, err)
	}
	return phone, nil
}

// RunCleanup запускает фоновую очистку незавершённых регистраций и истёкших подписок.
// Блокирует горутину до отмены ctx.
func (s *UserService) RunCleanup(ctx context.Context, incompleteDays int, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n, err := s.repo.DeleteIncompleteOlderThan(ctx, incompleteDays)
			if err != nil {
				s.log.Error("cleanup failed", "error", err)
			} else if n > 0 {
				s.log.Info("incomplete profiles cleaned up", "count", n)
			}

			expiredIDs, err := s.repo.ResetExpiredSubscriptions(ctx)
			if err != nil {
				s.log.Error("subscription reset failed", "error", err)
				continue
			}
			for _, id := range expiredIDs {
				if pubErr := s.publisher.PublishSubscriptionChanged(ctx, rabbitmq.SubscriptionChangedEvent{
					UserID:    id.String(),
					IsPremium: false,
				}); pubErr != nil {
					s.log.Warn("failed to publish subscription.changed on expiry", "user_id", id, "error", pubErr)
				}
			}
			if len(expiredIDs) > 0 {
				s.log.Info("expired subscriptions reset", "count", len(expiredIDs))
			}
		}
	}
}
