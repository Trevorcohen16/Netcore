package notification

import (
	"encoding/json"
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

func TestBuildWebhookPayloadMatchesInitialDispatchEnvelope(t *testing.T) {
	event := Event{
		ID: "outbox-event-123",
		OrganizationID: "organization-456",
		Type: "incident.created",
		AggregateID: "incident-789",
		Payload: []byte(`{"title":"Core router unreachable","severity":"critical","status":"open"}`),
	}
	payload, err := buildWebhookPayload(event)
	if err != nil { t.Fatalf("build webhook payload: %v", err) }
	var got struct {
		ID string `json:"id"`
		Type string `json:"type"`
		OrganizationID string `json:"organization_id"`
		IncidentID string `json:"incident_id"`
		Data struct {
			Title string `json:"title"`
			Severity string `json:"severity"`
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &got); err != nil { t.Fatalf("decode webhook payload: %v", err) }
	if got.ID != event.ID || got.Type != event.Type || got.OrganizationID != event.OrganizationID || got.IncidentID != event.AggregateID || got.Data.Title != "Core router unreachable" || got.Data.Severity != "critical" || got.Data.Status != "open" {
		t.Fatalf("unexpected webhook envelope: %+v", got)
	}
}

func TestBuildWebhookPayloadRejectsInvalidIncidentPayload(t *testing.T) {
	for _, payload := range [][]byte{nil, []byte(`{}`), []byte(`{"title":`)} {
		_, err := buildWebhookPayload(Event{ID: "event", OrganizationID: "org", Type: "incident.created", AggregateID: "incident", Payload: payload})
		if err == nil { t.Errorf("expected invalid payload rejection for %q", payload) }
	}
}