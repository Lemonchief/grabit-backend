package rabbitmq

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// SubscriptionChangedEvent — событие при изменении статуса подписки пользователя.
type SubscriptionChangedEvent struct {
	UserID    string `json:"user_id"` // internal UUID
	IsPremium bool   `json:"is_premium"`
}

type Publisher struct {
	url           string
	reconnectWait time.Duration
	log           *slog.Logger
	mu            sync.Mutex
	conn          *amqp.Connection
	ch            *amqp.Channel
}

func NewPublisher(url string, reconnectWait time.Duration, log *slog.Logger) *Publisher {
	return &Publisher{url: url, reconnectWait: reconnectWait, log: log}
}

// Connect устанавливает соединение и канал. Вызывается при старте сервиса.
func (p *Publisher) Connect(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reconnect()
}

// PublishSubscriptionChanged публикует событие изменения подписки.
func (p *Publisher) PublishSubscriptionChanged(ctx context.Context, event SubscriptionChangedEvent) error {
	if err := p.publish(ctx, "subscription.changed", event); err != nil {
		return err
	}
	p.log.Info("subscription.changed published", "user_id", event.UserID, "is_premium", event.IsPremium)
	return nil
}

func (p *Publisher) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ch != nil {
		if err := p.ch.Close(); err != nil {
			p.log.Error("failed to close rabbitmq channel", "error", err)
		}
	}
	if p.conn != nil {
		if err := p.conn.Close(); err != nil {
			p.log.Error("failed to close rabbitmq connection", "error", err)
		}
	}
}

func (p *Publisher) publish(ctx context.Context, routingKey string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("publisher marshal: %w", err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	for attempt := 0; attempt < 3; attempt++ {
		if p.ch == nil {
			if err = p.reconnect(); err != nil {
				time.Sleep(p.reconnectWait)
				continue
			}
		}
		err = p.ch.PublishWithContext(ctx, exchangeName, routingKey, false, false,
			amqp.Publishing{
				ContentType:  "application/json",
				DeliveryMode: amqp.Persistent,
				Body:         body,
			})
		if err == nil {
			return nil
		}
		p.log.Warn("publish failed, reconnecting", "error", err, "routing_key", routingKey)
		p.ch = nil
		p.conn = nil
	}
	return fmt.Errorf("publisher: failed after retries: %w", err)
}

func (p *Publisher) reconnect() error {
	conn, err := amqp.Dial(p.url)
	if err != nil {
		return fmt.Errorf("amqp.Dial: %w", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		conn.Close()
		return fmt.Errorf("conn.Channel: %w", err)
	}
	if err = ch.ExchangeDeclare(exchangeName, "topic", true, false, false, false, nil); err != nil {
		ch.Close()
		conn.Close()
		return fmt.Errorf("ExchangeDeclare: %w", err)
	}
	p.conn = conn
	p.ch = ch
	return nil
}
