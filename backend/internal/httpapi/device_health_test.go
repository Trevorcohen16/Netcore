package httpapi

import (
	"testing"
	"time"
)

func TestClassifyDeviceHealth(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	fresh := now.Add(-30 * time.Second)
	stale := now.Add(-2 * time.Minute)
	highLatency := 300.0
	tests := []struct {
		name string
		result string
		observed *time.Time
		timeouts int64
		loss float64
		latency *float64
		wantStatus string
		wantReason string
	}{
		{name:"no measurements", wantStatus:"unknown", wantReason:"no_recent_measurements"},
		{name:"stale measurements", result:"success", observed:&stale, wantStatus:"unknown", wantReason:"measurements_stale"},
		{name:"healthy", result:"success", observed:&fresh, wantStatus:"online", wantReason:"checks_healthy"},
		{name:"three consecutive timeouts", result:"timeout", observed:&fresh, timeouts:3, wantStatus:"unreachable", wantReason:"consecutive_timeouts"},
		{name:"intermittent timeout", result:"timeout", observed:&fresh, timeouts:1, wantStatus:"degraded", wantReason:"recent_timeout"},
		{name:"high packet loss", result:"success", observed:&fresh, loss:25, wantStatus:"degraded", wantReason:"high_packet_loss"},
		{name:"high latency", result:"success", observed:&fresh, latency:&highLatency, wantStatus:"degraded", wantReason:"high_latency"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyDeviceHealth(tt.result, tt.observed, tt.timeouts, tt.loss, tt.latency, now)
			if got.Status != tt.wantStatus || got.Reason != tt.wantReason {
				t.Fatalf("got status=%q reason=%q, want status=%q reason=%q", got.Status, got.Reason, tt.wantStatus, tt.wantReason)
			}
		})
	}
}

func TestClassifyDeviceHealthRejectsFutureObservation(t *testing.T) {
	now := time.Now().UTC()
	future := now.Add(3 * time.Minute)
	got := classifyDeviceHealth("success", &future, 0, 0, nil, now)
	if got.Status != "unknown" || got.Reason != "measurements_stale" {
		t.Fatalf("future observation should be unknown, got %+v", got)
	}
}
