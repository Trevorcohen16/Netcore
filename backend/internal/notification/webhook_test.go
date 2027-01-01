package notification

import (
	"context"
	"net/netip"
	"testing"
)

type staticIPResolver struct { ips []netip.Addr; err error }
func (r staticIPResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) { return r.ips, r.err }

func TestValidateWebhookURL(t *testing.T) {
	valid, err := validateWebhookURL("https://hooks.example.com/events")
	if err != nil || valid.Hostname() != "hooks.example.com" { t.Fatalf("valid URL rejected: %v", err) }
	ipv6, err := validateWebhookURL("https://[2606:4700:4700::1111]/events")
	if err != nil || ipv6.Hostname() != "2606:4700:4700::1111" { t.Fatalf("public IPv6 URL rejected: %v", err) }
	for _, raw := range []string{
		"http://hooks.example.com/events",
		"https://user:pass@hooks.example.com/events",
		"https://hooks.example.com:8443/events",
		"https://localhost/events",
		"https://hooks.example.com/events?token=x",
	} {
		if _, err := validateWebhookURL(raw); err == nil { t.Errorf("expected URL rejection: %s", raw) }
	}
}

func TestWebhookRejectsNonPublicAddresses(t *testing.T) {
	for _, raw := range []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1",
		"169.254.169.254", "100.64.0.1", "::1", "fc00::1", "fe80::1",
		"224.0.0.1", "2001:db8::1", "2002:0808:0808::1",
	} {
		ip := netip.MustParseAddr(raw)
		if isPublicWebhookIP(ip) { t.Errorf("expected non-public IP rejection: %s", raw) }
	}
	for _, raw := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"} {
		ip := netip.MustParseAddr(raw)
		if !isPublicWebhookIP(ip) { t.Errorf("expected public IP acceptance: %s", raw) }
	}
}

func TestWebhookRejectsMixedPublicAndPrivateDNS(t *testing.T) {
	sender := NewWebhookSender(staticIPResolver{ips: []netip.Addr{
		netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("10.0.0.5"),
	}})
	if _, err := sender.resolvePublic(context.Background(), "hooks.example.com"); err == nil {
		t.Fatal("expected mixed DNS answer to be rejected")
	}
}

func TestWebhookSignatureBindsTimestampEventIDAndPayload(t *testing.T) {
	secret := "01234567890123456789012345678901"
	payload := []byte(`{"type":"incident.created"}`)
	base := webhookSignature(secret, "1760000000", "evt-1", payload)
	if base == webhookSignature(secret, "1760000001", "evt-1", payload) {
		t.Fatal("signature must bind timestamp")
	}
	if base == webhookSignature(secret, "1760000000", "evt-2", payload) {
		t.Fatal("signature must bind event ID")
	}
	if base == webhookSignature(secret, "1760000000", "evt-1", []byte(`{"type":"incident.recovered"}`)) {
		t.Fatal("signature must bind exact payload")
	}
}

func TestWebhookRequiresStrongSecretAndBoundedPayload(t *testing.T) {
	sender := NewWebhookSender(staticIPResolver{ips: []netip.Addr{netip.MustParseAddr("1.1.1.1")}})
	if err := sender.Send(context.Background(), "https://hooks.example.com/events", "short", "evt-1", []byte("{}")); err == nil {
		t.Fatal("expected short secret to be rejected")
	}
	if err := sender.Send(context.Background(), "https://hooks.example.com/events", "01234567890123456789012345678901", "evt-1", make([]byte, maxWebhookBody+1)); err == nil {
		t.Fatal("expected oversized payload to be rejected")
	}
}
