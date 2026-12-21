package notification

import (
	"testing"
	"time"
)

func TestWebhookBackoffIsBounded(t *testing.T) {
	for attempt:=1;attempt<20;attempt++ {
		delay:=webhookBackoff(attempt)
		if delay<4*time.Second || delay>36*time.Minute {
			t.Fatalf("attempt %d produced out-of-range delay %s",attempt,delay)
		}
	}
}

func TestWebhookBackoffGrowsBeforeCap(t *testing.T) {
	first:=webhookBackoff(1)
	later:=webhookBackoff(4)
	if later<=first {
		t.Fatalf("expected later retry delay %s to exceed first delay %s",later,first)
	}
}
