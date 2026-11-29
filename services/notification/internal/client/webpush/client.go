package webpush

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	webpushgo "github.com/SherClockHolmes/webpush-go"
)

type Payload struct {
	Title string            `json:"title"`
	Body  string            `json:"body"`
	Data  map[string]string `json:"data,omitempty"`
}

type Client struct {
	publicKey  string
	privateKey string
	subject    string
}

func NewClient(publicKey, privateKey, subject string) *Client {
	return &Client{publicKey: publicKey, privateKey: privateKey, subject: subject}
}

// Send отправляет push-уведомление в браузер.
// gone=true означает HTTP 410 — подписка недействительна и должна быть удалена.
func (c *Client) Send(ctx context.Context, endpoint, p256dh, auth, title, body string, data map[string]string) (gone bool, err error) {
	payloadBytes, err := json.Marshal(Payload{Title: title, Body: body, Data: data})
	if err != nil {
		return false, fmt.Errorf("webpush marshal: %w", err)
	}

	resp, err := webpushgo.SendNotificationWithContext(ctx, payloadBytes, &webpushgo.Subscription{
		Endpoint: endpoint,
		Keys:     webpushgo.Keys{P256dh: p256dh, Auth: auth},
	}, &webpushgo.Options{
		VAPIDPublicKey:  c.publicKey,
		VAPIDPrivateKey: c.privateKey,
		Subscriber:      c.subject,
		TTL:             86400,
	})
	if err != nil {
		return false, fmt.Errorf("webpush.Send: %w", err)
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusGone, nil
}
