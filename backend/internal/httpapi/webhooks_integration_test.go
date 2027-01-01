package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Trevorcohen16/Netcore/backend/internal/notification"
	"github.com/Trevorcohen16/Netcore/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestWebhookEndpointManagementPostgres(t *testing.T) {
	databaseURL := os.Getenv("NETCORE_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("NETCORE_TEST_DATABASE_URL is not set; skipping PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := migrations.Apply(ctx, pool); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	suffixBytes := make([]byte, 8)
	if _, err := rand.Read(suffixBytes); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(suffixBytes)
	createUser := func(email, name string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, "INSERT INTO users(email,display_name) VALUES($1,$2) RETURNING id::text", email+"-"+suffix+"@example.test", name).Scan(&id); err != nil {
			t.Fatalf("create user: %v", err)
		}
		return id
	}
	ownerID := createUser("webhook-owner", "Webhook Owner")
	adminID := createUser("webhook-admin", "Webhook Admin")
	var orgA, orgB string
	if err := pool.QueryRow(ctx, "INSERT INTO organizations(name,slug) VALUES('Webhook Tenant A',$1) RETURNING id::text", "webhook-a-"+suffix).Scan(&orgA); err != nil {
		t.Fatalf("create organization A: %v", err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO organizations(name,slug) VALUES('Webhook Tenant B',$1) RETURNING id::text", "webhook-b-"+suffix).Scan(&orgB); err != nil {
		t.Fatalf("create organization B: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM organizations WHERE id=$1 OR id=$2", orgA, orgB)
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM users WHERE id=$1 OR id=$2", ownerID, adminID)
	})
	if _, err := pool.Exec(ctx, "INSERT INTO organization_memberships(organization_id,user_id,role) VALUES($1,$2,'owner'),($1,$3,'admin')", orgA, ownerID, adminID); err != nil {
		t.Fatalf("create memberships: %v", err)
	}

	makeSession := func(userID string) string {
		t.Helper()
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			t.Fatal(err)
		}
		token := hex.EncodeToString(raw)
		hash := sha256.Sum256([]byte(token))
		if _, err := pool.Exec(ctx, "INSERT INTO user_sessions(user_id,token_hash,expires_at) VALUES($1,$2,$3)", userID, hash[:], time.Now().Add(time.Hour)); err != nil {
			t.Fatalf("create session: %v", err)
		}
		return token
	}
	ownerToken := makeSession(ownerID)
	adminToken := makeSession(adminID)

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	t.Setenv("NETCORE_WEBHOOK_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(key))
	t.Setenv("NETCORE_WEBHOOK_ENCRYPTION_KEY_ID", "integration-test")
	t.Setenv("NETCORE_ENV", "test")
	cipher, err := notification.NewSecretCipher(base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	handler := New(pool)
	request := func(token, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	created := request(ownerToken, http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/webhooks", orgA),
		`{"label":"Primary alerts","url":"https://hooks.example.com/netcore","events":[" incident.created ","incident.recovered"]}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("owner should create endpoint: status=%d body=%s", created.Code, created.Body.String())
	}
	if created.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("one-time secret response must not be cacheable: %q", created.Header().Get("Cache-Control"))
	}
	var createdPayload struct {
		Endpoint struct {
			ID string `json:"id"`
			Events []string `json:"events"`
		} `json:"endpoint"`
		Secret string `json:"signing_secret"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &createdPayload); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if createdPayload.Endpoint.ID == "" || createdPayload.Secret == "" {
		t.Fatalf("create response must include endpoint ID and one-time secret: %+v", createdPayload)
	}
	if strings.Join(createdPayload.Endpoint.Events, ",") != "incident.created,incident.recovered" {
		t.Fatalf("events should be normalized before persistence: %+v", createdPayload.Endpoint.Events)
	}
	endpointID := createdPayload.Endpoint.ID
	var envelope []byte
	var keyID string
	if err := pool.QueryRow(ctx, "SELECT encrypted_secret,encryption_key_id FROM notification_webhook_endpoints WHERE organization_id=$1 AND id=$2", orgA, endpointID).Scan(&envelope, &keyID); err != nil {
		t.Fatalf("read encrypted endpoint secret: %v", err)
	}
	if string(envelope) == createdPayload.Secret || len(envelope) < 29 || keyID != "integration-test" {
		t.Fatalf("secret should be encrypted with configured key ID; envelope_len=%d key_id=%q", len(envelope), keyID)
	}
	decrypted, err := cipher.Decrypt(envelope, orgA+":"+endpointID)
	if err != nil || decrypted != createdPayload.Secret {
		t.Fatalf("stored endpoint secret should decrypt only in its tenant context: err=%v", err)
	}
	if _, err := cipher.Decrypt(envelope, orgB+":"+endpointID); err == nil {
		t.Fatal("endpoint secret must be bound to its organization")
	}

	listed := request(ownerToken, http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/webhooks", orgA), "")
	if listed.Code != http.StatusOK {
		t.Fatalf("owner should list endpoints: status=%d body=%s", listed.Code, listed.Body.String())
	}
	if strings.Contains(listed.Body.String(), createdPayload.Secret) || strings.Contains(listed.Body.String(), "signing_secret") {
		t.Fatal("list endpoint response must never expose signing secrets")
	}
	adminCreate := request(adminToken, http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/webhooks", orgA),
		`{"label":"Admin attempt","url":"https://hooks.example.com/admin"}`)
	if adminCreate.Code != http.StatusForbidden {
		t.Fatalf("admin must not manage owner-only webhooks: status=%d body=%s", adminCreate.Code, adminCreate.Body.String())
	}
	crossTenantList := request(ownerToken, http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/webhooks", orgB), "")
	if crossTenantList.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant access should be concealed as 404: status=%d body=%s", crossTenantList.Code, crossTenantList.Body.String())
	}

	rotated := request(ownerToken, http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/webhooks/%s/rotate-secret", orgA, endpointID), "")
	if rotated.Code != http.StatusOK {
		t.Fatalf("owner should rotate endpoint secret: status=%d body=%s", rotated.Code, rotated.Body.String())
	}
	var rotatedPayload struct {
		Secret string `json:"signing_secret"`
	}
	if err := json.Unmarshal(rotated.Body.Bytes(), &rotatedPayload); err != nil || rotatedPayload.Secret == "" || rotatedPayload.Secret == createdPayload.Secret {
		t.Fatalf("rotation must return a new one-time secret: %+v err=%v", rotatedPayload, err)
	}
	var rotatedEnvelope []byte
	if err := pool.QueryRow(ctx, "SELECT encrypted_secret FROM notification_webhook_endpoints WHERE organization_id=$1 AND id=$2", orgA, endpointID).Scan(&rotatedEnvelope); err != nil {
		t.Fatal(err)
	}
	rotatedPlaintext, err := cipher.Decrypt(rotatedEnvelope, orgA+":"+endpointID)
	if err != nil || rotatedPlaintext != rotatedPayload.Secret {
		t.Fatalf("rotated secret must replace the old encrypted value: err=%v", err)
	}

	revoked := request(ownerToken, http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/webhooks/%s/revoke", orgA, endpointID), "")
	if revoked.Code != http.StatusNoContent {
		t.Fatalf("owner should revoke endpoint: status=%d body=%s", revoked.Code, revoked.Body.String())
	}
	var enabled bool
	var clearedEnvelope []byte
	if err := pool.QueryRow(ctx, "SELECT enabled,encrypted_secret FROM notification_webhook_endpoints WHERE organization_id=$1 AND id=$2", orgA, endpointID).Scan(&enabled, &clearedEnvelope); err != nil {
		t.Fatal(err)
	}
	if enabled || len(clearedEnvelope) != 0 {
		t.Fatalf("revocation must disable endpoint and clear encrypted secret: enabled=%v envelope_len=%d", enabled, len(clearedEnvelope))
	}
	var auditCount int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM notification_webhook_audit_events WHERE organization_id=$1 AND endpoint_id=$2", orgA, endpointID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 3 {
		t.Fatalf("create, rotate, revoke should produce three audit events; got %d", auditCount)
	}
}
