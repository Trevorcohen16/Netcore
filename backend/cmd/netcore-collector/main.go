package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	mathrand "math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

const (
	agentVersion       = "0.2.0"
	maxProbeConcurrency = 20
	measurementBatchSize = 100
)

type config struct {
	apiURL            string
	credential        string
	credentialVersion int64
}

type desiredState struct {
	ConfigVersion       int64    `json:"config_version"`
	PollIntervalSeconds int      `json:"poll_interval_seconds"`
	CheckTimeoutSeconds int      `json:"check_timeout_seconds"`
	ICMPPackets         int      `json:"icmp_packets"`
	Targets             []target `json:"targets"`
	GeneratedAt         time.Time `json:"generated_at"`
}

type target struct {
	DeviceID   string `json:"device_id"`
	Name       string `json:"name"`
	Address    string `json:"address"`
	DeviceType string `json:"device_type"`
}

type measurement struct {
	MeasurementID  string   `json:"measurement_id"`
	DeviceID       string   `json:"device_id"`
	CheckType      string   `json:"check_type"`
	Result         string   `json:"result"`
	ObservedAt     time.Time `json:"observed_at"`
	LatencyMS      *float64 `json:"latency_ms,omitempty"`
	PacketsSent    int      `json:"packets_sent"`
	PacketsReceived int     `json:"packets_received"`
	ConfigVersion  int64    `json:"config_version"`
}

type measurementBatch struct {
	Measurements []measurement `json:"measurements"`
}

