package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Trevorcohen16/Netcore/backend/migrations"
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

	otherUpdate := request(http.MethodPatch, fmt.Sprintf("/api/v1/organizations/%s/sites/%s", orgB, siteB), "{\"name\":\"Compromised\"}")
	if otherUpdate.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant update should be concealed as 404: got %d, body=%s", otherUpdate.Code, otherUpdate.Body.String())
	}
}
