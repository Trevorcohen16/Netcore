package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"log/slog"
	"os"
	"time"

	"github.com/Trevorcohen16/Netcore/backend/internal/notification"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Server struct { db *pgxpool.Pool; cookieSecure bool; webhookKeyring *notification.SecretKeyring; webhookKeyID string }

func New(db *pgxpool.Pool) http.Handler {
	return NewWithCookieSecure(db, os.Getenv("NETCORE_ENV") == "production")
}

func NewWithCookieSecure(db *pgxpool.Pool, cookieSecure bool) http.Handler {
	s := &Server{db: db, cookieSecure: cookieSecure, webhookKeyID: os.Getenv("NETCORE_WEBHOOK_ENCRYPTION_KEY_ID")}
	if s.webhookKeyID == "" { s.webhookKeyID = "primary" }
	if encodedKeys := os.Getenv("NETCORE_WEBHOOK_ENCRYPTION_KEYS"); encodedKeys != "" {
		var keys map[string]string
		if err := json.Unmarshal([]byte(encodedKeys), &keys); err != nil {
			slog.Error("webhook encryption keyring configuration is invalid", "error", "NETCORE_WEBHOOK_ENCRYPTION_KEYS must be a JSON object")
		} else if keyring, err := notification.NewSecretKeyring(s.webhookKeyID, keys); err != nil {
			slog.Error("webhook encryption keyring configuration is invalid", "error", err)
		} else {
			s.webhookKeyring = keyring
		}
	} else if key := os.Getenv("NETCORE_WEBHOOK_ENCRYPTION_KEY"); key != "" {
		// Backward-compatible single-key configuration. Add the keyring JSON
		// before rotating so existing ciphertext remains decryptable.
		keyring, err := notification.NewSecretKeyring(s.webhookKeyID, map[string]string{s.webhookKeyID: key})
		if err != nil {
			slog.Error("legacy webhook encryption key configuration is invalid", "error", err)
		} else {
			s.webhookKeyring = keyring
		}
	} else {
		slog.Warn("webhook endpoint management disabled: encryption keyring is not configured")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /readyz", s.ready)
	mux.HandleFunc("GET /api/v1/version", s.version)
	mux.HandleFunc("POST /api/v1/auth/register", s.register)
	mux.HandleFunc("POST /api/v1/auth/login", s.login)
	mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	mux.HandleFunc("GET /api/v1/auth/me", s.me)
	mux.Handle("GET /api/v1/organizations/{organizationID}", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.getOrganization)))
	mux.Handle("PATCH /api/v1/organizations/{organizationID}", s.requireOrganizationPermission(permissionOrganizationManage, http.HandlerFunc(s.updateOrganization)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/sites", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.listSites)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/sites", s.requireOrganizationPermission(permissionOperationsWrite, http.HandlerFunc(s.createSite)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/sites/{siteID}", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.getSite)))
	mux.Handle("PATCH /api/v1/organizations/{organizationID}/sites/{siteID}", s.requireOrganizationPermission(permissionOperationsWrite, http.HandlerFunc(s.updateSite)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/devices", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.listDevices)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/devices", s.requireOrganizationPermission(permissionOperationsWrite, http.HandlerFunc(s.createDevice)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/devices/{deviceID}", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.getDevice)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/devices/{deviceID}/history", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.getDeviceMonitoringHistory)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/devices/{deviceID}/health", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.getDeviceHealth)))
	mux.Handle("PATCH /api/v1/organizations/{organizationID}/devices/{deviceID}", s.requireOrganizationPermission(permissionOperationsWrite, http.HandlerFunc(s.updateDevice)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/collectors", s.requireOrganizationPermission(permissionCollectorsManage, http.HandlerFunc(s.listCollectors)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/collectors", s.requireOrganizationPermission(permissionCollectorsManage, http.HandlerFunc(s.createCollector)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/collectors/{collectorID}/rotate", s.requireOrganizationPermission(permissionCollectorsManage, http.HandlerFunc(s.rotateCollector)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/collectors/{collectorID}/revoke", s.requireOrganizationPermission(permissionCollectorsManage, http.HandlerFunc(s.revokeCollector)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/webhooks", s.requireOrganizationPermission(permissionOrganizationManage, http.HandlerFunc(s.listWebhookEndpoints)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/webhooks", s.requireOrganizationPermission(permissionOrganizationManage, http.HandlerFunc(s.createWebhookEndpoint)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/webhooks/{endpointID}/rotate-secret", s.requireOrganizationPermission(permissionOrganizationManage, http.HandlerFunc(s.rotateWebhookSecret)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/webhooks/{endpointID}/revoke", s.requireOrganizationPermission(permissionOrganizationManage, http.HandlerFunc(s.revokeWebhookEndpoint)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/alert-rules", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.listAlertRules)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/alert-rules", s.requireOrganizationPermission(permissionOperationsWrite, http.HandlerFunc(s.createAlertRule)))
	mux.Handle("PATCH /api/v1/organizations/{organizationID}/alert-rules/{ruleID}", s.requireOrganizationPermission(permissionOperationsWrite, http.HandlerFunc(s.updateAlertRule)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/incidents", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.listIncidents)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/notifications", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.listNotifications)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/notification-deliveries", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.notificationDeliveryHistory)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/notification-preferences", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.getNotificationPreferences)))
	mux.Handle("PUT /api/v1/organizations/{organizationID}/notification-preferences", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.updateNotificationPreferences)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/notifications/read-all", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.markAllNotificationsRead)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/notifications/{notificationID}/read", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.markNotificationRead)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/incidents/{incidentID}/{action}", s.requireOrganizationPermission(permissionIncidentsWrite, http.HandlerFunc(s.updateIncidentStatus)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/incidents/{incidentID}/assign", s.requireOrganizationPermission(permissionIncidentsWrite, http.HandlerFunc(s.assignIncident)))
	mux.Handle("POST /api/v1/organizations/{organizationID}/incidents/{incidentID}/comments", s.requireOrganizationPermission(permissionIncidentsWrite, http.HandlerFunc(s.commentIncident)))
	mux.Handle("GET /api/v1/organizations/{organizationID}/incidents/{incidentID}/timeline", s.requireOrganizationPermission(permissionOrganizationRead, http.HandlerFunc(s.incidentTimeline)))
	mux.HandleFunc("POST /api/v1/collector/enroll", s.enrollCollector)
	mux.Handle("POST /api/v1/collector/heartbeat", s.collectorAuth(http.HandlerFunc(s.collectorHeartbeat)))
	mux.Handle("POST /api/v1/collector/measurements", s.collectorAuth(http.HandlerFunc(s.ingestCollectorMeasurements)))
	mux.Handle("GET /api/v1/collector/desired-state", s.collectorAuth(http.HandlerFunc(s.getCollectorDesiredState)))
	return securityHeaders(mux)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) version(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"name": "Netcore API", "version": "0.1.0-dev", "status": "foundation",
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
