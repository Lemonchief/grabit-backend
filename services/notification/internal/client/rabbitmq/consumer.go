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
	queueName    = "notification.events"
)

var routingKeys = []string{
	"booking.created",
	"booking.confirmed",
	"booking.cancelled",
	"booking.rejected",
	"booking.expired",
	"booking.active",
	"booking.completed",
	"booking.no_show",
	"booking.extension_requested",
	"booking.extended",
	"booking.extension_rejected",
	"review.created",
	"message.created",
}

// BookingEvent — событие изменения бронирования от Rent Service.
type BookingEvent struct {
	EventType       string `json:"event_type"`
	BookingID       string `json:"booking_id"`
	ListingID       string `json:"listing_id"`
	ListingTitle    string `json:"listing_title"`
	RecipientUserID string `json:"recipient_user_id"`
	ActorUserID     string `json:"actor_user_id"`
	Role            string `json:"role"` // "owner" | "renter" — роль получателя
	StartTime       string `json:"start_time"`
	EndTime         string `json:"end_time"`
}

// MessageCreatedEvent — событие нового сообщения от Chat Service.
type MessageCreatedEvent struct {
	ConversationID string `json:"conversation_id"`
	MessageID      string `json:"message_id"`
	SenderID       string `json:"sender_id"`
	RecipientID    string `json:"recipient_id"`
	RecipientMuted bool   `json:"recipient_is_muted"`
	ListingTitle   string `json:"listing_title"`
	ContentPreview string `json:"content_preview"`
}

// ReviewCreatedEvent — событие создания отзыва от Rent Service.
type ReviewCreatedEvent struct {
	UserID       string  `json:"user_id"`
	ActorUserID  string  `json:"actor_user_id"`
	Role         string  `json:"role"`
	Rating       float64 `json:"rating"`
	ListingID    string  `json:"listing_id"`
	ListingTitle string  `json:"listing_title"`
}

// EventHandler — интерфейс для обработки событий в сервисном слое.
type EventHandler interface {
	HandleBookingEvent(ctx context.Context, event BookingEvent) error
	HandleReviewEvent(ctx context.Context, event ReviewCreatedEvent) error
	HandleMessageEvent(ctx context.Context, event MessageCreatedEvent) error
}

type Consumer struct {
	url           string
	reconnectWait time.Duration
	log           *slog.Logger
	handler       EventHandler
}

func NewConsumer(url string, reconnectWait time.Duration, log *slog.Logger, handler EventHandler) *Consumer {
	return &Consumer{url: url, reconnectWait: reconnectWait, log: log, handler: handler}
}

// Run запускает consumer с автоматическим переподключением. Блокирует до отмены ctx.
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

	if err = ch.ExchangeDeclare(exchangeName, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("ExchangeDeclare: %w", err)
	}

	q, err := ch.QueueDeclare(queueName, true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("QueueDeclare: %w", err)
	}

	for _, key := range routingKeys {
		if err = ch.QueueBind(q.Name, key, exchangeName, false, nil); err != nil {
			return fmt.Errorf("QueueBind %s: %w", key, err)
		}
	}

	msgs, err := ch.Consume(q.Name, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("ch.Consume: %w", err)
	}

	c.log.Info("rabbitmq consumer started", "queue", queueName, "bindings", len(routingKeys))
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
	var err error

	switch msg.RoutingKey {
	case "review.created":
		var event ReviewCreatedEvent
		if err = json.Unmarshal(msg.Body, &event); err != nil {
			c.log.Error("failed to unmarshal review.created", "error", err)
			_ = msg.Nack(false, false)
			return
		}
		err = c.handler.HandleReviewEvent(ctx, event)
	case "message.created":
		var event MessageCreatedEvent
		if err = json.Unmarshal(msg.Body, &event); err != nil {
			c.log.Error("failed to unmarshal message.created", "error", err)
			_ = msg.Nack(false, false)
			return
		}
		err = c.handler.HandleMessageEvent(ctx, event)
	default:
		var event BookingEvent
		if err = json.Unmarshal(msg.Body, &event); err != nil {
			c.log.Error("failed to unmarshal booking event", "routing_key", msg.RoutingKey, "error", err)
			_ = msg.Nack(false, false)
			return
		}
		err = c.handler.HandleBookingEvent(ctx, event)
	}

	if err != nil {
		c.log.Error("failed to handle event", "routing_key", msg.RoutingKey, "error", err)
		_ = msg.Nack(false, true) // requeue
		return
	}

	_ = msg.Ack(false)
	c.log.Info("event processed", "routing_key", msg.RoutingKey)
}
