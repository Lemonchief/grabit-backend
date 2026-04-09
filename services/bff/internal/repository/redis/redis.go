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

type SessionRepository struct {
	client *redis.Client
}

func NewRedisClient(ctx context.Context, log *slog.Logger, cfg config.RedisConfig) (*SessionRepository, error) {
	const op = "repository.redis.NewClient"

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

	ctx, cancel := context.WithTimeout(context.Background(), cfg.DialTimeout)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis connection failed: %w", err)
	}

	return &SessionRepository{client: client}, nil
}

// Save сохраняет токены в Redis. TTL берем с запасом (например, время жизни Refresh токена)
func (r *SessionRepository) Save(ctx context.Context, sessionID string, token *oauth2.Token, ttl time.Duration) error {
	data, err := json.Marshal(token)
	if err != nil {
		return fmt.Errorf("marshal token: %w", err)
	}

	return r.client.Set(ctx, sessionID, data, ttl).Err()
}

// Get достает токены по ID сессии
func (r *SessionRepository) Get(ctx context.Context, sessionID string) (*oauth2.Token, error) {
	val, err := r.client.Get(ctx, sessionID).Result()
	if err != nil {
		return nil, err
	}

	var token oauth2.Token
	if err = json.Unmarshal([]byte(val), &token); err != nil {
		return nil, fmt.Errorf("unmarshal token: %w", err)
	}

	return &token, nil
}

func (r *SessionRepository) Delete(ctx context.Context, sessionID string) error {
	return r.client.Del(ctx, sessionID).Err()
}
