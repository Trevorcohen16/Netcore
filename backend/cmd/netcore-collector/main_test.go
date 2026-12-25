package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDesiredStateRejectsUnsupportedVersion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"config_version":2,"poll_interval_seconds":30,"check_timeout_seconds":2,"icmp_packets":3,"targets":[]}`)
	}))
	defer server.Close()
	client := &apiClient{baseURL:server.URL, credential:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", credentialVersion:1, http:server.Client()}
	if _, err := client.desiredState(context.Background()); err == nil {
		t.Fatal("expected unsupported config version to be rejected")
	}
}

func TestDesiredStateRejectsHostnameTarget(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"config_version":1,"poll_interval_seconds":30,"check_timeout_seconds":2,"icmp_packets":3,"targets":[{"device_id":"device-1","address":"router.local"}]}`)
	}))
	defer server.Close()
	client := &apiClient{baseURL:server.URL, credential:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", credentialVersion:1, http:server.Client()}
	if _, err := client.desiredState(context.Background()); err == nil {
		t.Fatal("expected hostname target to be rejected")
	}
}

func TestDesiredStateAcceptsAssignedLiteralIP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"config_version":1,"poll_interval_seconds":30,"check_timeout_seconds":2,"icmp_packets":3,"targets":[{"device_id":"device-1","address":"192.0.2.10"}]}`)
	}))
	defer server.Close()
	client := &apiClient{baseURL:server.URL, credential:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", credentialVersion:1, http:server.Client()}
	state, err := client.desiredState(context.Background())
	if err != nil { t.Fatalf("valid desired state rejected: %v", err) }
	if len(state.Targets) != 1 || state.Targets[0].Address != "192.0.2.10" {
		t.Fatalf("unexpected targets: %+v", state.Targets)
	}
}

func TestNewMeasurementIDIsUUIDv4(t *testing.T) {
	id, err := newMeasurementID()
	if err != nil {
		t.Fatalf("generate measurement ID: %v", err)
	}
	if len(id) != 36 || id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
		t.Fatalf("measurement ID is not UUID-shaped: %q", id)
	}
	raw, err := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
	if err != nil || len(raw) != 16 {
		t.Fatalf("measurement ID is not valid hexadecimal UUID data: %q", id)
	}
	if raw[6]>>4 != 4 || raw[8]>>6 != 2 {
		t.Fatalf("measurement ID must use UUID v4 and RFC 4122 variant bits: %q", id)
	}
}

func TestProbeICMPRejectsHostnames(t *testing.T) {
	if _, _, err := probeICMP(context.Background(), "router.local", 3, 2*time.Second); err == nil {
		t.Fatal("expected hostname target to be rejected without DNS resolution")
	}
}

func TestCollectMeasurementsWithNoTargets(t *testing.T) {
	state := desiredState{ConfigVersion: 1, Targets: nil}
	if got := collectMeasurements(context.Background(), state); len(got) != 0 {
		t.Fatalf("expected no measurements for an empty target list, got %d", len(got))
	}
}
