package notification

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	maxWebhookBody = 64 * 1024
	maxWebhookResponse = 4 * 1024
)

type IPResolver interface {
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}

type systemIPResolver struct{}
func (systemIPResolver) LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, network, host)
}

// WebhookSender sends signed HTTPS events. Endpoint secrets must be loaded from
// an encrypted secret store and passed here only at dispatch time.
type WebhookSender struct {
	resolver IPResolver
	client *http.Client
	timeout time.Duration
}

func NewWebhookSender(resolver IPResolver) *WebhookSender {
	if resolver == nil { resolver = systemIPResolver{} }
	s := &WebhookSender{resolver: resolver, timeout: 10 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2: true,
		DialContext: s.dialContext,
	}
	s.client = &http.Client{
		Transport: transport,
		Timeout: s.timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return s
}

func ValidateWebhookURL(raw string) (*url.URL, error) {

	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil { return nil, PermanentError{Err: errors.New("invalid webhook URL")} }
	if u.Scheme != "https" || u.Host == "" || u.User != nil || u.Opaque != "" ||
		u.Fragment != "" || u.RawQuery != "" || strings.ContainsAny(raw, "\r\n") {
		return nil, PermanentError{Err: errors.New("webhook URL must be a plain HTTPS URL without credentials, query, or fragment")}
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, PermanentError{Err: errors.New("webhook hostname is not allowed")}
	}
	port := u.Port()
	if port != "" && port != "443" {
		return nil, PermanentError{Err: errors.New("webhook port must be 443")}
	}
	if strings.Contains(u.Host, "%") {
		return nil, PermanentError{Err: errors.New("scoped IP addresses are not allowed")}
	}
	u.Host = host
	if port != "" { u.Host = net.JoinHostPort(host, port) } else if ip, parseErr := netip.ParseAddr(host); parseErr == nil && ip.Is6() { u.Host = "[" + host + "]" }
	return u, nil
}

// validateWebhookURL remains as an internal compatibility wrapper for package tests.
func validateWebhookURL(raw string) (*url.URL, error) { return ValidateWebhookURL(raw) }

var blockedWebhookPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2001:db8::/32"),
}

func isPublicWebhookIP(ip netip.Addr) bool {
	if !ip.IsValid() { return false }
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, prefix := range blockedWebhookPrefixes {
		if prefix.Contains(ip) { return false }
	}
	return true
}

func (s *WebhookSender) resolvePublic(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		if !isPublicWebhookIP(ip) { return nil, PermanentError{Err: errors.New("webhook destination IP is not public")} }
		return []netip.Addr{ip}, nil
	}
	ips, err := s.resolver.LookupNetIP(ctx, "ip", host)
	if err != nil { return nil, fmt.Errorf("resolve webhook destination: %w", err) }
	if len(ips) == 0 { return nil, errors.New("webhook hostname resolved to no addresses") }
	for _, ip := range ips {
		if !isPublicWebhookIP(ip) {
			return nil, PermanentError{Err: errors.New("webhook hostname resolves to a non-public address")}
		}
	}
	return ips, nil
}

func (s *WebhookSender) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil { return nil, err }
	if port != "443" { return nil, PermanentError{Err: errors.New("webhook port must be 443")} }
	ips, err := s.resolvePublic(ctx, host)
	if err != nil { return nil, err }
	dialer := net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	var lastErr error
	for _, ip := range ips {
		conn, dialErr := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
		if dialErr == nil { return conn, nil }
		lastErr = dialErr
	}
	return nil, fmt.Errorf("connect to webhook destination: %w", lastErr)
}

func webhookSignature(secret, timestamp, eventID string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	// Bind the stable event ID as well as the timestamp and exact payload so
	// an intermediary cannot substitute the event identifier independently.
	_, _ = mac.Write([]byte(timestamp + "." + eventID + "."))
	_, _ = mac.Write(payload)
	return "v1=" + hex.EncodeToString(mac.Sum(nil))
}

func (s *WebhookSender) Send(ctx context.Context, endpoint, secret, eventID string, payload []byte) error {
	if len(secret) < 32 { return PermanentError{Err: errors.New("webhook signing secret must contain at least 32 bytes")} }
	if len(payload) == 0 || len(payload) > maxWebhookBody { return PermanentError{Err: errors.New("webhook payload size is invalid")} }
	if strings.TrimSpace(eventID) == "" || strings.ContainsAny(eventID, "\r\n") {
		return PermanentError{Err: errors.New("webhook event ID is invalid")}
	}
	u, err := ValidateWebhookURL(endpoint)
	if err != nil { return err }
	if _, err := s.resolvePublic(ctx, u.Hostname()); err != nil { return err }

	timestamp := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	signature := webhookSignature(secret, timestamp, eventID, payload)

	requestCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil { return PermanentError{Err: errors.New("invalid webhook request")} }
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Netcore-Webhooks/1.0")
	req.Header.Set("X-Netcore-Event-ID", eventID)
	req.Header.Set("X-Netcore-Timestamp", timestamp)
	req.Header.Set("X-Netcore-Signature", signature)
	resp, err := s.client.Do(req)
	if err != nil { return fmt.Errorf("deliver webhook: %w", err) }
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxWebhookResponse+1))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 { return nil }
	if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return fmt.Errorf("webhook endpoint returned retryable HTTP status %d", resp.StatusCode)
	}
	return PermanentError{Err: fmt.Errorf("webhook endpoint returned permanent HTTP status %d", resp.StatusCode)}
}
