package rabbitmq

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	exchangeName = "grabit.events"
	queueName    = "user.review.created"
	routingKey   = "review.created"
)

// ReviewCreatedEvent — событие от Rent Service при создании отзыва.
type ReviewCreatedEvent struct {
	UserID string  `json:"user_id"` // internal UUID пользователя
	Role   string  `json:"role"`    // "owner" | "renter"
	Rating float64 `json:"rating"`  // 1.0 – 5.0
}

// RatingUpdater — интерфейс для обновления рейтинга в сервисном слое.
type RatingUpdater interface {
	HandleReviewCreated(ctx context.Context, event ReviewCreatedEvent) error
}

type Consumer struct {
	url           string
	reconnectWait time.Duration
	log           *slog.Logger
	handler       RatingUpdater
}

func NewConsumer(url string, reconnectWait time.Duration, log *slog.Logger, handler RatingUpdater) *Consumer {
	return &Consumer{
		url:           url,
		reconnectWait: reconnectWait,
		log:           log,
		handler:       handler,
	}
}

// Run запускает consumer с автоматическим переподключением при разрыве.
// Блокирует горутину до отмены ctx.
func (c *Consumer) Run(ctx context.Context) {
	for {
		if err := c.connect(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			c.log.Error("rabbitmq consumer error, reconnecting", "error", err, "wait", c.reconnectWait)
			select {
			case <-ctx.Done():
				return
			case <-time.After(c.reconnectWait):
			}
		}
	}
}

func (c *Consumer) connect(ctx context.Context) error {
	conn, err := amqp.Dial(c.url)
	if err != nil {
		return fmt.Errorf("amqp.Dial: %w", err)
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("conn.Channel: %w", err)
	}
	defer ch.Close()

	// Объявляем exchange (idempotent)
	if err = ch.ExchangeDeclare(exchangeName, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("ExchangeDeclare: %w", err)
	}

	// Объявляем очередь (idempotent)
	q, err := ch.QueueDeclare(queueName, true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("QueueDeclare: %w", err)
	}

	if err = ch.QueueBind(q.Name, routingKey, exchangeName, false, nil); err != nil {
		return fmt.Errorf("QueueBind: %w", err)
	}

	msgs, err := ch.Consume(q.Name, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("ch.Consume: %w", err)
	}

	c.log.Info("rabbitmq consumer started", "queue", queueName)

	notifyClose := conn.NotifyClose(make(chan *amqp.Error, 1))

	for {
		select {
		case <-ctx.Done():
			return nil
		case amqpErr := <-notifyClose:
			return fmt.Errorf("connection closed: %v", amqpErr)
		case msg, ok := <-msgs:
			if !ok {
				return fmt.Errorf("messages channel closed")
			}
			c.processMessage(ctx, msg)
		}
	}
}

func (c *Consumer) processMessage(ctx context.Context, msg amqp.Delivery) {
	var event ReviewCreatedEvent
	if err := json.Unmarshal(msg.Body, &event); err != nil {
		c.log.Error("failed to unmarshal review.created event", "error", err, "body", string(msg.Body))
		// Nack без requeue — битое сообщение в dead letter (если настроена)
		_ = msg.Nack(false, false)
		return
	}

	if err := c.handler.HandleReviewCreated(ctx, event); err != nil {
		c.log.Error("failed to handle review.created", "error", err, "user_id", event.UserID)
		_ = msg.Nack(false, true) // requeue для повторной попытки
		return
	}

	_ = msg.Ack(false)
	c.log.Info("review.created processed", "user_id", event.UserID, "role", event.Role, "rating", event.Rating)
}
