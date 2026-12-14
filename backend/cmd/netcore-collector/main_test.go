package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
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
