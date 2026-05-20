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

const (
	exchangeName = "grabit.events"
	routingKey   = "review.created"
)

// ReviewCreatedEvent — событие публикуемое в RabbitMQ после создания отзыва.
type ReviewCreatedEvent struct {
	UserID    string  `json:"user_id"` // internal user UUID цели отзыва
	Role      string  `json:"role"`    // "owner" | "renter"
	Rating    float64 `json:"rating"`
	ListingID string  `json:"listing_id"` // для renter_to_listing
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
	return p.reconnect(ctx)
}

// Publish публикует событие review.created в RabbitMQ.
// При ошибке соединения пытается переподключиться и опубликовать повторно.
func (p *Publisher) Publish(ctx context.Context, event ReviewCreatedEvent) error {
	body, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("publisher marshal: %w", err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	for attempt := 0; attempt < 3; attempt++ {
		if p.ch == nil {
			if err = p.reconnect(ctx); err != nil {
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
			p.log.Info("review.created published", "user_id", event.UserID, "role", event.Role)
			return nil
		}
		p.log.Warn("publish failed, reconnecting", "error", err)
		p.ch = nil
		p.conn = nil
	}
	return fmt.Errorf("publisher: failed after retries: %w", err)
}

func (p *Publisher) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ch != nil {
		p.ch.Close()
	}
	if p.conn != nil {
		p.conn.Close()
	}
}

func (p *Publisher) reconnect(ctx context.Context) error {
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
