package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"time"
	"github.com/jackc/pgx/v5"
)

const (
	healthFreshnessLimit = 90 * time.Second
	healthPacketLossLimit = 20.0
	healthLatencyLimitMS = 250.0
	healthTimeoutsForUnreachable = 3
)

type deviceHealth struct {
	Status            string     `json:"status"`
	Reason            string     `json:"reason"`
	LastCheckAt       *time.Time `json:"last_check_at,omitempty"`
	PacketLossPercent float64    `json:"packet_loss_percent"`
	AverageLatencyMS  *float64   `json:"average_latency_ms,omitempty"`
	ConsecutiveTimeouts int64    `json:"consecutive_timeouts"`
}

func classifyDeviceHealth(lastResult string, lastObservedAt *time.Time, consecutiveTimeouts int64, packetLossPercent float64, averageLatencyMS *float64, now time.Time) deviceHealth {
	health := deviceHealth{
		Status: "unknown",
		Reason: "no_recent_measurements",
		LastCheckAt: lastObservedAt,
		PacketLossPercent: packetLossPercent,
		AverageLatencyMS: averageLatencyMS,
		ConsecutiveTimeouts: consecutiveTimeouts,
	}
	if lastObservedAt == nil {
		return health
	}
	if now.Sub(*lastObservedAt) > healthFreshnessLimit || lastObservedAt.After(now.Add(2*time.Minute)) {
		health.Reason = "measurements_stale"
		return health
	}
	if consecutiveTimeouts >= healthTimeoutsForUnreachable && lastResult == "timeout" {
		health.Status = "unreachable"
		health.Reason = "consecutive_timeouts"
		return health
	}
	if lastResult == "timeout" {
		health.Status = "degraded"
		health.Reason = "recent_timeout"
		return health
	}
	if packetLossPercent >= healthPacketLossLimit {
		health.Status = "degraded"
		health.Reason = "high_packet_loss"
		return health
	}
	if averageLatencyMS != nil && *averageLatencyMS >= healthLatencyLimitMS {
		health.Status = "degraded"
		health.Reason = "high_latency"
		return health
	}
	health.Status = "online"
	health.Reason = "checks_healthy"
	return health
}

// getDeviceHealth derives a current health classification from recent, eligible
// network observations. Collector execution errors are not network outcomes.
func (s *Server) getDeviceHealth(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "organization_scope_missing", "Organization access could not be verified.")
		return
	}
	deviceID := r.PathValue("deviceID")
	if !organizationIDPattern.MatchString(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid_device_id", "A valid device ID is required.")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()

	var monitoringEnabled bool
	err := s.db.QueryRow(ctx, `SELECT monitoring_enabled FROM devices WHERE organization_id=$1 AND id=$2`, scope.ID, deviceID).Scan(&monitoringEnabled)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "device_not_found", "The device was not found.")
			return
		}
		writeError(w, http.StatusInternalServerError, "device_health_failed", "Device health could not be loaded.")
		return
	}
	if !monitoringEnabled {
		writeJSON(w, http.StatusOK, deviceHealth{Status: "unknown", Reason: "monitoring_disabled"})
		return
	}

	var lastResult string
	var lastObservedAt sql.NullTime
	var consecutiveTimeouts int64
	var packetsSent, packetsReceived int64
	var averageLatency sql.NullFloat64
	err = s.db.QueryRow(ctx, `
		SELECT
			COALESCE((SELECT result FROM collector_measurements
				WHERE organization_id=$1 AND device_id=$2 AND result IN ('success','timeout')
				ORDER BY observed_at DESC LIMIT 1), ''),
			(SELECT observed_at FROM collector_measurements
				WHERE organization_id=$1 AND device_id=$2 AND result IN ('success','timeout')
				ORDER BY observed_at DESC LIMIT 1),
			(WITH latest_checks AS (
				SELECT result, row_number() OVER (ORDER BY observed_at DESC) AS position
				FROM (
					SELECT result, observed_at FROM collector_measurements
					WHERE organization_id=$1 AND device_id=$2 AND result IN ('success','timeout')
					ORDER BY observed_at DESC LIMIT 3
				) recent
			)
			SELECT count(*) FROM latest_checks
			WHERE result='timeout' AND position < COALESCE(
				(SELECT min(position) FROM latest_checks WHERE result='success'), 4
			)),
			COALESCE(sum(packets_sent),0),
			COALESCE(sum(packets_received),0),
			avg(latency_ms) FILTER (WHERE result='success' AND latency_ms IS NOT NULL)
		FROM collector_measurements
		WHERE organization_id=$1 AND device_id=$2
			AND observed_at >= now() - interval '5 minutes'
			AND result IN ('success','timeout')`,
		scope.ID, deviceID,
	).Scan(&lastResult, &lastObservedAt, &consecutiveTimeouts, &packetsSent, &packetsReceived, &averageLatency)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "device_health_failed", "Device health could not be loaded.")
		return
	}
	packetLoss := float64(0)
	if packetsSent > 0 {
		packetLoss = float64(packetsSent-packetsReceived) / float64(packetsSent) * 100
	}
	var observedAt *time.Time
	if lastObservedAt.Valid {
		value := lastObservedAt.Time
		observedAt = &value
	}
	var averageLatencyValue *float64
	if averageLatency.Valid {
		value := averageLatency.Float64
		averageLatencyValue = &value
	}
	health := classifyDeviceHealth(lastResult, observedAt, consecutiveTimeouts, packetLoss, averageLatencyValue, time.Now().UTC())
	writeJSON(w, http.StatusOK, health)
}
