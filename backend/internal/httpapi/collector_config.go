package httpapi

import (
	"net/http"
	"time"
)

const collectorConfigVersion int64 = 1

type collectorTarget struct {
	DeviceID string `json:"device_id"`
	Name string `json:"name"`
	Address string `json:"address"`
	DeviceType string `json:"device_type"`
}

type collectorDesiredState struct {
	ConfigVersion int64 `json:"config_version"`
	PollIntervalSeconds int `json:"poll_interval_seconds"`
	CheckTimeoutSeconds int `json:"check_timeout_seconds"`
	ICMPPackets int `json:"icmp_packets"`
	Targets []collectorTarget `json:"targets"`
	GeneratedAt time.Time `json:"generated_at"`
}

// getCollectorDesiredState only returns explicitly assigned, monitoring-enabled
// devices. The collector never receives an arbitrary subnet or scan instruction.
func (s *Server) getCollectorDesiredState(w http.ResponseWriter, r *http.Request) {
	identity, ok := r.Context().Value(collectorContextKey{}).(collectorIdentity)
	if !ok {
		writeError(w, http.StatusInternalServerError, "collector_scope_missing", "Collector identity could not be verified.")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()
	rows, err := s.db.Query(ctx, `
		SELECT d.id::text, d.name, host(d.management_address), d.device_type
		FROM collector_device_assignments a
		JOIN devices d ON d.id=a.device_id AND d.organization_id=a.organization_id
		JOIN collectors c ON c.id=a.collector_id AND c.organization_id=a.organization_id
		WHERE a.organization_id=$1 AND a.collector_id=$2
		  AND d.monitoring_enabled=true AND c.status='active'
		ORDER BY d.name
		LIMIT 500
	`, identity.OrganizationID, identity.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "desired_state_failed", "Collector configuration could not be loaded.")
		return
	}
	defer rows.Close()
	targets := make([]collectorTarget, 0)
	for rows.Next() {
		var target collectorTarget
		if err := rows.Scan(&target.DeviceID, &target.Name, &target.Address, &target.DeviceType); err != nil {
			writeError(w, http.StatusInternalServerError, "desired_state_failed", "Collector configuration could not be loaded.")
			return
		}
		targets = append(targets, target)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "desired_state_failed", "Collector configuration could not be loaded.")
		return
	}
	writeJSON(w, http.StatusOK, collectorDesiredState{
		ConfigVersion: collectorConfigVersion,
		PollIntervalSeconds: 30,
		CheckTimeoutSeconds: 2,
		ICMPPackets: 3,
		Targets: targets,
		GeneratedAt: time.Now().UTC(),
	})
}