type apiClient struct {
	baseURL            string
	credential         string
	credentialVersion  int64
	http               *http.Client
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
		http: &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *apiClient) request(ctx context.Context, method, path string, body any, output any) error {
	var payload []byte
	var err error
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	nonceBytes := make([]byte, 24)
	if _, err := rand.Read(nonceBytes); err != nil {
		return fmt.Errorf("generate request nonce: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.credential)
	req.Header.Set("X-Netcore-Credential-Version", strconv.FormatInt(c.credentialVersion, 10))
	req.Header.Set("X-Netcore-Timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	req.Header.Set("X-Netcore-Nonce", hex.EncodeToString(nonceBytes))
	key, err := hex.DecodeString(c.credential)
	if err != nil {
		return errors.New("collector credential is not valid hexadecimal")
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(method + "\n" + req.URL.EscapedPath() + "\n" + req.Header.Get("X-Netcore-Timestamp") + "\n" + req.Header.Get("X-Netcore-Nonce") + "\n"))
	_, _ = mac.Write(payload)
	req.Header.Set("X-Netcore-Signature", hex.EncodeToString(mac.Sum(nil)))

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("Netcore API request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Netcore API returned HTTP %d", resp.StatusCode)
	}
	if output != nil {
		if err := json.NewDecoder(resp.Body).Decode(output); err != nil {
			return fmt.Errorf("decode API response: %w", err)
		}
	}
	return nil
}

func (c *apiClient) desiredState(ctx context.Context) (desiredState, error) {
	var state desiredState
	err := c.request(ctx, http.MethodGet, "/api/v1/collector/desired-state", nil, &state)
	if err != nil {
		return state, err
	}
	if state.ConfigVersion != 1 {
		return state, fmt.Errorf("unsupported desired-state config version %d", state.ConfigVersion)
	}
	if state.PollIntervalSeconds < 5 || state.PollIntervalSeconds > 3600 {
		return state, fmt.Errorf("server returned unsafe poll interval %d seconds", state.PollIntervalSeconds)
	}
	if state.CheckTimeoutSeconds < 1 || state.CheckTimeoutSeconds > 30 || state.ICMPPackets < 1 || state.ICMPPackets > 10 {
		return state, errors.New("server returned invalid monitoring limits")
	}
	if len(state.Targets) > 500 {
		return state, errors.New("server returned more than 500 monitoring targets")
	}
	for _, item := range state.Targets {
		if item.DeviceID == "" || net.ParseIP(item.Address) == nil {
			return state, errors.New("server returned a target with an invalid ID or IP address")
		}
	}
	return state, nil
}

func (c *apiClient) heartbeat(ctx context.Context) error {
	return c.request(ctx, http.MethodPost, "/api/v1/collector/heartbeat", map[string]string{"agent_version": agentVersion}, nil)
}

func (c *apiClient) submitMeasurements(ctx context.Context, items []measurement) error {
	for start := 0; start < len(items); start += measurementBatchSize {
		end := start + measurementBatchSize
		if end > len(items) {
			end = len(items)
		}
		batch := measurementBatch{Measurements: items[start:end]}
		var lastErr error
		for attempt := 0; attempt < 3; attempt++ {
			var response struct {
				Accepted   int `json:"accepted"`
				Duplicates int `json:"duplicates"`
			}
			lastErr = c.request(ctx, http.MethodPost, "/api/v1/collector/measurements", batch, &response)
			if lastErr == nil {
				log.Printf("measurement batch delivered: accepted=%d duplicates=%d", response.Accepted, response.Duplicates)
				break
			}
			if attempt < 2 && !wait(ctx, time.Duration(attempt+1)*time.Second) {
				return ctx.Err()
			}
		}
		if lastErr != nil {
			return fmt.Errorf("submit measurement batch: %w", lastErr)
		}
	}
	return nil
}

func newMeasurementID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(id[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}

func probeICMP(ctx context.Context, address string, packets int, timeout time.Duration) (int, *float64, error) {
	ip := net.ParseIP(address)
	if ip == nil {
		return 0, nil, errors.New("target is not a literal IP address")
	}
	network := "udp4"
	localAddress := "0.0.0.0"
	protocol := 1
	var requestType icmp.Type = ipv4.ICMPTypeEcho
	var replyType icmp.Type = ipv4.ICMPTypeEchoReply
	if ip.To4() == nil {
		network = "udp6"
		localAddress = "::"
		protocol = 58
		requestType = ipv6.ICMPTypeEchoRequest
		replyType = ipv6.ICMPTypeEchoReply
	}
	conn, err := icmp.ListenPacket(network, localAddress)
	if err != nil {
		return 0, nil, fmt.Errorf("open unprivileged ICMP socket: %w", err)
	}
	defer conn.Close()
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-finished:
		}
	}()

	deadline := time.Now().Add(timeout)
	if err := conn.SetDeadline(deadline); err != nil {
		return 0, nil, fmt.Errorf("set ICMP deadline: %w", err)
	}
	identifier := os.Getpid() & 0xffff
	sentAt := make(map[int]time.Time, packets)
	for sequence := 1; sequence <= packets; sequence++ {
		if err := ctx.Err(); err != nil {
			return 0, nil, err
		}
		message := icmp.Message{
			Type: requestType,
			Code: 0,
			Body: &icmp.Echo{ID: identifier, Seq: sequence, Data: []byte("netcore-monitor")},
		}
		payload, err := message.Marshal(nil)
		if err != nil {
			return 0, nil, fmt.Errorf("encode ICMP echo: %w", err)
		}
		sentAt[sequence] = time.Now()
		if _, err := conn.WriteTo(payload, &net.IPAddr{IP: ip}); err != nil {
			return 0, nil, fmt.Errorf("send ICMP echo: %w", err)
		}
	}

	received := 0
	var totalLatency time.Duration
	buffer := make([]byte, 1500)
	for received < packets {
		if err := ctx.Err(); err != nil {
			return received, nil, err
		}
		n, peer, err := conn.ReadFrom(buffer)
		if err != nil {
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				break
			}
			return received, nil, fmt.Errorf("receive ICMP reply: %w", err)
		}
		peerHost, _, splitErr := net.SplitHostPort(peer.String())
		if splitErr != nil {
			peerHost = peer.String()
		}
		peerIP := net.ParseIP(strings.Trim(peerHost, "[]"))
		if peerIP == nil || !peerIP.Equal(ip) {
			continue
		}
		reply, err := icmp.ParseMessage(protocol, buffer[:n])
		if err != nil || reply.Type != replyType {
			continue
		}
		echo, ok := reply.Body.(*icmp.Echo)
		if !ok {
			continue
		}
		if _, expected := sentAt[echo.Seq]; !expected {
			continue
		}
		sentTime, exists := sentAt[echo.Seq]
		if !exists {
			continue
		}
		delete(sentAt, echo.Seq)
		received++
		totalLatency += time.Since(sentTime)
	}

	if received == 0 {
		return 0, nil, nil
	}
	averageMS := float64(totalLatency.Microseconds()) / 1000 / float64(received)
	if math.IsNaN(averageMS) || math.IsInf(averageMS, 0) {
		return received, nil, errors.New("ICMP latency calculation was invalid")
	}
	return received, &averageMS, nil
}


