// Package mailer delivers email over SMTP. Templating, queueing and retry stay
// with the caller.
package mailer

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"time"
)

// defaultTimeout caps one SMTP session so a hung server cannot pin the caller.
const defaultTimeout = 30 * time.Second

// Config describes the SMTP server.
type Config struct {
	Host string
	Port string
	// Username empty = no authentication (Mailpit, MailHog).
	Username string
	Password string `json:"-"`
	// ImplicitTLS dials TLS directly (port 465). Otherwise STARTTLS is used
	// whenever the server offers it (port 587).
	ImplicitTLS bool
}

// Mailer sends messages through one SMTP server; safe for concurrent use.
type Mailer struct {
	cfg       Config
	tlsConfig *tls.Config
}

// New builds a Mailer. Nothing is dialed until Send.
func New(cfg Config) *Mailer {
	return &Mailer{cfg: cfg, tlsConfig: &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}}
}

// Send delivers a complete RFC 5322 message (see HTMLMessage). from and to are
// bare envelope addresses. Credentials are never sent over a plaintext
// connection, except to localhost.
func (m *Mailer) Send(ctx context.Context, from, to string, msg []byte) error {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	c, err := m.connect(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()

	if m.cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, m.cfg.Host)); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := c.Mail(from); err != nil {
		return fmt.Errorf("smtp MAIL FROM: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("smtp RCPT TO: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("smtp write body: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp close body: %w", err)
	}
	// The server accepted the message; a failed QUIT must not trigger a resend.
	_ = c.Quit()
	return nil
}

func (m *Mailer) connect(ctx context.Context) (*smtp.Client, error) {
	addr := net.JoinHostPort(m.cfg.Host, m.cfg.Port)
	var (
		conn net.Conn
		err  error
	)
	if m.cfg.ImplicitTLS {
		conn, err = (&tls.Dialer{Config: m.tlsConfig}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("dial smtp %s: %w", addr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	c, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("smtp handshake %s: %w", addr, err)
	}
	if m.cfg.ImplicitTLS {
		return c, nil
	}
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(m.tlsConfig); err != nil {
			_ = c.Close()
			return nil, fmt.Errorf("smtp STARTTLS %s: %w", addr, err)
		}
	}
	return c, nil
}
