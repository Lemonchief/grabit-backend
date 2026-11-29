package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/GrabIt-org/grabit-backend/services/bff/internal/config"
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/service"
	"github.com/redis/go-redis/v9"
)

const stateKeyPrefix = "oauth_state:"
const userSessionsPrefix = "user_sessions:"
const userSessionsTTL = 30 * 24 * time.Hour // максимальный TTL сессии (mobile)

type SessionRepository struct {
	client *redis.Client
}

func NewRedisClient(ctx context.Context, log *slog.Logger, cfg config.RedisConfig) (*SessionRepository, error) {
	client := redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%s", cfg.Host, cfg.Port),
		Username: cfg.User,
		Password: cfg.Password,
		DB:       cfg.DB,

		MaxRetries:      cfg.MaxRetries,
		MinRetryBackoff: 8 * time.Millisecond,
		MaxRetryBackoff: 512 * time.Millisecond,

		DialTimeout:  cfg.DialTimeout,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,

		PoolSize:        cfg.PoolSize,
		MinIdleConns:    5,
		ConnMaxIdleTime: 5 * time.Minute,
	})

	pingCtx, cancel := context.WithTimeout(ctx, cfg.DialTimeout)
	defer cancel()

	if err := client.Ping(pingCtx).Err(); err != nil {
		return nil, fmt.Errorf("redis connection failed: %w", err)
	}

	return &SessionRepository{client: client}, nil
}

// Save сохраняет токены в Redis
func (r *SessionRepository) Save(ctx context.Context, sessionID string, data *service.SessionData, ttl time.Duration) error {
	const op = "repository.redis.SessionRepository.Save"

	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("%s: marshal session data: %w", op, err)
	}

	if err = r.client.Set(ctx, sessionID, raw, ttl).Err(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// Get достаёт токены по ID сессии
func (r *SessionRepository) Get(ctx context.Context, sessionID string) (*service.SessionData, error) {
	const op = "repository.redis.SessionRepository.Get"

	val, err := r.client.Get(ctx, sessionID).Result()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	var data service.SessionData
	if err = json.Unmarshal([]byte(val), &data); err != nil {
		return nil, fmt.Errorf("%s: unmarshal session data: %w", op, err)
	}

	return &data, nil
}

// Delete удаляет сессию из Redis
func (r *SessionRepository) Delete(ctx context.Context, sessionID string) error {
	const op = "repository.redis.SessionRepository.Delete"

	if err := r.client.Del(ctx, sessionID).Err(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// AddUserSession добавляет sessionID в set сессий пользователя.
func (r *SessionRepository) AddUserSession(ctx context.Context, userID, sessionID string) error {
	key := userSessionsPrefix + userID
	pipe := r.client.Pipeline()
	pipe.SAdd(ctx, key, sessionID)
	pipe.Expire(ctx, key, userSessionsTTL)
	_, err := pipe.Exec(ctx)
	return err
}

// RemoveUserSession удаляет sessionID из set сессий пользователя (при логауте с одного устройства).
func (r *SessionRepository) RemoveUserSession(ctx context.Context, userID, sessionID string) error {
	return r.client.SRem(ctx, userSessionsPrefix+userID, sessionID).Err()
}

// DeleteAllUserSessions удаляет все сессии пользователя (при блокировке).
func (r *SessionRepository) DeleteAllUserSessions(ctx context.Context, userID string) error {
	key := userSessionsPrefix + userID
	sessionIDs, err := r.client.SMembers(ctx, key).Result()
	if err != nil || len(sessionIDs) == 0 {
		return err
	}
	keys := append(sessionIDs, key)
	return r.client.Del(ctx, keys...).Err()
}

// SaveState сохраняет OAuth state для CSRF-защиты
func (r *SessionRepository) SaveState(ctx context.Context, state string, ttl time.Duration) error {
	const op = "repository.redis.SessionRepository.SaveState"

	if err := r.client.Set(ctx, stateKeyPrefix+state, "1", ttl).Err(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// DeleteState атомарно проверяет и удаляет state. Возвращает ошибку, если state не найден или истёк.
func (r *SessionRepository) DeleteState(ctx context.Context, state string) error {
	const op = "repository.redis.SessionRepository.DeleteState"

	if _, err := r.client.GetDel(ctx, stateKeyPrefix+state).Result(); err != nil {
		return fmt.Errorf("%s: invalid or expired oauth state: %w", op, err)
	}
	return nil
}
