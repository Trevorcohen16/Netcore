package httpapi

import (
	"net/http"
	"time"
)

type historyWindow struct {
	interval string
	bucket   string
}

func parseHistoryWindow(raw string) (historyWindow, bool) {
	switch raw {
	case "", "24h":
		return historyWindow{interval: "24 hours", bucket: "5 minutes"}, true
	case "1h":
		return historyWindow{interval: "1 hour", bucket: "1 minute"}, true
	case "7d":
		return historyWindow{interval: "7 days", bucket: "1 hour"}, true
	case "30d":
		return historyWindow{interval: "30 days", bucket: "6 hours"}, true
	default:
		return historyWindow{}, false
	}
}

// getDeviceMonitoringHistory returns only network outcomes. Collector execution
// errors are intentionally excluded: they do not establish target availability.
func (s *Server) getDeviceMonitoringHistory(w http.ResponseWriter, r *http.Request) {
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
	window, valid := parseHistoryWindow(r.URL.Query().Get("range"))
	if !valid {
		writeError(w, http.StatusBadRequest, "invalid_history_range", "Choose a range of 1h, 24h, 7d, or 30d.")
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	var deviceExists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devices WHERE organization_id=$1 AND id=$2)`, scope.ID, deviceID).Scan(&deviceExists); err != nil {
		writeError(w, http.StatusInternalServerError, "history_load_failed", "Monitoring history could not be loaded.")
		return
	}
	if !deviceExists {
		writeError(w, http.StatusNotFound, "device_not_found", "The device was not found.")
		return
	}

	var total, successful, timedOut, packetsSent, packetsReceived int64
	var averageLatency, p95Latency *float64
	err := s.db.QueryRow(ctx, `
		SELECT count(*),
			count(*) FILTER (WHERE result='success'),
			count(*) FILTER (WHERE result='timeout'),
			COALESCE(sum(packets_sent), 0),
			COALESCE(sum(packets_received), 0),
			avg(latency_ms) FILTER (WHERE result='success' AND latency_ms IS NOT NULL),
			percentile_cont(0.95) WITHIN GROUP (ORDER BY latency_ms)
				FILTER (WHERE result='success' AND latency_ms IS NOT NULL)
		FROM collector_measurements
		WHERE organization_id=$1 AND device_id=$2
			AND observed_at >= now() - $3::interval
			AND result IN ('success','timeout')`,
		scope.ID, deviceID, window.interval,
	).Scan(&total, &successful, &timedOut, &packetsSent, &packetsReceived, &averageLatency, &p95Latency)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "history_load_failed", "Monitoring history could not be loaded.")
		return
	}

	availability := float64(0)
	if total > 0 {
		availability = float64(successful) / float64(total) * 100
	}
	packetLoss := float64(0)
	if packetsSent > 0 {
		packetLoss = float64(packetsSent-packetsReceived) / float64(packetsSent) * 100
	}

	rows, err := s.db.Query(ctx, `
		SELECT date_bin($3::interval, observed_at, TIMESTAMPTZ '2000-01-01 00:00:00+00') AS bucket,
			count(*) AS checks,
			count(*) FILTER (WHERE result='success') AS successful,
			count(*) FILTER (WHERE result='timeout') AS timed_out,
			COALESCE(sum(packets_sent),0) AS packets_sent,
			COALESCE(sum(packets_received),0) AS packets_received,
			avg(latency_ms) FILTER (WHERE result='success' AND latency_ms IS NOT NULL) AS average_latency_ms
		FROM collector_measurements
		WHERE organization_id=$1 AND device_id=$2
			AND observed_at >= now() - $4::interval
			AND result IN ('success','timeout')
		GROUP BY bucket ORDER BY bucket ASC`,
		scope.ID, deviceID, window.bucket, window.interval,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "history_load_failed", "Monitoring history could not be loaded.")
		return
	}
	defer rows.Close()

	type historyPoint struct {
		Bucket            time.Time `json:"bucket"`
		Checks            int64     `json:"checks"`
		Successful        int64     `json:"successful"`
		TimedOut          int64     `json:"timed_out"`
		PacketsSent       int64     `json:"packets_sent"`
		PacketsReceived   int64     `json:"packets_received"`
		PacketLossPercent float64   `json:"packet_loss_percent"`
		AverageLatencyMS  *float64  `json:"average_latency_ms,omitempty"`
	}
	points := make([]historyPoint, 0)
	for rows.Next() {
		var point historyPoint
		if err := rows.Scan(&point.Bucket, &point.Checks, &point.Successful, &point.TimedOut,
			&point.PacketsSent, &point.PacketsReceived, &point.AverageLatencyMS); err != nil {
			writeError(w, http.StatusInternalServerError, "history_load_failed", "Monitoring history could not be loaded.")
			return
		}
		if point.PacketsSent > 0 {
			point.PacketLossPercent = float64(point.PacketsSent-point.PacketsReceived) / float64(point.PacketsSent) * 100
		}
		points = append(points, point)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "history_load_failed", "Monitoring history could not be loaded.")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"range": func() string { if r.URL.Query().Get("range") == "" { return "24h" }; return r.URL.Query().Get("range") }(),
		"summary": map[string]any{
			"checks": total, "successful": successful, "timed_out": timedOut,
			"availability_percent": availability, "packet_loss_percent": packetLoss,
			"average_latency_ms": averageLatency, "p95_latency_ms": p95Latency,
		},
		"series": points,
	})
}
