package notification

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// EmailMessage is provider-neutral content passed to an email transport.
type EmailMessage struct {
	To      string
	Subject string
	Text    string
	IdempotencyKey string
}

// EmailSender abstracts the external email provider.
type EmailSender interface {
	Send(context.Context, EmailMessage) error
}

// SMTPConfig configures a STARTTLS-only SMTP transport.
type SMTPConfig struct {
	Host     string
	Port     string
	Username string
	Password string
	From     string
}

// NewSMTPSender validates configuration and returns a TLS-protected SMTP sender.
func NewSMTPSender(config SMTPConfig) (*SMTPSender, error) {
	config.Host = strings.TrimSpace(config.Host)
	config.Port = strings.TrimSpace(config.Port)
	config.Username = strings.TrimSpace(config.Username)
	config.From = strings.TrimSpace(config.From)
	if config.Host == "" || config.Port == "" || config.Username == "" || config.Password == "" || config.From == "" {
		return nil, errors.New("SMTP host, port, username, password, and sender address are required")
	}
	if strings.ContainsAny(config.Host, "\r\n") || strings.ContainsAny(config.Port, "\r\n") {
		return nil, errors.New("invalid SMTP host or port")
	}
	if _, err := mail.ParseAddress(config.From); err != nil {
		return nil, errors.New("invalid SMTP sender address")
	}
	return &SMTPSender{config: config}, nil
}

type SMTPSender struct{ config SMTPConfig }

func (s *SMTPSender) Send(ctx context.Context, message EmailMessage) error {
	recipient, err := mail.ParseAddress(message.To)
	if err != nil { return PermanentError{Err: errors.New("invalid recipient address")} }
	if strings.ContainsAny(message.Subject, "\r\n") { return PermanentError{Err: errors.New("invalid email subject")} }
	if len(message.Text) > 64*1024 { return PermanentError{Err: errors.New("email body exceeds limit")} }

	address := net.JoinHostPort(s.config.Host, s.config.Port)
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil { return fmt.Errorf("connect to SMTP server: %w", err) }
	defer conn.Close()
	deadline := time.Now().Add(15 * time.Second)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) { deadline = ctxDeadline }
	_ = conn.SetDeadline(deadline)

	client, err := smtp.NewClient(conn, s.config.Host)
	if err != nil { return fmt.Errorf("initialize SMTP client: %w", err) }
	defer client.Close()

	if ok, _ := client.Extension("STARTTLS"); !ok {
		return PermanentError{Err: errors.New("SMTP server does not support STARTTLS")}
	}
	if err := client.StartTLS(&tls.Config{ServerName: s.config.Host, MinVersion: tls.VersionTLS12}); err != nil {
		return fmt.Errorf("establish SMTP TLS: %w", err)
	}
	auth := smtp.PlainAuth("", s.config.Username, s.config.Password, s.config.Host)
	if err := client.Auth(auth); err != nil { return fmt.Errorf("SMTP authentication failed: %w", err) }

	from, err := mail.ParseAddress(s.config.From)
	if err != nil { return PermanentError{Err: errors.New("invalid sender address")} }
	if err := client.Mail(from.Address); err != nil { return fmt.Errorf("SMTP MAIL command failed: %w", err) }
	if err := client.Rcpt(recipient.Address); err != nil { return PermanentError{Err: errors.New("SMTP recipient was rejected")} }
	writer, err := client.Data()
	if err != nil { return fmt.Errorf("SMTP DATA command failed: %w", err) }
	content := "From: " + from.String() + "\r\n" +
		"To: " + recipient.String() + "\r\n" +
		"Subject: " + message.Subject + "\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n\r\n" + strings.ReplaceAll(message.Text, "\n", "\r\n")
	if _, err := writer.Write([]byte(content)); err != nil { _ = writer.Close(); return fmt.Errorf("write SMTP message: %w", err) }
	if err := writer.Close(); err != nil { return fmt.Errorf("submit SMTP message: %w", err) }
	if err := client.Quit(); err != nil { return fmt.Errorf("finish SMTP session: %w", err) }
	return nil
}
