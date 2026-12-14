package httpapi

import (
	"context"
	"crypto/rand"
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
