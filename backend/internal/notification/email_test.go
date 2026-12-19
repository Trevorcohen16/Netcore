package notification

import (
	"context"
	"errors"
	"testing"
)

func TestNewSMTPSenderRequiresCompleteConfiguration(t *testing.T) {
	_, err := NewSMTPSender(SMTPConfig{Host: "smtp.example.com", Port: "587"})
	if err == nil { t.Fatal("expected incomplete SMTP configuration to be rejected") }
}

func TestNewSMTPSenderRejectsHeaderInjectionInHost(t *testing.T) {
	_, err := NewSMTPSender(SMTPConfig{
		Host: "smtp.example.com\r\nX-Evil: yes", Port: "587",
		Username: "user", Password: "secret", From: "alerts@example.com",
	})
	if err == nil { t.Fatal("expected CRLF in SMTP host to be rejected") }
}

func TestNewSMTPSenderRejectsInvalidFromAddress(t *testing.T) {
	_, err := NewSMTPSender(SMTPConfig{
		Host: "smtp.example.com", Port: "587",
		Username: "user", Password: "secret", From: "not-an-address",
	})
	if err == nil { t.Fatal("expected invalid sender address to be rejected") }
}

type recordingEmailSender struct {
	messages []EmailMessage
	err error
}

func (s *recordingEmailSender) Send(_ context.Context, message EmailMessage) error {
	s.messages = append(s.messages, message)
	return s.err
}

type recordingDispatcher struct {
	calls int
	err error
}

func (d *recordingDispatcher) Dispatch(context.Context, Event) error {
	d.calls++
	return d.err
}

func TestCompositeDispatcherRunsConfiguredChannelsInOrder(t *testing.T) {
	first := &recordingDispatcher{}
	second := &recordingDispatcher{}
	dispatcher := CompositeDispatcher{Dispatchers: []Dispatcher{first, second}}
	if err := dispatcher.Dispatch(context.Background(), Event{}); err != nil { t.Fatal(err) }
	if first.calls != 1 || second.calls != 1 { t.Fatalf("expected both channels to run, got %d and %d", first.calls, second.calls) }
}

func TestCompositeDispatcherStopsAfterChannelFailure(t *testing.T) {
	first := &recordingDispatcher{err: errors.New("temporary failure")}
	second := &recordingDispatcher{}
	dispatcher := CompositeDispatcher{Dispatchers: []Dispatcher{first, second}}
	if err := dispatcher.Dispatch(context.Background(), Event{}); err == nil { t.Fatal("expected channel error") }
	if first.calls != 1 || second.calls != 0 { t.Fatalf("later channel must not run after failure: %d, %d", first.calls, second.calls) }
}
