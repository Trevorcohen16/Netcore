package httpapi

import (
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestValidateWebhookEvents(t *testing.T) {
	tests := []struct {
		name string
		input []string
		want []string
		wantErr bool
	}{
		{name: "defaults to supported incident events", want: []string{"incident.created", "incident.recovered"}},
		{name: "trims whitespace before persistence", input: []string{" incident.created ", "incident.recovered"}, want: []string{"incident.created", "incident.recovered"}},
		{name: "accepts one supported event", input: []string{"incident.created"}, want: []string{"incident.created"}},
		{name: "rejects unknown event", input: []string{"device.created"}, wantErr: true},
		{name: "rejects duplicate after normalization", input: []string{"incident.created", " incident.created "}, wantErr: true},
		{name: "rejects more than supported event count", input: []string{"incident.created", "incident.recovered", "incident.created"}, wantErr: true},
		{name: "rejects empty string", input: []string{""}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := validateWebhookEvents(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateWebhookEvents() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("validateWebhookEvents() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestWebhookEncryptionUnavailableFailsClosed(t *testing.T) {
	server := &Server{}
	recorder := httptest.NewRecorder()
	if server.webhookEncryptionReady(recorder) {
		t.Fatal("webhook encryption must not be considered ready without a keyring")
	}
	if recorder.Code != 503 {
		t.Fatalf("missing encryption key should return 503, got %d", recorder.Code)
	}
	if got := recorder.Body.String(); got == "" {
		t.Fatal("missing encryption key should return a safe error response")
	}
}
