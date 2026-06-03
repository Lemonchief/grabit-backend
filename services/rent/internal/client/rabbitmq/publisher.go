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

const exchangeName = "grabit.events"

// BookingEvent — событие при изменении статуса бронирования.
type BookingEvent struct {
	EventType       string `json:"event_type"` // routing key (booking.created и т.д.)
	BookingID       string `json:"booking_id"`
	ListingID       string `json:"listing_id"`
	ListingTitle    string `json:"listing_title"`
	RecipientUserID string `json:"recipient_user_id"` // кому слать уведомление
	ActorUserID     string `json:"actor_user_id"`     // кто инициировал
	Role            string `json:"role"`              // "owner" | "renter" — роль получателя
	StartTime       string `json:"start_time"`        // RFC3339
	EndTime         string `json:"end_time"`
}

// ReviewCreatedEvent — событие после создания отзыва.
type ReviewCreatedEvent struct {
	UserID       string  `json:"user_id"`       // internal UUID получателя уведомления
	ActorUserID  string  `json:"actor_user_id"` // internal UUID автора отзыва
	Role         string  `json:"role"`          // "owner" | "renter" — роль recipient
	Rating       float64 `json:"rating"`
	ListingID    string  `json:"listing_id"`
	ListingTitle string  `json:"listing_title"`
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

// PublishBookingEvent публикует событие изменения бронирования.
func (p *Publisher) PublishBookingEvent(ctx context.Context, event BookingEvent) error {
	if err := p.publish(ctx, event.EventType, event); err != nil {
		return err
	}
	p.log.Info("booking event published", "type", event.EventType, "booking_id", event.BookingID)
	return nil
}

// PublishReviewEvent публикует событие создания отзыва.
func (p *Publisher) PublishReviewEvent(ctx context.Context, event ReviewCreatedEvent) error {
	if err := p.publish(ctx, "review.created", event); err != nil {
		return err
	}
	p.log.Info("review.created published", "user_id", event.UserID, "role", event.Role)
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

// publish — общий метод публикации с автоматическим переподключением.
func (p *Publisher) publish(ctx context.Context, routingKey string, payload any) error {
	body, err := json.Marshal(payload)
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
			return nil
		}
		p.log.Warn("publish failed, reconnecting", "error", err, "routing_key", routingKey)
		p.ch = nil
		p.conn = nil
	}
	return fmt.Errorf("publisher: failed after retries: %w", err)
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
