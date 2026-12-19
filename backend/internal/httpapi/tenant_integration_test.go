package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Trevorcohen16/Netcore/backend/migrations"
	"github.com/Trevorcohen16/Netcore/backend/internal/notification"
	"github.com/jackc/pgx/v5/pgxpool"
)

// This test uses an explicitly configured disposable PostgreSQL database.
// Set NETCORE_TEST_DATABASE_URL in CI or locally to enable it.
func TestTenantIsolationAgainstPostgres(t *testing.T) {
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
	t.Cleanup(func() { pool.Close() })
	if err := migrations.Apply(ctx, pool); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	suffixBytes := make([]byte, 8)
	if _, err := rand.Read(suffixBytes); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(suffixBytes)
	var userID, orgA, orgB, siteA, siteB, deviceA, deviceB string
	err = pool.QueryRow(ctx, "INSERT INTO users(email, display_name) VALUES ($1, 'Tenant Test User') RETURNING id::text", "tenant-test-"+suffix+"@example.test").Scan(&userID)
	if err != nil {
		t.Fatalf("create test user: %v", err)
	}
	err = pool.QueryRow(ctx, "INSERT INTO organizations(name, slug) VALUES ('Tenant A', $1) RETURNING id::text", "tenant-a-"+suffix).Scan(&orgA)
	if err != nil {
		t.Fatalf("create organization A: %v", err)
	}
	err = pool.QueryRow(ctx, "INSERT INTO organizations(name, slug) VALUES ('Tenant B', $1) RETURNING id::text", "tenant-b-"+suffix).Scan(&orgB)
	if err != nil {
		t.Fatalf("create organization B: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM organizations WHERE id=$1 OR id=$2", orgA, orgB)
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM users WHERE id=$1", userID)
	})
	if _, err := pool.Exec(ctx, "INSERT INTO organization_memberships(organization_id,user_id,role) VALUES ($1,$2,'owner')", orgA, userID); err != nil {
		t.Fatalf("create membership: %v", err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO sites(organization_id,name) VALUES ($1,'Site A') RETURNING id::text", orgA).Scan(&siteA); err != nil {
		t.Fatalf("create site A: %v", err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO sites(organization_id,name) VALUES ($1,'Site B') RETURNING id::text", orgB).Scan(&siteB); err != nil {
		t.Fatalf("create site B: %v", err)
	}

	if err := pool.QueryRow(ctx, "INSERT INTO devices(organization_id,site_id,name,management_address,device_type) VALUES ($1,$2,'Router A','192.0.2.10','router') RETURNING id::text", orgA, siteA).Scan(&deviceA); err != nil {
		t.Fatalf("create device A: %v", err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO devices(organization_id,site_id,name,management_address,device_type) VALUES ($1,$2,'Router B','192.0.2.10','router') RETURNING id::text", orgB, siteB).Scan(&deviceB); err != nil {
		t.Fatalf("create device B: %v", err)
	}

	rawToken := make([]byte, 32)
	if _, err := rand.Read(rawToken); err != nil {
		t.Fatal(err)
	}
	token := hex.EncodeToString(rawToken)
	tokenHash := sha256.Sum256([]byte(token))
	if _, err := pool.Exec(ctx, "INSERT INTO user_sessions(user_id,token_hash,expires_at) VALUES ($1,$2,$3)", userID, tokenHash[:], time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("create test session: %v", err)
	}

	handler := New(pool)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	ownSite := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/sites/%s", orgA, siteA), "")
	if ownSite.Code != http.StatusOK {
		t.Fatalf("member should read own organization's site: got %d, body=%s", ownSite.Code, ownSite.Body.String())
	}
	otherSite := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/sites/%s", orgB, siteB), "")
	if otherSite.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant read should be concealed as 404: got %d, body=%s", otherSite.Code, otherSite.Body.String())
	}
	ownDevice := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/devices/%s", orgA, deviceA), "")
	if ownDevice.Code != http.StatusOK {
		t.Fatalf("member should read own organization's device: got %d, body=%s", ownDevice.Code, ownDevice.Body.String())
	}

	ownHistory := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/devices/%s/history?range=24h", orgA, deviceA), "")
	if ownHistory.Code != http.StatusOK {
		t.Fatalf("member should read own device monitoring history: got %d, body=%s", ownHistory.Code, ownHistory.Body.String())
	}
	var historyPayload struct {
		Range string `json:"range"`
		Summary struct {
			Checks int64 `json:"checks"`
			Availability float64 `json:"availability_percent"`
		} `json:"summary"`
		Series []any `json:"series"`
	}
	if err := json.Unmarshal(ownHistory.Body.Bytes(), &historyPayload); err != nil {
		t.Fatalf("decode monitoring history: %v", err)
	}
	if historyPayload.Range != "24h" || historyPayload.Summary.Checks != 0 || historyPayload.Summary.Availability != 0 {
		t.Fatalf("empty history should return a valid zero summary: %+v", historyPayload)
	}
	crossTenantHistory := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/devices/%s/history?range=24h", orgA, deviceB), "")
	if crossTenantHistory.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant device history must be concealed as 404: got %d, body=%s", crossTenantHistory.Code, crossTenantHistory.Body.String())
	}
	invalidHistoryRange := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/devices/%s/history?range=1year", orgA, deviceA), "")
	if invalidHistoryRange.Code != http.StatusBadRequest {
		t.Fatalf("unsupported monitoring history range must be rejected: got %d, body=%s", invalidHistoryRange.Code, invalidHistoryRange.Body.String())
	}
	ownHealth := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/devices/%s/health", orgA, deviceA), "")
	if ownHealth.Code != http.StatusOK {
		t.Fatalf("member should read own device health: got %d, body=%s", ownHealth.Code, ownHealth.Body.String())
	}
	crossTenantHealth := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/devices/%s/health", orgA, deviceB), "")
	if crossTenantHealth.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant device health must be concealed as 404: got %d, body=%s", crossTenantHealth.Code, crossTenantHealth.Body.String())
	}

	defaultPreferences := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/notification-preferences", orgA), "")
	if defaultPreferences.Code != http.StatusOK { t.Fatalf("member should read notification preferences: got %d, body=%s", defaultPreferences.Code, defaultPreferences.Body.String()) }
	var defaultPreferencePayload struct { EmailEnabled bool `json:"email_enabled"` }
	if err := json.Unmarshal(defaultPreferences.Body.Bytes(), &defaultPreferencePayload); err != nil || defaultPreferencePayload.EmailEnabled {
		t.Fatalf("email notifications should default to disabled: %+v err=%v", defaultPreferencePayload, err)
	}
	updatedPreferences := request(http.MethodPut, fmt.Sprintf("/api/v1/organizations/%s/notification-preferences", orgA), `{"in_app_enabled":true,"email_enabled":true,"minimum_severity":"major"}`)
	if updatedPreferences.Code != http.StatusOK { t.Fatalf("member should opt into email notifications: got %d, body=%s", updatedPreferences.Code, updatedPreferences.Body.String()) }
	var updatedPreferencePayload struct { EmailEnabled bool `json:"email_enabled"`; MinimumSeverity string `json:"minimum_severity"` }
	if err := json.Unmarshal(updatedPreferences.Body.Bytes(), &updatedPreferencePayload); err != nil || !updatedPreferencePayload.EmailEnabled || updatedPreferencePayload.MinimumSeverity != "major" {
		t.Fatalf("email preference update should persist: %+v err=%v", updatedPreferencePayload, err)
	}

	var incidentID, outboxID string
	if err := pool.QueryRow(ctx, `INSERT INTO incidents (organization_id,title,severity,deduplication_key)
		VALUES ($1,'Notification test incident','warning',$2) RETURNING id::text`, orgA, "delivery-test-"+suffix).Scan(&incidentID); err != nil {
		t.Fatalf("create notification test incident: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO notification_outbox
		(organization_id,event_type,aggregate_id,payload,deduplication_key,status,attempts,processed_at)
		VALUES ($1,'incident.created',$2,'{}'::jsonb,$3,'delivered',1,now()) RETURNING id::text`,
		orgA, incidentID, "delivery-test-"+suffix).Scan(&outboxID); err != nil {
		t.Fatalf("create notification outbox event: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO notification_delivery_attempts
		(organization_id,outbox_id,attempt_number,worker_id,status,completed_at,duration_ms)
		VALUES ($1,$2,1,'integration-test-worker','delivered',now(),125)`, orgA, outboxID); err != nil {
		t.Fatalf("create notification delivery attempt: %v", err)
	}
	ownDeliveryHistory := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/notification-deliveries", orgA), "")
	if ownDeliveryHistory.Code != http.StatusOK {
		t.Fatalf("member should read own organization's notification delivery history: got %d, body=%s", ownDeliveryHistory.Code, ownDeliveryHistory.Body.String())
	}
	var deliveryPayload struct {
		Count int `json:"count"`
		Summary struct { Delivered int64 `json:"delivered"` } `json:"summary"`
	}
	if err := json.Unmarshal(ownDeliveryHistory.Body.Bytes(), &deliveryPayload); err != nil {
		t.Fatalf("decode notification delivery history: %v", err)
	}
	if deliveryPayload.Count != 1 || deliveryPayload.Summary.Delivered != 1 {
		t.Fatalf("delivery history should include the seeded delivered attempt: %+v", deliveryPayload)
	}
	crossTenantDeliveryHistory := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/notification-deliveries", orgB), "")
	if crossTenantDeliveryHistory.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant notification delivery history must be concealed as 404: got %d, body=%s", crossTenantDeliveryHistory.Code, crossTenantDeliveryHistory.Body.String())
	}
	invalidDeliveryLimit := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/notification-deliveries?limit=1000", orgA), "")
	if invalidDeliveryLimit.Code != http.StatusBadRequest {
		t.Fatalf("invalid delivery history limit must be rejected: got %d, body=%s", invalidDeliveryLimit.Code, invalidDeliveryLimit.Body.String())
	}
	createdDevice := request(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/devices", orgA), fmt.Sprintf("{\"site_id\":\"%s\",\"name\":\"Access Switch\",\"management_address\":\"192.0.2.20\",\"device_type\":\"switch\"}", siteA))
	if createdDevice.Code != http.StatusCreated {
		t.Fatalf("member should create a device at own site: got %d, body=%s", createdDevice.Code, createdDevice.Body.String())
	}
	crossSiteDevice := request(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/devices", orgA), fmt.Sprintf("{\"site_id\":\"%s\",\"name\":\"Cross Tenant Device\",\"management_address\":\"192.0.2.21\"}", siteB))
	if crossSiteDevice.Code != http.StatusBadRequest {
		t.Fatalf("device creation must reject a site from another organization: got %d, body=%s", crossSiteDevice.Code, crossSiteDevice.Body.String())
	}
	ownDeviceUpdate := request(http.MethodPatch, fmt.Sprintf("/api/v1/organizations/%s/devices/%s", orgA, deviceA), "{\"name\":\"Updated Router\",\"monitoring_enabled\":false}")
	if ownDeviceUpdate.Code != http.StatusOK {
		t.Fatalf("member should update own organization's device: got %d, body=%s", ownDeviceUpdate.Code, ownDeviceUpdate.Body.String())
	}

	otherDevice := request(http.MethodGet, fmt.Sprintf("/api/v1/organizations/%s/devices/%s", orgB, deviceB), "")
	if otherDevice.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant device read should be concealed as 404: got %d, body=%s", otherDevice.Code, otherDevice.Body.String())
	}
	otherDeviceUpdate := request(http.MethodPatch, fmt.Sprintf("/api/v1/organizations/%s/devices/%s", orgB, deviceB), "{\"name\":\"Compromised Router\"}")
	if otherDeviceUpdate.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant device update should be concealed as 404: got %d, body=%s", otherDeviceUpdate.Code, otherDeviceUpdate.Body.String())
	}

	// Collector enrollment is tenant-scoped and its token is single-use.
	var monitoredDevice string
	if err := pool.QueryRow(ctx, "INSERT INTO devices (organization_id,site_id,name,management_address,device_type,monitoring_enabled) VALUES ($1,$2,'Collector Test Router','192.0.2.30','router',true) RETURNING id::text", orgA, siteA).Scan(&monitoredDevice); err != nil {
		t.Fatalf("create monitored device: %v", err)
	}
	createdCollector := request(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/collectors", orgA),
		fmt.Sprintf("{\"name\":\"Test POP collector\",\"site_id\":\"%s\",\"device_ids\":[\"%s\"]}", siteA, monitoredDevice))
	if createdCollector.Code != http.StatusCreated {
		t.Fatalf("owner should create collector for own approved device: got %d, body=%s", createdCollector.Code, createdCollector.Body.String())
	}
	var createPayload map[string]any
	if err := json.Unmarshal(createdCollector.Body.Bytes(), &createPayload); err != nil {
		t.Fatalf("decode collector create response: %v", err)
	}
	collectorID, _ := createPayload["collector_id"].(string)
	enrollmentToken, _ := createPayload["enrollment_token"].(string)
	if collectorID == "" || enrollmentToken == "" { t.Fatalf("collector create response omitted one-time enrollment values: %v", createPayload) }
	enrolled := httptest.NewRecorder()
	enrollRequest := httptest.NewRequest(http.MethodPost, "/api/v1/collector/enroll",
		strings.NewReader(fmt.Sprintf("{\"token\":%q}", enrollmentToken)))
	handler.ServeHTTP(enrolled, enrollRequest)
	if enrolled.Code != http.StatusOK {
		t.Fatalf("valid enrollment token should be exchanged: got %d, body=%s", enrolled.Code, enrolled.Body.String())
	}
	var enrollmentPayload map[string]any
	if err := json.Unmarshal(enrolled.Body.Bytes(), &enrollmentPayload); err != nil { t.Fatalf("decode enrollment response: %v", err) }
	credential, _ := enrollmentPayload["credential"].(string)
	credentialVersion := int(enrollmentPayload["credential_version"].(float64))
	if credential == "" { t.Fatal("enrollment did not return a machine credential") }
	reused := httptest.NewRecorder()
	handler.ServeHTTP(reused, httptest.NewRequest(http.MethodPost, "/api/v1/collector/enroll",
		strings.NewReader(fmt.Sprintf("{\"token\":%q}", enrollmentToken))))
	if reused.Code != http.StatusUnauthorized { t.Fatalf("enrollment token reuse must be rejected: got %d", reused.Code) }
	nonceBytes := make([]byte, 32)
	if _, err := rand.Read(nonceBytes); err != nil { t.Fatal(err) }
	nonce := hex.EncodeToString(nonceBytes)
	signCollectorRequest := func(req *http.Request, n string, body []byte) {
		timestamp := fmt.Sprint(time.Now().Unix())
		req.Header.Set("Authorization", "Bearer "+credential)
		req.Header.Set("X-Netcore-Credential-Version", fmt.Sprint(credentialVersion))
		req.Header.Set("X-Netcore-Timestamp", timestamp)
		req.Header.Set("X-Netcore-Nonce", n)
		key, err := hex.DecodeString(credential)
		if err != nil { t.Fatal(err) }
		mac := hmac.New(sha256.New, key)
		_, _ = mac.Write([]byte(req.Method+"\n"+req.URL.EscapedPath()+"\n"+timestamp+"\n"+n+"\n"))
		_, _ = mac.Write(body)
		req.Header.Set("X-Netcore-Signature", hex.EncodeToString(mac.Sum(nil)))
	}
	heartbeat := func(n string) *httptest.ResponseRecorder {
		body := []byte("{\"agent_version\":\"test-0.1\"}")
		req := httptest.NewRequest(http.MethodPost, "/api/v1/collector/heartbeat", strings.NewReader(string(body)))
		signCollectorRequest(req, n, body)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	// HMAC rejects missing signatures, body tampering, and method/path substitution.
	unsignedBody := []byte("{\"agent_version\":\"test-0.1\"}")
	unsignedReq := httptest.NewRequest(http.MethodPost, "/api/v1/collector/heartbeat", strings.NewReader(string(unsignedBody)))
	unsignedReq.Header.Set("Authorization", "Bearer "+credential)
	unsignedReq.Header.Set("X-Netcore-Credential-Version", fmt.Sprint(credentialVersion))
	unsignedReq.Header.Set("X-Netcore-Timestamp", fmt.Sprint(time.Now().Unix()))
	unsignedReq.Header.Set("X-Netcore-Nonce", hex.EncodeToString(nonceBytes)+"missing-signature")
	unsignedRec := httptest.NewRecorder()
	handler.ServeHTTP(unsignedRec, unsignedReq)
	if unsignedRec.Code != http.StatusUnauthorized { t.Fatalf("missing HMAC signature must be rejected: got %d", unsignedRec.Code) }

	tamperedNonce := hex.EncodeToString(nonceBytes)+"tampered-body-check"
	tamperedReq := httptest.NewRequest(http.MethodPost, "/api/v1/collector/heartbeat", strings.NewReader(string(unsignedBody)))
	signCollectorRequest(tamperedReq, tamperedNonce, unsignedBody)
	tamperedReq.Body = io.NopCloser(strings.NewReader("{\"agent_version\":\"attacker\"}"))
	tamperedRec := httptest.NewRecorder()
	handler.ServeHTTP(tamperedRec, tamperedReq)
	if tamperedRec.Code != http.StatusUnauthorized { t.Fatalf("tampered request body must be rejected: got %d", tamperedRec.Code) }

	// Exercise collectorAuth directly so the router cannot reject a substituted
	// method with 405 before the HMAC middleware gets a chance to verify it.
	authOnly := (&Server{db: pool}).collectorAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	methodNonce := hex.EncodeToString(nonceBytes)+"method-substitution"
	methodReq := httptest.NewRequest(http.MethodPost, "/api/v1/collector/heartbeat", strings.NewReader(string(unsignedBody)))
	signCollectorRequest(methodReq, methodNonce, unsignedBody)
	methodReq.Method = http.MethodPut
	methodRec := httptest.NewRecorder()
	authOnly.ServeHTTP(methodRec, methodReq)
	if methodRec.Code != http.StatusUnauthorized { t.Fatalf("method substitution must invalidate HMAC: got %d", methodRec.Code) }

	pathNonce := hex.EncodeToString(nonceBytes)+"path-substitution"
	pathReq := httptest.NewRequest(http.MethodPost, "/api/v1/collector/heartbeat", strings.NewReader(string(unsignedBody)))
	signCollectorRequest(pathReq, pathNonce, unsignedBody)
	pathReq.URL.Path = "/api/v1/collector/desired-state"
	pathRec := httptest.NewRecorder()
	authOnly.ServeHTTP(pathRec, pathReq)
	if pathRec.Code != http.StatusUnauthorized { t.Fatalf("path substitution must invalidate HMAC: got %d", pathRec.Code) }

	if got := heartbeat(nonce); got.Code != http.StatusOK {
		t.Fatalf("authenticated collector heartbeat should succeed: got %d, body=%s", got.Code, got.Body.String())
	}

	// Desired state must contain only devices explicitly assigned to this collector.
	desiredNonce := hex.EncodeToString(nonceBytes[:16]) + "desired-state-check"
	desiredReq := httptest.NewRequest(http.MethodGet, "/api/v1/collector/desired-state", nil)
	signCollectorRequest(desiredReq, desiredNonce, nil)
	desiredRec := httptest.NewRecorder()
	handler.ServeHTTP(desiredRec, desiredReq)
	if desiredRec.Code != http.StatusOK {
		t.Fatalf("authenticated collector should receive desired state: got %d, body=%s", desiredRec.Code, desiredRec.Body.String())
	}
	var desiredPayload struct {
		ConfigVersion int64 `json:"config_version"`
		Targets []struct { DeviceID string `json:"device_id"`; Address string `json:"address"` } `json:"targets"`
	}
	if err := json.Unmarshal(desiredRec.Body.Bytes(), &desiredPayload); err != nil {
		t.Fatalf("decode desired state: %v", err)
	}
	if desiredPayload.ConfigVersion != 1 || len(desiredPayload.Targets) != 1 ||
		desiredPayload.Targets[0].DeviceID != monitoredDevice || desiredPayload.Targets[0].Address != "192.0.2.30" {
		t.Fatalf("desired state must contain only the explicitly assigned enabled device: %+v", desiredPayload)
	}
	if got := heartbeat(nonce); got.Code != http.StatusConflict {
		t.Fatalf("replayed collector nonce must be rejected: got %d, body=%s", got.Code, got.Body.String())
	}
	// Measurement ingestion accepts only assigned devices and is idempotent.
	measurementID := "11111111-1111-4111-8111-111111111111"
	observedAt := time.Now().UTC().Format(time.RFC3339Nano)
	measurementBody := []byte(fmt.Sprintf("{\"measurements\":[{\"measurement_id\":%q,\"device_id\":%q,\"check_type\":\"icmp\",\"result\":\"success\",\"observed_at\":%q,\"latency_ms\":12.5,\"packets_sent\":3,\"packets_received\":3,\"config_version\":1}]}", measurementID, monitoredDevice, observedAt))
	sendMeasurements := func(body []byte, nonceSuffix string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/collector/measurements", strings.NewReader(string(body)))
		signCollectorRequest(req, hex.EncodeToString(nonceBytes)+nonceSuffix, body)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	measurementRec := sendMeasurements(measurementBody, "measurement-first")
	if measurementRec.Code != http.StatusOK || !strings.Contains(measurementRec.Body.String(), "\"accepted\":1") {
		t.Fatalf("assigned-device measurement should be accepted: got %d, body=%s", measurementRec.Code, measurementRec.Body.String())
	}
	var measuredStatus string
	if err := pool.QueryRow(ctx, "SELECT status FROM devices WHERE id=$1 AND organization_id=$2", monitoredDevice, orgA).Scan(&measuredStatus); err != nil || measuredStatus != "online" {
		t.Fatalf("successful measurement should mark assigned device online: status=%q err=%v", measuredStatus, err)
	}
	// A collector execution error is not evidence that the target is offline.
	errorBody := []byte(fmt.Sprintf("{\"measurements\":[{\"measurement_id\":\"33333333-3333-4333-8333-333333333333\",\"device_id\":%q,\"check_type\":\"icmp\",\"result\":\"error\",\"observed_at\":%q,\"packets_sent\":3,\"packets_received\":0,\"config_version\":1}]}", monitoredDevice, observedAt))
	errorRec := sendMeasurements(errorBody, "collector-execution-error")
	if errorRec.Code != http.StatusOK {
		t.Fatalf("collector execution error should be stored without failing the target: got %d, body=%s", errorRec.Code, errorRec.Body.String())
	}
	if err := pool.QueryRow(ctx, "SELECT status FROM devices WHERE id=$1 AND organization_id=$2", monitoredDevice, orgA).Scan(&measuredStatus); err != nil || measuredStatus != "online" {
		t.Fatalf("collector execution error must preserve last known device status: status=%q err=%v", measuredStatus, err)
	}
	duplicateRec := sendMeasurements(measurementBody, "measurement-duplicate")
	if duplicateRec.Code != http.StatusOK || !strings.Contains(duplicateRec.Body.String(), "\"duplicates\":1") {
		t.Fatalf("duplicate measurement should be idempotently acknowledged: got %d, body=%s", duplicateRec.Code, duplicateRec.Body.String())
	}

	// Alert rules automatically open one deduplicated incident after three fresh timeouts,
	// and resolve it when a successful check demonstrates recovery.
	alertRuleRec := request(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/alert-rules", orgA),
		`{"name":"Router unreachable","metric":"device_unreachable","severity":"critical"}`)
	if alertRuleRec.Code != http.StatusCreated { t.Fatalf("owner should create alert rule: got %d, body=%s", alertRuleRec.Code, alertRuleRec.Body.String()) }
	for i, id := range []string{"44444444-4444-4444-8444-444444444441","44444444-4444-4444-8444-444444444442","44444444-4444-4444-8444-444444444443"} {
		at := time.Now().UTC().Add(time.Duration(i+1)*time.Second).Format(time.RFC3339Nano)
		body := []byte(fmt.Sprintf(`{"measurements":[{"measurement_id":%q,"device_id":%q,"check_type":"icmp","result":"timeout","observed_at":%q,"packets_sent":3,"packets_received":0,"config_version":1}]}`,id,monitoredDevice,at))
		rec := sendMeasurements(body,fmt.Sprintf("alert-timeout-%d",i))
		if rec.Code != http.StatusOK { t.Fatalf("timeout observation should be accepted: got %d, body=%s",rec.Code,rec.Body.String()) }
	}
	openIncidents := request(http.MethodGet,fmt.Sprintf("/api/v1/organizations/%s/incidents?status=open",orgA),"")
	if openIncidents.Code != http.StatusOK || !strings.Contains(openIncidents.Body.String(),"Router unreachable") { t.Fatalf("three consecutive timeouts should open an incident: got %d, body=%s",openIncidents.Code,openIncidents.Body.String()) }
	var incidentPayload struct { Incidents []struct { ID string `json:"id"`; Title string `json:"title"` } `json:"incidents"` }
	if err:=json.Unmarshal(openIncidents.Body.Bytes(),&incidentPayload); err!=nil { t.Fatalf("decode open incidents: %v",err) }
	matchingIncidents:=make([]string,0,1)
	for _,item:=range incidentPayload.Incidents { if item.Title=="Router unreachable: Collector Test Router" { matchingIncidents=append(matchingIncidents,item.ID) } }
	if len(matchingIncidents)!=1 { t.Fatalf("expected exactly one deduplicated incident for this rule/device; all incidents=%+v",incidentPayload.Incidents) }
	incidentID=matchingIncidents[0]
	var createdOutboxCount int
	if err:=pool.QueryRow(ctx,`SELECT count(*) FROM notification_outbox WHERE organization_id=$1 AND aggregate_id=$2 AND event_type='incident.created'`,orgA,incidentID).Scan(&createdOutboxCount); err!=nil || createdOutboxCount!=1 {
		t.Fatalf("incident creation and outbox event must commit together: count=%d err=%v",createdOutboxCount,err)
	}
	ackRec:=request(http.MethodPost,fmt.Sprintf("/api/v1/organizations/%s/incidents/%s/acknowledge",orgA,incidentID),"")
	if ackRec.Code!=http.StatusOK { t.Fatalf("incident should be acknowledged: got %d, body=%s",ackRec.Code,ackRec.Body.String()) }
	investigateRec:=request(http.MethodPost,fmt.Sprintf("/api/v1/organizations/%s/incidents/%s/investigate",orgA,incidentID),"")
	if investigateRec.Code!=http.StatusOK { t.Fatalf("incident should move to investigation: got %d, body=%s",investigateRec.Code,investigateRec.Body.String()) }
	assignRec:=request(http.MethodPost,fmt.Sprintf("/api/v1/organizations/%s/incidents/%s/assign",orgA,incidentID),fmt.Sprintf(`{"user_id":%q}`,userID))
	if assignRec.Code!=http.StatusOK { t.Fatalf("incident should be assigned to an organization member: got %d, body=%s",assignRec.Code,assignRec.Body.String()) }
	commentRec:=request(http.MethodPost,fmt.Sprintf("/api/v1/organizations/%s/incidents/%s/comments",orgA,incidentID),`{"message":"Investigating the POP uplink."}`)
	if commentRec.Code!=http.StatusCreated { t.Fatalf("incident comment should be recorded: got %d, body=%s",commentRec.Code,commentRec.Body.String()) }
	crossTenantIncidents:=request(http.MethodGet,fmt.Sprintf("/api/v1/organizations/%s/incidents",orgB),"")
	if crossTenantIncidents.Code!=http.StatusNotFound { t.Fatalf("cross-tenant incident listing must be concealed: got %d",crossTenantIncidents.Code) }
	recoveryAt:=time.Now().UTC().Add(4*time.Second).Format(time.RFC3339Nano)
	recoveryBody:=[]byte(fmt.Sprintf(`{"measurements":[{"measurement_id":"55555555-5555-4555-8555-555555555555","device_id":%q,"check_type":"icmp","result":"success","observed_at":%q,"latency_ms":10,"packets_sent":3,"packets_received":3,"config_version":1}]}`,monitoredDevice,recoveryAt))
	recoveryRec:=sendMeasurements(recoveryBody,"alert-recovery")
	if recoveryRec.Code!=http.StatusOK { t.Fatalf("recovery measurement should be accepted: got %d, body=%s",recoveryRec.Code,recoveryRec.Body.String()) }
	var lifecycleOutboxCount int
	if err:=pool.QueryRow(ctx,`SELECT count(*) FROM notification_outbox WHERE organization_id=$1 AND aggregate_id=$2`,orgA,incidentID).Scan(&lifecycleOutboxCount); err!=nil || lifecycleOutboxCount!=2 {
		t.Fatalf("incident recovery should enqueue exactly one additional lifecycle event: count=%d err=%v",lifecycleOutboxCount,err)
	}
	// Fan out both lifecycle events to the member inbox. Replaying delivery must be idempotent.
	dispatcher, err := notification.NewInboxDispatcher(pool)
	if err != nil { t.Fatalf("create inbox dispatcher: %v", err) }
	outboxRows, err := pool.Query(ctx, `SELECT id::text,organization_id::text,event_type,aggregate_id::text,payload FROM notification_outbox WHERE organization_id=$1 AND aggregate_id=$2 ORDER BY event_type`, orgA, incidentID)
	if err != nil { t.Fatalf("load notification outbox: %v", err) }
	type outboxItem struct { id, org, eventType, aggregate string; payload []byte }
	var outboxItems []outboxItem
	for outboxRows.Next() {
		var item outboxItem
		if err := outboxRows.Scan(&item.id,&item.org,&item.eventType,&item.aggregate,&item.payload); err != nil { outboxRows.Close(); t.Fatalf("scan notification outbox: %v",err) }
		outboxItems = append(outboxItems,item)
	}
	outboxRows.Close()
	if len(outboxItems)!=2 { t.Fatalf("expected two incident lifecycle outbox events, got %d",len(outboxItems)) }
	for _, item := range outboxItems {
		event := notification.Event{ID:item.id,OrganizationID:item.org,Type:item.eventType,AggregateID:item.aggregate,Payload:item.payload}
		if err := dispatcher.Dispatch(ctx,event); err != nil { t.Fatalf("dispatch in-app notification: %v",err) }
		if err := dispatcher.Dispatch(ctx,event); err != nil { t.Fatalf("repeat in-app notification dispatch: %v",err) }
	}
	var inboxCount int
	if err := pool.QueryRow(ctx,`SELECT count(*) FROM notification_inbox WHERE organization_id=$1 AND user_id=$2`,orgA,userID).Scan(&inboxCount); err != nil || inboxCount!=2 {
		t.Fatalf("inbox fan-out must create exactly two idempotent items for the member: count=%d err=%v",inboxCount,err)
	}
	inboxRec := request(http.MethodGet,fmt.Sprintf("/api/v1/organizations/%s/notifications",orgA),"")
	if inboxRec.Code!=http.StatusOK || !strings.Contains(inboxRec.Body.String(),"\"unread_count\":2") {
		t.Fatalf("member should read own notification inbox: got %d, body=%s",inboxRec.Code,inboxRec.Body.String())
	}
	crossTenantInbox := request(http.MethodGet,fmt.Sprintf("/api/v1/organizations/%s/notifications",orgB),"")
	if crossTenantInbox.Code!=http.StatusNotFound { t.Fatalf("cross-tenant inbox access must be concealed: got %d, body=%s",crossTenantInbox.Code,crossTenantInbox.Body.String()) }
	var inboxPayload struct { Notifications []struct { ID string `json:"id"` } `json:"notifications"` }
	if err := json.Unmarshal(inboxRec.Body.Bytes(),&inboxPayload); err != nil || len(inboxPayload.Notifications)!=2 { t.Fatalf("decode notification inbox: items=%d err=%v",len(inboxPayload.Notifications),err) }
	markReadRec := request(http.MethodPost,fmt.Sprintf("/api/v1/organizations/%s/notifications/%s/read",orgA,inboxPayload.Notifications[0].ID),"")
	if markReadRec.Code!=http.StatusOK { t.Fatalf("member should mark own notification read: got %d, body=%s",markReadRec.Code,markReadRec.Body.String()) }
	markAllRec := request(http.MethodPost,fmt.Sprintf("/api/v1/organizations/%s/notifications/read-all",orgA),"")
	if markAllRec.Code!=http.StatusOK { t.Fatalf("member should mark all notifications read: got %d, body=%s",markAllRec.Code,markAllRec.Body.String()) }
	var unreadCount int
	if err := pool.QueryRow(ctx,`SELECT count(*) FROM notification_inbox WHERE organization_id=$1 AND user_id=$2 AND read_at IS NULL`,orgA,userID).Scan(&unreadCount); err != nil || unreadCount!=0 {
		t.Fatalf("read actions should clear unread notifications: count=%d err=%v",unreadCount,err)
	}
	resolvedIncidents:=request(http.MethodGet,fmt.Sprintf("/api/v1/organizations/%s/incidents?status=resolved",orgA),"")
	if resolvedIncidents.Code!=http.StatusOK || !strings.Contains(resolvedIncidents.Body.String(),incidentID) { t.Fatalf("healthy observation should resolve the incident: got %d, body=%s",resolvedIncidents.Code,resolvedIncidents.Body.String()) }
	timelineRec:=request(http.MethodGet,fmt.Sprintf("/api/v1/organizations/%s/incidents/%s/timeline",orgA,incidentID),"")
	if timelineRec.Code!=http.StatusOK || !strings.Contains(timelineRec.Body.String(),"recovered") || !strings.Contains(timelineRec.Body.String(),"commented") { t.Fatalf("incident timeline should include comments and recovery: got %d, body=%s",timelineRec.Code,timelineRec.Body.String()) }

	var unassignedDevice string
	if err := pool.QueryRow(ctx, "INSERT INTO devices (organization_id,site_id,name,management_address,device_type,monitoring_enabled) VALUES ($1,$2,'Unassigned Test Router','192.0.2.31','router',true) RETURNING id::text", orgA, siteA).Scan(&unassignedDevice); err != nil {
		t.Fatalf("create unassigned test device: %v", err)
	}
	unassignedBody := []byte(fmt.Sprintf("{\"measurements\":[{\"measurement_id\":\"22222222-2222-4222-8222-222222222222\",\"device_id\":%q,\"check_type\":\"icmp\",\"result\":\"success\",\"observed_at\":%q,\"latency_ms\":8,\"packets_sent\":1,\"packets_received\":1,\"config_version\":1}]}", unassignedDevice, observedAt))
	unassignedRec := sendMeasurements(unassignedBody, "unassigned-device")
	if unassignedRec.Code != http.StatusForbidden {
		t.Fatalf("collector must not submit measurements for unassigned devices: got %d, body=%s", unassignedRec.Code, unassignedRec.Body.String())
	}

	oldCredential := credential
	rotated := request(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/collectors/%s/rotate", orgA, collectorID), "")
	if rotated.Code != http.StatusOK { t.Fatalf("owner should rotate collector credential: got %d, body=%s", rotated.Code, rotated.Body.String()) }
	var rotatedPayload map[string]any
	if err := json.Unmarshal(rotated.Body.Bytes(), &rotatedPayload); err != nil { t.Fatalf("decode rotation response: %v", err) }
	credential, _ = rotatedPayload["credential"].(string)
	credentialVersion = int(rotatedPayload["credential_version"].(float64))
	if credential == "" || credential == oldCredential || credentialVersion != 2 { t.Fatalf("rotation should issue a new versioned credential: %v", rotatedPayload) }
	// The previous credential must fail even with a fresh nonce and timestamp.
	credential = oldCredential
	if got := heartbeat(hex.EncodeToString(nonceBytes[:16]) + "old-credential-check"); got.Code != http.StatusUnauthorized {
		t.Fatalf("rotated credential must be invalidated immediately: got %d, body=%s", got.Code, got.Body.String())
	}
	credential, _ = rotatedPayload["credential"].(string)
	if got := heartbeat(hex.EncodeToString(nonceBytes[:16]) + "new-credential-check"); got.Code != http.StatusOK {
		t.Fatalf("new rotated credential should authenticate: got %d, body=%s", got.Code, got.Body.String())
	}
	revoked := request(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/collectors/%s/revoke", orgA, collectorID), "")
	if revoked.Code != http.StatusOK { t.Fatalf("owner should revoke own collector: got %d, body=%s", revoked.Code, revoked.Body.String()) }
	if got := heartbeat(hex.EncodeToString(nonceBytes[:16]) + hex.EncodeToString(nonceBytes[16:])); got.Code != http.StatusUnauthorized {
		t.Fatalf("revoked collector credential must be rejected: got %d, body=%s", got.Code, got.Body.String())
	}

	otherUpdate := request(http.MethodPatch, fmt.Sprintf("/api/v1/organizations/%s/sites/%s", orgB, siteB), "{\"name\":\"Compromised\"}")
	if otherUpdate.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant update should be concealed as 404: got %d, body=%s", otherUpdate.Code, otherUpdate.Body.String())
	}
}
