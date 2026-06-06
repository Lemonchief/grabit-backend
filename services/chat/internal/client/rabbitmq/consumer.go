package rabbitmq

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	chatQueueName = "chat.events"
)

var bookingRoutingKeys = []string{
	"booking.created",
	"booking.confirmed",
	"booking.rejected",
	"booking.cancelled",
	"booking.expired",
	"booking.active",
	"booking.completed",
	"booking.no_show",
	"booking.extension_requested",
	"booking.extended",
	"booking.extension_rejected",
}

type BookingEvent struct {
	EventType string `json:"event_type"`
	BookingID string `json:"booking_id"`
	ListingID string `json:"listing_id"`
	// renter_id определяется из роли: если Role="renter", то RecipientUserID — арендатор
	RecipientUserID string `json:"recipient_user_id"`
	ActorUserID     string `json:"actor_user_id"`
	Role            string `json:"role"` // "owner" | "renter" — роль получателя
	StartTime       string `json:"start_time"`
	EndTime         string `json:"end_time"`
}

// EventHandler обрабатывает события бронирования для вставки системных сообщений.
type EventHandler interface {
	HandleBookingEvent(ctx context.Context, event BookingEvent) error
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

func (c *Consumer) Run(ctx context.Context) {
	for {
		if err := c.connect(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			c.log.Error("chat rabbitmq consumer error, reconnecting", "error", err, "wait", c.reconnectWait)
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

	q, err := ch.QueueDeclare(chatQueueName, true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("QueueDeclare: %w", err)
	}

	for _, key := range bookingRoutingKeys {
		if err = ch.QueueBind(q.Name, key, exchangeName, false, nil); err != nil {
			return fmt.Errorf("QueueBind %s: %w", key, err)
		}
	}

	msgs, err := ch.Consume(q.Name, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("ch.Consume: %w", err)
	}

	c.log.Info("chat rabbitmq consumer started", "queue", chatQueueName)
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
	var event BookingEvent
	if err := json.Unmarshal(msg.Body, &event); err != nil {
		c.log.Error("failed to unmarshal booking event", "routing_key", msg.RoutingKey, "error", err)
		_ = msg.Nack(false, false)
		return
	}

	if err := c.handler.HandleBookingEvent(ctx, event); err != nil {
		c.log.Error("failed to handle booking event", "routing_key", msg.RoutingKey, "error", err)
		_ = msg.Nack(false, true)
		return
	}

	_ = msg.Ack(false)
	c.log.Info("chat booking event processed", "routing_key", msg.RoutingKey)
}

// ── RenterID extraction ───────────────────────────────────────────────────────

// RenterIDFromEvent вычисляет renter_id: если роль получателя — owner, то актор — арендатор.
func RenterIDFromEvent(e BookingEvent) (uuid.UUID, error) {
	var renterIDStr string
	if e.Role == "owner" {
		renterIDStr = e.ActorUserID
	} else {
		renterIDStr = e.RecipientUserID
	}
	return uuid.Parse(renterIDStr)
}
