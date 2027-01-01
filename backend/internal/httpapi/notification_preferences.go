package httpapi

import (
    "encoding/json"
    "errors"
    "io"
    "net/http"
    "strings"

    "github.com/jackc/pgx/v5"
)

type notificationPreference struct {
    InAppEnabled bool `json:"in_app_enabled"`
    EmailEnabled bool `json:"email_enabled"`
    MinimumSeverity string `json:"minimum_severity"`
}

func (s *Server) getNotificationPreferences(w http.ResponseWriter, r *http.Request) {
    scope, ok := organizationFromContext(r.Context())
    if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
    user, ok := identityFromContext(r.Context())
    if !ok { writeError(w,401,"unauthenticated","Sign in to continue."); return }
    ctx,cancel:=requestContext(r); defer cancel()
    var p notificationPreference
    err:=s.db.QueryRow(ctx,`SELECT in_app_enabled,email_enabled,minimum_severity FROM notification_preferences
        WHERE organization_id=$1 AND user_id=$2`,scope.ID,user.ID).Scan(&p.InAppEnabled,&p.EmailEnabled,&p.MinimumSeverity)
    if err != nil {
        // No row means defaults; other database failures remain server errors.
        if !errors.Is(err, pgx.ErrNoRows) {
            writeError(w,500,"notification_preferences_load_failed","Notification preferences could not be loaded."); return
        }
        p=notificationPreference{InAppEnabled:true,EmailEnabled:false,MinimumSeverity:"info"}
    }
    writeJSON(w,200,p)
}

func (s *Server) updateNotificationPreferences(w http.ResponseWriter, r *http.Request) {
    scope, ok := organizationFromContext(r.Context())
    if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
    user, ok := identityFromContext(r.Context())
    if !ok { writeError(w,401,"unauthenticated","Sign in to continue."); return }
    r.Body=http.MaxBytesReader(w,r.Body,4096)
    dec:=json.NewDecoder(r.Body)
    dec.DisallowUnknownFields()
    var p notificationPreference
    if err:=dec.Decode(&p); err!=nil { writeError(w,400,"invalid_notification_preferences","Provide valid notification preferences."); return }
    var extra any
    if err:=dec.Decode(&extra); err != io.EOF { writeError(w,400,"invalid_notification_preferences","Provide exactly one JSON object."); return }
    p.MinimumSeverity=strings.ToLower(strings.TrimSpace(p.MinimumSeverity))
    switch p.MinimumSeverity {
    case "info","warning","major","critical":
    default: writeError(w,400,"invalid_minimum_severity","Minimum severity must be info, warning, major, or critical."); return
    }
    ctx,cancel:=requestContext(r); defer cancel()
    _,err:=s.db.Exec(ctx,`INSERT INTO notification_preferences (organization_id,user_id,in_app_enabled,email_enabled,minimum_severity)
        VALUES ($1,$2,$3,$4,$5)
        ON CONFLICT (organization_id,user_id) DO UPDATE
        SET in_app_enabled=EXCLUDED.in_app_enabled,email_enabled=EXCLUDED.email_enabled,minimum_severity=EXCLUDED.minimum_severity,updated_at=now()`,
        scope.ID,user.ID,p.InAppEnabled,p.EmailEnabled,p.MinimumSeverity)
    if err!=nil { writeError(w,500,"notification_preferences_update_failed","Notification preferences could not be saved."); return }
    writeJSON(w,200,p)
}
