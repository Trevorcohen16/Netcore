package httpapi

import (
    "net/http"
    "strconv"
    "time"
)

type notificationDeliveryAttempt struct {
    ID string `json:"id"`
    OutboxID string `json:"outbox_id"`
    EventType string `json:"event_type"`
    AttemptNumber int `json:"attempt_number"`
    WorkerID string `json:"worker_id"`
    Status string `json:"status"`
    StartedAt time.Time `json:"started_at"`
    CompletedAt *time.Time `json:"completed_at,omitempty"`
    DurationMS *int64 `json:"duration_ms,omitempty"`
    ErrorCode *string `json:"error_code,omitempty"`
}

func (s *Server) notificationDeliveryHistory(w http.ResponseWriter, r *http.Request) {
    scope, ok := organizationFromContext(r.Context())
    if !ok {
        writeError(w, http.StatusInternalServerError, "organization_scope_missing", "Organization access could not be verified.")
        return
    }
    limit := 50
    if raw := r.URL.Query().Get("limit"); raw != "" {
        value, err := strconv.Atoi(raw)
        if err != nil || value < 1 || value > 100 {
            writeError(w, http.StatusBadRequest, "invalid_limit", "Limit must be between 1 and 100.")
            return
        }
        limit = value
    }

    ctx, cancel := requestContext(r)
    defer cancel()

    summary := map[string]any{}
    var pending, processing, delivered, failed int64
    var oldestPendingAge int64
    err := s.db.QueryRow(ctx, `
        SELECT
            count(*) FILTER (WHERE status='pending'),
            count(*) FILTER (WHERE status='processing'),
            count(*) FILTER (WHERE status='delivered'),
            count(*) FILTER (WHERE status='failed'),
            COALESCE(EXTRACT(EPOCH FROM (now() - min(created_at) FILTER (WHERE status IN ('pending','processing'))))::bigint, 0)
        FROM notification_outbox
        WHERE organization_id=$1
    `, scope.ID).Scan(&pending, &processing, &delivered, &failed, &oldestPendingAge)
    if err != nil {
        writeError(w, http.StatusInternalServerError, "notification_delivery_summary_failed", "Delivery summary could not be loaded.")
        return
    }
    summary["pending"] = pending
    summary["processing"] = processing
    summary["delivered"] = delivered
    summary["failed"] = failed
    summary["oldest_pending_age_seconds"] = oldestPendingAge

    rows, err := s.db.Query(ctx, `
        SELECT a.id::text, a.outbox_id::text, o.event_type, a.attempt_number,
               a.worker_id, a.status, a.started_at, a.completed_at,
               a.duration_ms, a.error_code
        FROM notification_delivery_attempts a
        JOIN notification_outbox o
          ON o.organization_id=a.organization_id AND o.id=a.outbox_id
        WHERE a.organization_id=$1
        ORDER BY a.started_at DESC, a.id DESC
        LIMIT $2
    `, scope.ID, limit)
    if err != nil {
        writeError(w, http.StatusInternalServerError, "notification_delivery_history_failed", "Delivery history could not be loaded.")
        return
    }
    defer rows.Close()
    attempts := make([]notificationDeliveryAttempt, 0)
    for rows.Next() {
        var item notificationDeliveryAttempt
        if err := rows.Scan(&item.ID, &item.OutboxID, &item.EventType, &item.AttemptNumber,
            &item.WorkerID, &item.Status, &item.StartedAt, &item.CompletedAt,
            &item.DurationMS, &item.ErrorCode); err != nil {
            writeError(w, http.StatusInternalServerError, "notification_delivery_history_failed", "Delivery history could not be loaded.")
            return
        }
        attempts = append(attempts, item)
    }
    if rows.Err() != nil {
        writeError(w, http.StatusInternalServerError, "notification_delivery_history_failed", "Delivery history could not be loaded.")
        return
    }
    writeJSON(w, http.StatusOK, map[string]any{
        "summary": summary,
        "attempts": attempts,
        "count": len(attempts),
    })
}
