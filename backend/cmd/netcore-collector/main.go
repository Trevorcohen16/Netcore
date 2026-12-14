package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const agentVersion = "0.1.0"

type config struct {
	apiURL string
	credential string
	credentialVersion int64
}

type desiredState struct {
	ConfigVersion int64 `json:"config_version"`
	PollIntervalSeconds int `json:"poll_interval_seconds"`
	CheckTimeoutSeconds int `json:"check_timeout_seconds"`
	ICMPPackets int `json:"icmp_packets"`
	Targets []target `json:"targets"`
	GeneratedAt time.Time `json:"generated_at"`
}

type target struct {
	DeviceID string `json:"device_id"`
	Name string `json:"name"`
	Address string `json:"address"`
	DeviceType string `json:"device_type"`
}

type apiClient struct {
	baseURL string
	credential string
	credentialVersion int64
	http *http.Client
}

func loadConfig() (config, error) {
	cfg := config{
		apiURL: strings.TrimRight(strings.TrimSpace(os.Getenv("NETCORE_API_URL")), "/"),
		credential: strings.TrimSpace(os.Getenv("NETCORE_COLLECTOR_CREDENTIAL")),
	}
	version, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("NETCORE_COLLECTOR_CREDENTIAL_VERSION")), 10, 64)
	if err != nil || version < 1 {
		return config{}, errors.New("NETCORE_COLLECTOR_CREDENTIAL_VERSION must be a positive integer")
	}
	cfg.credentialVersion = version
	parsed, err := url.Parse(cfg.apiURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Hostname() != "localhost" && net.ParseIP(parsed.Hostname()) == nil) {
		return config{}, errors.New("NETCORE_API_URL must be an HTTPS URL (HTTP is allowed only for localhost or a literal IP during development)")
	}
	if parsed.Scheme != "https" && parsed.Hostname() != "localhost" && parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "::1" {
		return config{}, errors.New("refusing to send collector credentials over non-HTTPS transport")
	}
	if len(cfg.credential) != 64 {
		return config{}, errors.New("NETCORE_COLLECTOR_CREDENTIAL must be the 64-character enrollment credential")
	}
	if _, err := hex.DecodeString(cfg.credential); err != nil {
		return config{}, errors.New("NETCORE_COLLECTOR_CREDENTIAL must be hexadecimal")
	}
	return cfg, nil
}

func newAPIClient(cfg config) *apiClient {
	return &apiClient{
		baseURL: cfg.apiURL,
		credential: cfg.credential,
		credentialVersion: cfg.credentialVersion,
		http: &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *apiClient) request(ctx context.Context, method, path string, body any, output any) error {
	var payload []byte
	var err error
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil { return fmt.Errorf("encode request: %w", err) }
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(payload))
	if err != nil { return err }
	if body != nil { req.Header.Set("Content-Type", "application/json") }
	nonceBytes := make([]byte, 24)
	if _, err := rand.Read(nonceBytes); err != nil { return fmt.Errorf("generate request nonce: %w", err) }
	req.Header.Set("Authorization", "Bearer "+c.credential)
	req.Header.Set("X-Netcore-Credential-Version", strconv.FormatInt(c.credentialVersion, 10))
	req.Header.Set("X-Netcore-Timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	req.Header.Set("X-Netcore-Nonce", hex.EncodeToString(nonceBytes))
	key, err := hex.DecodeString(c.credential)
	if err != nil { return errors.New("collector credential is not valid hexadecimal") }
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(method+"\\n"+req.URL.EscapedPath()+"\\n"+req.Header.Get("X-Netcore-Timestamp")+"\\n"+req.Header.Get("X-Netcore-Nonce")+"\\n"))
	_, _ = mac.Write(payload)
	req.Header.Set("X-Netcore-Signature", hex.EncodeToString(mac.Sum(nil)))
	resp, err := c.http.Do(req)
	if err != nil { return fmt.Errorf("Netcore API request: %w", err) }
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Netcore API returned HTTP %d", resp.StatusCode)
	}
	if output != nil {
		if err := json.NewDecoder(resp.Body).Decode(output); err != nil { return fmt.Errorf("decode API response: %w", err) }
	}
	return nil
}

func (c *apiClient) desiredState(ctx context.Context) (desiredState, error) {
	var state desiredState
	err := c.request(ctx, http.MethodGet, "/api/v1/collector/desired-state", nil, &state)
	if err != nil { return state, err }
	if state.ConfigVersion != 1 { return state, fmt.Errorf("unsupported desired-state config version %d", state.ConfigVersion) }
	if state.PollIntervalSeconds < 5 || state.PollIntervalSeconds > 3600 {
		return state, fmt.Errorf("server returned unsafe poll interval %d seconds", state.PollIntervalSeconds)
	}
	if state.CheckTimeoutSeconds < 1 || state.CheckTimeoutSeconds > 30 || state.ICMPPackets < 1 || state.ICMPPackets > 10 {
		return state, errors.New("server returned invalid monitoring limits")
	}
	if len(state.Targets) > 500 { return state, errors.New("server returned more than 500 monitoring targets") }
	for _, item := range state.Targets {
		ip := net.ParseIP(item.Address)
		if item.DeviceID == "" || ip == nil { return state, errors.New("server returned a target with an invalid ID or IP address") }
	}
	return state, nil
}

func (c *apiClient) heartbeat(ctx context.Context) error {
	return c.request(ctx, http.MethodPost, "/api/v1/collector/heartbeat", map[string]string{"agent_version": agentVersion}, nil)
}

func run(ctx context.Context, c *apiClient) error {
	backoff := 5 * time.Second
	for {
		state, err := c.desiredState(ctx)
		if err != nil {
			log.Printf("desired-state sync failed: %v", err)
			if !wait(ctx, backoff) { return nil }
			if backoff < time.Minute { backoff *= 2 }
			continue
		}
		backoff = 5 * time.Second
		if err := c.heartbeat(ctx); err != nil {
			log.Printf("heartbeat failed: %v", err)
		} else {
			log.Printf("connected; config version=%d assigned_targets=%d", state.ConfigVersion, len(state.Targets))
		}
		// Polling and telemetry transmission are intentionally not enabled until
		// the server-side signed measurement-ingestion contract is implemented.
		if !wait(ctx, time.Duration(state.PollIntervalSeconds)*time.Second) { return nil }
	}
}

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done(): return false
	case <-timer.C: return true
	}
}

func main() {
	cfg, err := loadConfig()
	if err != nil { log.Fatal(err) }
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("Netcore Collector %s starting", agentVersion)
	if err := run(ctx, newAPIClient(cfg)); err != nil { log.Fatal(err) }
	log.Print("Netcore Collector stopped")
}
