package email

import (
	"context"
	"fmt"

	"github.com/wneessen/go-mail"
)

type Client struct {
	host     string
	port     int
	from     string
	user     string
	password string
}

func NewClient(host string, port int, from, user, password string) *Client {
	return &Client{host: host, port: port, from: from, user: user, password: password}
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

	opts := []mail.Option{mail.WithPort(c.port)}
	if c.user != "" {
		opts = append(opts,
			mail.WithSSL(),
			mail.WithSMTPAuth(mail.SMTPAuthAutoDiscover),
			mail.WithUsername(c.user),
			mail.WithPassword(c.password),
		)
	} else {
		opts = append(opts,
			mail.WithTLSPortPolicy(mail.NoTLS),
			mail.WithSMTPAuth(mail.SMTPAuthNoAuth),
		)
	}

	client, err := mail.NewClient(c.host, opts...)
	if err != nil {
		return fmt.Errorf("email.NewClient: %w", err)
	}

	if err = client.DialAndSendWithContext(ctx, msg); err != nil {
		return fmt.Errorf("email.Send: %w", err)
	}
	return nil
}
