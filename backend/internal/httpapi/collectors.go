package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/hmac"
	"crypto/subtle"
	"io"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	collectorEnrollmentLifetime = 15 * time.Minute
	collectorClockSkew = 5 * time.Minute
)

type collectorRecord struct {
	ID string `json:"id"`
	Name string `json:"name"`
	SiteID *string `json:"site_id,omitempty"`
	Status string `json:"status"`
	AgentVersion string `json:"agent_version,omitempty"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	EnrolledAt *time.Time `json:"enrolled_at,omitempty"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

type createCollectorRequest struct {
	Name string `json:"name"`
	SiteID string `json:"site_id"`
	DeviceIDs []string `json:"device_ids"`
}

func randomSecret(bytes int) (string, error) {
	raw := make([]byte, bytes)
	if _, err := rand.Read(raw); err != nil { return "", err }
	return hex.EncodeToString(raw), nil
}

func (s *Server) createCollector(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok { writeError(w, 500, "organization_scope_missing", "Organization access could not be verified."); return }
	var input createCollectorRequest
	if err := decodeJSON(w, r, &input); err != nil { writeError(w, 400, "invalid_request", "Provide a valid JSON request."); return }
	input.Name = strings.TrimSpace(input.Name)
	input.SiteID = strings.TrimSpace(input.SiteID)
	if len(input.Name) < 2 || len(input.Name) > 120 { writeError(w, 400, "invalid_name", "Collector name must be between 2 and 120 characters."); return }
	if len(input.DeviceIDs) == 0 || len(input.DeviceIDs) > 500 { writeError(w, 400, "invalid_devices", "Assign between 1 and 500 approved devices to this collector."); return }
	if input.SiteID != "" && !organizationIDPattern.MatchString(input.SiteID) { writeError(w, 400, "invalid_site_id", "A valid site ID is required."); return }
	seen := map[string]bool{}
	for _, id := range input.DeviceIDs {
		if !organizationIDPattern.MatchString(id) || seen[id] { writeError(w, 400, "invalid_device_ids", "Device IDs must be valid and unique."); return }
		seen[id] = true
	}
	token, err := randomSecret(32)
	if err != nil { writeError(w, 500, "token_generation_failed", "Collector enrollment could not be created."); return }
	tokenHash := sha256.Sum256([]byte(token))
	ctx, cancel := requestContext(r); defer cancel()
	tx, err := s.db.Begin(ctx)
	if err != nil { writeError(w, 503, "temporarily_unavailable", "Please try again shortly."); return }
	defer func(){ _ = tx.Rollback(ctx) }()
	var collectorID string
	err = tx.QueryRow(ctx, `INSERT INTO collectors
		(organization_id, site_id, name, enrollment_token_hash, enrollment_expires_at)
		VALUES ($1, NULLIF($2::text,'')::uuid, $3, $4, now() + interval '15 minutes')
		RETURNING id::text`, scope.ID, input.SiteID, input.Name, tokenHash[:]).Scan(&collectorID)
	if err != nil {
		writeError(w, 500, "collector_create_failed", "The collector could not be created.")
		return
	}
	for _, deviceID := range input.DeviceIDs {
		tag, insertErr := tx.Exec(ctx, `INSERT INTO collector_device_assignments (organization_id, collector_id, device_id)
			SELECT $1, $2, d.id FROM devices d
			WHERE d.organization_id=$1 AND d.id=$3 AND d.monitoring_enabled=true
			AND ($4::text='' OR d.site_id=NULLIF($4::text,'')::uuid)`, scope.ID, collectorID, deviceID, input.SiteID)
		if insertErr != nil || tag.RowsAffected() != 1 {
			writeError(w, 400, "invalid_device_assignment", "Every assigned device must be enabled for monitoring and belong to this organization and selected site.")
			return
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO collector_audit_events (organization_id, collector_id, actor_user_id, event_type)
		VALUES ($1,$2,$3,'created')`, scope.ID, collectorID, mustIdentityID(r))
	if err != nil { writeError(w, 500, "collector_audit_failed", "The collector could not be created."); return }
	if err = tx.Commit(ctx); err != nil { writeError(w, 500, "collector_create_failed", "The collector could not be created."); return }
	writeJSON(w, http.StatusCreated, map[string]any{
		"collector_id": collectorID, "name": input.Name, "status": "pending",
		"enrollment_token": token, "expires_at": time.Now().UTC().Add(collectorEnrollmentLifetime),
		"warning": "This token is displayed once. Copy it now and store it securely.",
	})
}

func mustIdentityID(r *http.Request) string {
	user, _ := identityFromContext(r.Context())
	return user.ID
}

func (s *Server) listCollectors(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok { writeError(w, 500, "organization_scope_missing", "Organization access could not be verified."); return }
	ctx, cancel := requestContext(r); defer cancel()
	rows, err := s.db.Query(ctx, `SELECT id::text,name,site_id::text,status,COALESCE(agent_version,''),last_seen_at,created_at,enrolled_at,revoked_at
		FROM collectors WHERE organization_id=$1 ORDER BY created_at DESC LIMIT 200`, scope.ID)
	if err != nil { writeError(w, 500, "collectors_load_failed", "Collectors could not be loaded."); return }
	defer rows.Close()
	items := make([]collectorRecord, 0)
	for rows.Next() {
		var item collectorRecord
		var siteID *string
		if err := rows.Scan(&item.ID,&item.Name,&siteID,&item.Status,&item.AgentVersion,&item.LastSeenAt,&item.CreatedAt,&item.EnrolledAt,&item.RevokedAt); err != nil {
			writeError(w,500,"collectors_load_failed","Collectors could not be loaded."); return
		}
		item.SiteID = siteID
		items = append(items,item)
	}
	if rows.Err()!=nil { writeError(w,500,"collectors_load_failed","Collectors could not be loaded."); return }
	writeJSON(w,200,map[string]any{"collectors":items,"count":len(items)})
}

func (s *Server) enrollCollector(w http.ResponseWriter, r *http.Request) {
	var input struct { Token string `json:"token"` }
	if err:=decodeJSON(w,r,&input); err!=nil || len(input.Token)!=64 {
		writeError(w,400,"invalid_enrollment","A valid enrollment token is required."); return
	}
	hash:=sha256.Sum256([]byte(input.Token))
	credential,err:=randomSecret(32)
	if err!=nil { writeError(w,500,"credential_generation_failed","Collector enrollment could not be completed."); return }
	credentialHash:=sha256.Sum256([]byte(credential))
	ctx,cancel:=requestContext(r); defer cancel()
	tx,err:=s.db.Begin(ctx)
	if err!=nil { writeError(w,503,"temporarily_unavailable","Please try again shortly."); return }
	defer func(){ _=tx.Rollback(ctx) }()
	var collectorID,orgID string
	err=tx.QueryRow(ctx,`UPDATE collectors SET status='active', enrollment_token_hash=NULL, enrollment_expires_at=NULL,
		credential_hash=$1, credential_version=1, enrolled_at=now(), updated_at=now()
		WHERE enrollment_token_hash=$2 AND status='pending' AND enrollment_expires_at>now()
		RETURNING id::text,organization_id::text`,credentialHash[:],hash[:]).Scan(&collectorID,&orgID)
	if errors.Is(err,pgx.ErrNoRows) { writeError(w,401,"invalid_enrollment","The enrollment token is invalid, expired, or already used."); return }
	if err!=nil { writeError(w,500,"enrollment_failed","Collector enrollment could not be completed."); return }
	_,err=tx.Exec(ctx,`INSERT INTO collector_audit_events (organization_id,collector_id,event_type) VALUES ($1,$2,'enrolled')`,orgID,collectorID)
	if err!=nil { writeError(w,500,"enrollment_failed","Collector enrollment could not be completed."); return }
	if err=tx.Commit(ctx); err!=nil { writeError(w,500,"enrollment_failed","Collector enrollment could not be completed."); return }
	writeJSON(w,200,map[string]any{"collector_id":collectorID,"credential":credential,"credential_version":1,"message":"Store this credential securely. It cannot be retrieved again."})
}

func (s *Server) collectorAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		header:=r.Header.Get("Authorization")
		if !strings.HasPrefix(header,"Bearer ") { writeError(w,401,"collector_unauthorized","Collector authentication is required."); return }
		credential:=strings.TrimSpace(strings.TrimPrefix(header,"Bearer "))
		if len(credential)!=64 { writeError(w,401,"collector_unauthorized","Collector authentication is required."); return }
		version,err:=strconv.ParseInt(r.Header.Get("X-Netcore-Credential-Version"),10,64)
		if err!=nil || version<1 { writeError(w,401,"collector_unauthorized","Collector authentication is required."); return }
		ts,err:=strconv.ParseInt(r.Header.Get("X-Netcore-Timestamp"),10,64)
		now:=time.Now().UTC()
		if err!=nil || now.Sub(time.Unix(ts,0))>collectorClockSkew || time.Unix(ts,0).Sub(now)>collectorClockSkew {
			writeError(w,401,"collector_timestamp_invalid","Request timestamp is outside the allowed clock-skew window."); return
		}
		nonce:=r.Header.Get("X-Netcore-Nonce")
		if len(nonce)<32 || len(nonce)>128 { writeError(w,401,"collector_nonce_invalid","A unique request nonce is required."); return }
		body, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if readErr != nil { writeError(w, 413, "collector_body_too_large", "Collector request body is too large."); return }
		r.Body.Close()
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		key, decodeErr := hex.DecodeString(credential)
		if decodeErr != nil { writeError(w,401,"collector_unauthorized","Collector authentication is required."); return }
		mac := hmac.New(sha256.New, key)
		_, _ = mac.Write([]byte(r.Method+"\n"+r.URL.EscapedPath()+"\n"+strconv.FormatInt(ts,10)+"\n"+nonce+"\n"))
		_, _ = mac.Write(body)
		expectedSignature := hex.EncodeToString(mac.Sum(nil))
		providedSignature := r.Header.Get("X-Netcore-Signature")
		if len(providedSignature) != len(expectedSignature) || subtle.ConstantTimeCompare([]byte(providedSignature), []byte(expectedSignature)) != 1 {
			writeError(w,401,"collector_signature_invalid","Collector request signature is invalid."); return
		}
		hash:=sha256.Sum256([]byte(credential))
		nonceHash:=sha256.Sum256([]byte(nonce))
		ctx,cancel:=requestContext(r); defer cancel()
		var collectorID,orgID string
		err=s.db.QueryRow(ctx,`SELECT id::text,organization_id::text FROM collectors
			WHERE credential_hash=$1 AND credential_version=$2 AND status='active'`,hash[:],version).Scan(&collectorID,&orgID)
		if errors.Is(err,pgx.ErrNoRows) { writeError(w,401,"collector_unauthorized","Collector authentication is invalid or revoked."); return }
		if err!=nil { writeError(w,500,"collector_auth_unavailable","Collector authentication could not be verified."); return }
		_,err=s.db.Exec(ctx,`INSERT INTO collector_request_nonces (collector_id,nonce_hash,expires_at)
			VALUES ($1,$2,$3)`,collectorID,nonceHash[:],now.Add(collectorClockSkew*2))
		var pgErr *pgconn.PgError
		if errors.As(err,&pgErr) && pgErr.Code=="23505" { writeError(w,409,"collector_replay_detected","This request nonce has already been used."); return }
		if err!=nil { writeError(w,500,"collector_auth_unavailable","Collector request could not be authenticated."); return }
		ctx = context.WithValue(ctx, collectorContextKey{}, collectorIdentity{ID:collectorID,OrganizationID:orgID})
		next.ServeHTTP(w,r.WithContext(ctx))
	})
}

type collectorIdentity struct { ID string; OrganizationID string }
type collectorContextKey struct{}

type collectorMeasurementRequest struct {
	Measurements []struct {
		MeasurementID string `json:"measurement_id"`
		DeviceID string `json:"device_id"`
		CheckType string `json:"check_type"`
		Result string `json:"result"`
		ObservedAt time.Time `json:"observed_at"`
		LatencyMS *float64 `json:"latency_ms"`
		PacketsSent int `json:"packets_sent"`
		PacketsReceived int `json:"packets_received"`
		ConfigVersion int64 `json:"config_version"`
	} `json:"measurements"`
}

func (s *Server) ingestCollectorMeasurements(w http.ResponseWriter, r *http.Request) {
	identity, ok := r.Context().Value(collectorContextKey{}).(collectorIdentity)
	if !ok { writeError(w,500,"collector_scope_missing","Collector identity could not be verified."); return }
	var input collectorMeasurementRequest
	if err := decodeJSON(w,r,&input); err != nil { writeError(w,400,"invalid_request","Provide a valid measurement batch."); return }
	if len(input.Measurements)==0 || len(input.Measurements)>100 { writeError(w,400,"invalid_batch_size","Submit between 1 and 100 measurements."); return }
	ctx,cancel:=requestContext(r); defer cancel()
	tx,err:=s.db.Begin(ctx)
	if err!=nil { writeError(w,503,"temporarily_unavailable","Please try again shortly."); return }
	defer func(){ _=tx.Rollback(ctx) }()
	accepted,duplicates:=0,0
	evaluateDevices:=map[string]bool{}
	for _,m:=range input.Measurements {
		if !organizationIDPattern.MatchString(m.DeviceID) || !organizationIDPattern.MatchString(m.MeasurementID) ||
			m.CheckType!="icmp" || (m.Result!="success" && m.Result!="timeout" && m.Result!="error") ||
			m.PacketsSent<1 || m.PacketsSent>20 || m.PacketsReceived<0 || m.PacketsReceived>m.PacketsSent ||
			m.ConfigVersion!=collectorConfigVersion || m.ObservedAt.IsZero() ||
			time.Since(m.ObservedAt)>10*time.Minute || m.ObservedAt.Sub(time.Now())>2*time.Minute ||
			(m.Result=="success" && m.PacketsReceived==0) || (m.Result!="success" && m.PacketsReceived!=0) {
			writeError(w,400,"invalid_measurement","A measurement contains invalid fields or is outside the accepted time window."); return
		}
		if m.LatencyMS!=nil && (*m.LatencyMS<0 || *m.LatencyMS>600000) {
			writeError(w,400,"invalid_latency","Latency must be between 0 and 600000 milliseconds."); return
		}
		var assigned bool
		if err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM collector_device_assignments a JOIN devices d ON d.id=a.device_id AND d.organization_id=a.organization_id WHERE a.organization_id=$1 AND a.collector_id=$2 AND a.device_id=$3 AND d.monitoring_enabled=true)`,identity.OrganizationID,identity.ID,m.DeviceID).Scan(&assigned); err!=nil {
			writeError(w,500,"measurement_validation_failed","Measurement assignment could not be verified."); return
		}
		if !assigned { writeError(w,403,"device_not_assigned","Collector is not assigned to this enabled device."); return }
		tag,insertErr:=tx.Exec(ctx,`INSERT INTO collector_measurements
			(organization_id,collector_id,device_id,measurement_id,check_type,result,observed_at,latency_ms,packets_sent,packets_received,config_version)
			VALUES ($1,$2,$3,$4,'icmp',$5,$6,$7,$8,$9,$10) ON CONFLICT (collector_id,measurement_id) DO NOTHING`,
			identity.OrganizationID,identity.ID,m.DeviceID,m.MeasurementID,m.Result,m.ObservedAt,m.LatencyMS,m.PacketsSent,m.PacketsReceived,m.ConfigVersion)
		if insertErr!=nil { writeError(w,500,"measurement_store_failed","Measurements could not be stored."); return }
		if tag.RowsAffected()==0 { duplicates++; continue }
		accepted++
		// Collector-side execution errors do not prove that the target is offline.
		// Only a successful echo or a completed timeout changes device availability.
		if m.Result == "error" {
			continue
		}
		status := "unreachable"
		if m.Result == "success" {
			status = "online"
		}
		evaluateDevices[m.DeviceID] = true
		if _, err = tx.Exec(ctx, `UPDATE devices SET status=$1,last_seen_at=CASE WHEN $1='online' THEN $2 ELSE last_seen_at END,updated_at=now() WHERE id=$3 AND organization_id=$4`, status, m.ObservedAt, m.DeviceID, identity.OrganizationID); err != nil {
			writeError(w,500,"device_status_update_failed","Device status could not be updated."); return
		}
	}
	for deviceID := range evaluateDevices {
		if err = evaluateDeviceAlertRules(ctx, tx, identity.OrganizationID, deviceID); err != nil {
			writeError(w,500,"alert_evaluation_failed","Measurements were not committed because alert evaluation failed."); return
		}
	}
	if err=tx.Commit(ctx); err!=nil { writeError(w,500,"measurement_commit_failed","Measurements could not be committed."); return }
	writeJSON(w,200,map[string]int{"accepted":accepted,"duplicates":duplicates})
}

func (s *Server) collectorHeartbeat(w http.ResponseWriter,r *http.Request) {
	identity,ok:=r.Context().Value(collectorContextKey{}).(collectorIdentity)
	if !ok { writeError(w,500,"collector_scope_missing","Collector identity could not be verified."); return }
	var input struct { AgentVersion string `json:"agent_version"` }
	if err:=decodeJSON(w,r,&input); err!=nil { writeError(w,400,"invalid_request","Provide a valid JSON request."); return }
	input.AgentVersion=strings.TrimSpace(input.AgentVersion)
	if len(input.AgentVersion)<1 || len(input.AgentVersion)>64 { writeError(w,400,"invalid_agent_version","Agent version must be between 1 and 64 characters."); return }
	ctx,cancel:=requestContext(r); defer cancel()
	tag,err:=s.db.Exec(ctx,`UPDATE collectors SET last_seen_at=now(),agent_version=$1,updated_at=now()
		WHERE id=$2 AND organization_id=$3 AND status='active'`,input.AgentVersion,identity.ID,identity.OrganizationID)
	if err!=nil { writeError(w,500,"heartbeat_failed","Collector heartbeat could not be saved."); return }
	if tag.RowsAffected()!=1 { writeError(w,401,"collector_unauthorized","Collector is no longer active."); return }
	writeJSON(w,200,map[string]any{"status":"ok","server_time":time.Now().UTC()})
}


func (s *Server) rotateCollector(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok { writeError(w, 500, "organization_scope_missing", "Organization access could not be verified."); return }
	id := r.PathValue("collectorID")
	if !organizationIDPattern.MatchString(id) { writeError(w, 400, "invalid_collector_id", "A valid collector ID is required."); return }
	credential, err := randomSecret(32)
	if err != nil { writeError(w, 500, "credential_generation_failed", "Collector credentials could not be rotated."); return }
	hash := sha256.Sum256([]byte(credential))
	ctx, cancel := requestContext(r); defer cancel()
	tx, err := s.db.Begin(ctx)
	if err != nil { writeError(w, 503, "temporarily_unavailable", "Please try again shortly."); return }
	defer func(){ _ = tx.Rollback(ctx) }()
	var version int64
	err = tx.QueryRow(ctx, `UPDATE collectors SET credential_hash=$1, credential_version=credential_version+1, updated_at=now()
		WHERE id=$2 AND organization_id=$3 AND status='active'
		RETURNING credential_version`, hash[:], id, scope.ID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) { writeError(w, 404, "collector_not_found", "An active collector was not found."); return }
	if err != nil { writeError(w, 500, "collector_rotate_failed", "Collector credentials could not be rotated."); return }
	_, err = tx.Exec(ctx, `INSERT INTO collector_audit_events (organization_id,collector_id,actor_user_id,event_type)
		VALUES ($1,$2,$3,'rotated')`, scope.ID, id, mustIdentityID(r))
	if err != nil { writeError(w, 500, "collector_rotate_failed", "Collector credentials could not be rotated."); return }
	if err = tx.Commit(ctx); err != nil { writeError(w, 500, "collector_rotate_failed", "Collector credentials could not be rotated."); return }
	writeJSON(w, 200, map[string]any{"collector_id":id,"credential":credential,"credential_version":version,
		"message":"The previous credential is now invalid. Store this new credential securely."})
}

func (s *Server) revokeCollector(w http.ResponseWriter,r *http.Request) {
	scope,ok:=organizationFromContext(r.Context())
	if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
	id:=r.PathValue("collectorID")
	if !organizationIDPattern.MatchString(id) { writeError(w,400,"invalid_collector_id","A valid collector ID is required."); return }
	ctx,cancel:=requestContext(r); defer cancel()
	tx,err:=s.db.Begin(ctx)
	if err!=nil { writeError(w,503,"temporarily_unavailable","Please try again shortly."); return }
	defer func(){ _=tx.Rollback(ctx) }()
	tag,err:=tx.Exec(ctx,`UPDATE collectors SET status='revoked',enrollment_token_hash=NULL,enrollment_expires_at=NULL,
		credential_hash=NULL,revoked_at=now(),updated_at=now()
		WHERE id=$1 AND organization_id=$2 AND status<>'revoked'`,id,scope.ID)
	if err!=nil { writeError(w,500,"collector_revoke_failed","Collector could not be revoked."); return }
	if tag.RowsAffected()==0 { writeError(w,404,"collector_not_found","Collector was not found."); return }
	_,err=tx.Exec(ctx,`INSERT INTO collector_audit_events (organization_id,collector_id,actor_user_id,event_type)
		VALUES ($1,$2,$3,'revoked')`,scope.ID,id,mustIdentityID(r))
	if err!=nil { writeError(w,500,"collector_revoke_failed","Collector could not be revoked."); return }
	if err=tx.Commit(ctx); err!=nil { writeError(w,500,"collector_revoke_failed","Collector could not be revoked."); return }
	writeJSON(w,200,map[string]string{"status":"revoked","collector_id":id})
}
