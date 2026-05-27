package email

import (
	"context"
	"fmt"

	"github.com/wneessen/go-mail"
)

type Client struct {
	host string
	port int
	from string
}

func NewClient(host string, port int, from string) *Client {
	return &Client{host: host, port: port, from: from}
}

func (c *Client) Send(ctx context.Context, to, subject, body string) error {
	msg := mail.NewMsg()
	if err := msg.From(c.from); err != nil {
		return fmt.Errorf("email.From: %w", err)
	}
	if err := msg.To(to); err != nil {
		return fmt.Errorf("email.To: %w", err)
	}
	msg.Subject(subject)
	msg.SetBodyString(mail.TypeTextPlain, body)

	client, err := mail.NewClient(c.host,
		mail.WithPort(c.port),
		mail.WithTLSPortPolicy(mail.NoTLS),
		mail.WithSMTPAuth(mail.SMTPAuthNoAuth),
	)
	if err != nil {
		return fmt.Errorf("email.NewClient: %w", err)
	}

	if err = client.DialAndSendWithContext(ctx, msg); err != nil {
		return fmt.Errorf("email.Send: %w", err)
	}
	return nil
}