func checkTarget(ctx context.Context, item target, state desiredState) (measurement, error) {
	id, err := newMeasurementID()
	if err != nil {
		return measurement{}, fmt.Errorf("create measurement ID: %w", err)
	}
	received, latency, err := probeICMP(ctx, item.Address, state.ICMPPackets, time.Duration(state.CheckTimeoutSeconds)*time.Second)
	if err != nil {
		return measurement{}, err
	}
	result := "timeout"
	if received > 0 {
		result = "success"
	}
	return measurement{
		MeasurementID: id,
		DeviceID: item.DeviceID,
		CheckType: "icmp",
		Result: result,
		ObservedAt: time.Now().UTC(),
		LatencyMS: latency,
		PacketsSent: state.ICMPPackets,
		PacketsReceived: received,
		ConfigVersion: state.ConfigVersion,
	}, nil
}

func collectMeasurements(ctx context.Context, state desiredState) []measurement {
	if len(state.Targets) == 0 {
		return nil
	}
	workerCount := maxProbeConcurrency
	if len(state.Targets) < workerCount {
		workerCount = len(state.Targets)
	}
	jobs := make(chan target)
	results := make(chan measurement, len(state.Targets))
	var workers sync.WaitGroup
	for i := 0; i < workerCount; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for item := range jobs {
				result, err := checkTarget(ctx, item, state)
				if err != nil {
					if ctx.Err() == nil {
						log.Printf("ICMP check failed for device %s (%s): %v", item.DeviceID, item.Address, err)
					}
					continue
				}
				results <- result
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, item := range state.Targets {
			select {
			case <-ctx.Done():
				return
			case jobs <- item:
			}
		}
	}()
	go func() {
		workers.Wait()
		close(results)
	}()
	measurements := make([]measurement, 0, len(state.Targets))
	for item := range results {
		measurements = append(measurements, item)
	}
	return measurements
}

func run(ctx context.Context, c *apiClient) error {
	backoff := 5 * time.Second
	for {
		state, err := c.desiredState(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log.Printf("desired-state sync failed: %v", err)
			if !wait(ctx, backoff) {
				return nil
			}
			if backoff < time.Minute {
				backoff *= 2
			}
			continue
		}
		backoff = 5 * time.Second
		if err := c.heartbeat(ctx); err != nil {
			log.Printf("heartbeat failed: %v", err)
		}
		if len(state.Targets) > 0 {
			log.Printf("running ICMP checks: config_version=%d assigned_targets=%d concurrency=%d", state.ConfigVersion, len(state.Targets), maxProbeConcurrency)
			items := collectMeasurements(ctx, state)
			if ctx.Err() != nil {
				return nil
			}
			if len(items) > 0 {
				if err := c.submitMeasurements(ctx, items); err != nil {
					log.Printf("measurement delivery failed; the next poll will collect fresh observations: %v", err)
				}
			}
		} else {
			log.Print("connected; no enabled devices are assigned to this collector")
		}
		interval := time.Duration(state.PollIntervalSeconds) * time.Second
		jitter := time.Duration(mathrand.Int63n(int64(interval / 10)))
		if !wait(ctx, interval+jitter) {
			return nil
		}
	}
}

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("Netcore Collector %s starting", agentVersion)
	if err := run(ctx, newAPIClient(cfg)); err != nil {
		log.Fatal(err)
	}
	log.Print("Netcore Collector stopped")
}

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
