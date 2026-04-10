package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/GrabIt-org/grabit-backend/services/bff/internal/config"
	"github.com/redis/go-redis/v9"
	"golang.org/x/oauth2"
)

const stateKeyPrefix = "oauth_state:"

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
func (r *SessionRepository) Save(ctx context.Context, sessionID string, token *oauth2.Token, ttl time.Duration) error {
	const op = "repository.redis.SessionRepository.Save"

	data, err := json.Marshal(token)
	if err != nil {
		return fmt.Errorf("%s: marshal token: %w", op, err)
	}

	if err = r.client.Set(ctx, sessionID, data, ttl).Err(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// Get достаёт токены по ID сессии
func (r *SessionRepository) Get(ctx context.Context, sessionID string) (*oauth2.Token, error) {
	const op = "repository.redis.SessionRepository.Get"

	val, err := r.client.Get(ctx, sessionID).Result()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	var token oauth2.Token
	if err = json.Unmarshal([]byte(val), &token); err != nil {
		return nil, fmt.Errorf("%s: unmarshal token: %w", op, err)
	}

	return &token, nil
}

// Delete удаляет сессию из Redis
func (r *SessionRepository) Delete(ctx context.Context, sessionID string) error {
	const op = "repository.redis.SessionRepository.Delete"

	if err := r.client.Del(ctx, sessionID).Err(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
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
