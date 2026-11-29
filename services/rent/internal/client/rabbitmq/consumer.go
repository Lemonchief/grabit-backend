package rabbitmq

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const subscriptionQueueName = "rent.subscription.changed"

// SubscriptionChangedEvent — событие изменения premium-статуса пользователя.
type SubscriptionChangedEvent struct {
	UserID    string `json:"user_id"`
	IsPremium bool   `json:"is_premium"`
}

// SubscriptionHandler обрабатывает события изменения подписки.
type SubscriptionHandler interface {
	HandleSubscriptionChanged(ctx context.Context, event SubscriptionChangedEvent) error
}

type Consumer struct {
	url           string
	reconnectWait time.Duration
	log           *slog.Logger
	handler       SubscriptionHandler
}

func NewConsumer(url string, reconnectWait time.Duration, log *slog.Logger, handler SubscriptionHandler) *Consumer {
	return &Consumer{url: url, reconnectWait: reconnectWait, log: log, handler: handler}
}

func (c *Consumer) Run(ctx context.Context) {
	for {
		if err := c.connect(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			c.log.Error("rent rabbitmq consumer error, reconnecting", "error", err, "wait", c.reconnectWait)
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

	q, err := ch.QueueDeclare(subscriptionQueueName, true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("QueueDeclare: %w", err)
	}

	if err = ch.QueueBind(q.Name, "subscription.changed", exchangeName, false, nil); err != nil {
		return fmt.Errorf("QueueBind: %w", err)
	}

	msgs, err := ch.Consume(q.Name, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("ch.Consume: %w", err)
	}

	c.log.Info("rent rabbitmq consumer started", "queue", subscriptionQueueName)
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
	var event SubscriptionChangedEvent
	if err := json.Unmarshal(msg.Body, &event); err != nil {
		c.log.Error("failed to unmarshal subscription.changed event", "error", err)
		_ = msg.Nack(false, false)
		return
	}

	if err := c.handler.HandleSubscriptionChanged(ctx, event); err != nil {
		c.log.Error("failed to handle subscription.changed event", "user_id", event.UserID, "error", err)
		_ = msg.Nack(false, true)
		return
	}

	_ = msg.Ack(false)
	c.log.Info("subscription.changed processed", "user_id", event.UserID, "is_premium", event.IsPremium)
}
