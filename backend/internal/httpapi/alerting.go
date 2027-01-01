package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type alertRule struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Metric string `json:"metric"`
	Threshold *float64 `json:"threshold,omitempty"`
	Severity string `json:"severity"`
	Enabled bool `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type alertRuleInput struct {
	Name string `json:"name"`
	Metric string `json:"metric"`
	Threshold *float64 `json:"threshold"`
	Severity string `json:"severity"`
	Enabled *bool `json:"enabled"`
}

func validateAlertRule(input *alertRuleInput) error {
	input.Name = strings.TrimSpace(input.Name)
	input.Metric = strings.TrimSpace(input.Metric)
	input.Severity = strings.TrimSpace(input.Severity)
	if len(input.Name) < 2 || len(input.Name) > 120 { return errors.New("name must be between 2 and 120 characters") }
	switch input.Severity { case "info", "warning", "major", "critical": default: return errors.New("severity must be info, warning, major, or critical") }
	switch input.Metric {
	case "device_unreachable":
		if input.Threshold != nil { return errors.New("device_unreachable does not accept a threshold") }
	case "packet_loss":
		if input.Threshold == nil || *input.Threshold <= 0 || *input.Threshold > 100 { return errors.New("packet_loss threshold must be greater than 0 and at most 100") }
	case "latency":
		if input.Threshold == nil || *input.Threshold <= 0 || *input.Threshold > 600000 { return errors.New("latency threshold must be greater than 0 and at most 600000 milliseconds") }
	default: return errors.New("metric must be device_unreachable, packet_loss, or latency")
	}
	return nil
}

const alertRuleSelect = `SELECT id::text,name,metric,threshold,severity,enabled,created_at,updated_at FROM alert_rules`

func scanAlertRule(row interface{ Scan(...any) error }) (alertRule,error) {
	var item alertRule
	err:=row.Scan(&item.ID,&item.Name,&item.Metric,&item.Threshold,&item.Severity,&item.Enabled,&item.CreatedAt,&item.UpdatedAt)
	return item,err
}

func (s *Server) listAlertRules(w http.ResponseWriter,r *http.Request) {
	scope,ok:=organizationFromContext(r.Context()); if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
	ctx,cancel:=requestContext(r); defer cancel()
	rows,err:=s.db.Query(ctx,alertRuleSelect+` WHERE organization_id=$1 ORDER BY created_at DESC`,scope.ID)
	if err!=nil { writeError(w,500,"alert_rules_load_failed","Alert rules could not be loaded."); return }
	defer rows.Close()
	items:=make([]alertRule,0)
	for rows.Next(){ item,e:=scanAlertRule(rows); if e!=nil { writeError(w,500,"alert_rules_load_failed","Alert rules could not be loaded."); return }; items=append(items,item) }
	if rows.Err()!=nil { writeError(w,500,"alert_rules_load_failed","Alert rules could not be loaded."); return }
	writeJSON(w,200,map[string]any{"rules":items,"count":len(items)})
}

func (s *Server) createAlertRule(w http.ResponseWriter,r *http.Request) {
	scope,ok:=organizationFromContext(r.Context()); if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
	var input alertRuleInput
	if err:=decodeJSON(w,r,&input); err!=nil { writeError(w,400,"invalid_request","Provide a valid alert rule."); return }
	if err:=validateAlertRule(&input); err!=nil { writeError(w,400,"invalid_alert_rule",err.Error()); return }
	enabled:=true; if input.Enabled!=nil { enabled=*input.Enabled }
	ctx,cancel:=requestContext(r); defer cancel()
	item,err:=scanAlertRule(s.db.QueryRow(ctx,`INSERT INTO alert_rules (organization_id,name,metric,threshold,severity,enabled,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		RETURNING id::text,name,metric,threshold,severity,enabled,created_at,updated_at`,
		scope.ID,input.Name,input.Metric,input.Threshold,input.Severity,enabled,mustIdentityID(r)))
	if err!=nil { writeError(w,500,"alert_rule_create_failed","The alert rule could not be created."); return }
	writeJSON(w,201,item)
}

func (s *Server) updateAlertRule(w http.ResponseWriter,r *http.Request) {
	scope,ok:=organizationFromContext(r.Context()); if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
	id:=r.PathValue("ruleID"); if !organizationIDPattern.MatchString(id) { writeError(w,400,"invalid_rule_id","A valid rule ID is required."); return }
	var input alertRuleInput
	if err:=decodeJSON(w,r,&input); err!=nil { writeError(w,400,"invalid_request","Provide a valid alert rule."); return }
	if err:=validateAlertRule(&input); err!=nil { writeError(w,400,"invalid_alert_rule",err.Error()); return }
	ctx,cancel:=requestContext(r); defer cancel()
	enabled:=true; if input.Enabled!=nil { enabled=*input.Enabled }
	item,err:=scanAlertRule(s.db.QueryRow(ctx,`UPDATE alert_rules SET name=$1,metric=$2,threshold=$3,severity=$4,enabled=$5,updated_at=now()
		WHERE organization_id=$6 AND id=$7
		RETURNING id::text,name,metric,threshold,severity,enabled,created_at,updated_at`,
		input.Name,input.Metric,input.Threshold,input.Severity,enabled,scope.ID,id))
	if errors.Is(err,pgx.ErrNoRows) { writeError(w,404,"alert_rule_not_found","Alert rule was not found."); return }
	if err!=nil { writeError(w,500,"alert_rule_update_failed","Alert rule could not be updated."); return }
	writeJSON(w,200,item)
}

type incidentItem struct {
	ID string `json:"id"`
	SiteID *string `json:"site_id,omitempty"`
	DeviceID *string `json:"device_id,omitempty"`
	Title string `json:"title"`
	Description string `json:"description,omitempty"`
	Severity string `json:"severity"`
	Status string `json:"status"`
	AssignedUserID *string `json:"assigned_user_id,omitempty"`
	OpenedAt time.Time `json:"opened_at"`
	AcknowledgedAt *time.Time `json:"acknowledged_at,omitempty"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

const incidentSelect = `SELECT id::text,site_id::text,device_id::text,title,description,severity,status,assigned_user_id::text,opened_at,acknowledged_at,resolved_at FROM incidents`

func scanIncident(row interface{ Scan(...any) error }) (incidentItem,error) {
	var x incidentItem
	var site,device,description,assignee *string
	err:=row.Scan(&x.ID,&site,&device,&x.Title,&description,&x.Severity,&x.Status,&assignee,&x.OpenedAt,&x.AcknowledgedAt,&x.ResolvedAt)
	x.SiteID=site; x.DeviceID=device; x.Description=""; if description!=nil{x.Description=*description}; x.AssignedUserID=assignee
	return x,err
}

func (s *Server) listIncidents(w http.ResponseWriter,r *http.Request) {
	scope,ok:=organizationFromContext(r.Context()); if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
	status:=r.URL.Query().Get("status")
	if status!="" && status!="open" && status!="acknowledged" && status!="investigating" && status!="resolved" { writeError(w,400,"invalid_status","Choose open, acknowledged, investigating, or resolved."); return }
	ctx,cancel:=requestContext(r); defer cancel()
	rows,err:=s.db.Query(ctx,incidentSelect+` WHERE organization_id=$1 AND ($2='' OR status=$2) ORDER BY opened_at DESC LIMIT 200`,scope.ID,status)
	if err!=nil { writeError(w,500,"incidents_load_failed","Incidents could not be loaded."); return }
	defer rows.Close()
	items:=make([]incidentItem,0)
	for rows.Next(){ item,e:=scanIncident(rows); if e!=nil { writeError(w,500,"incidents_load_failed","Incidents could not be loaded."); return }; items=append(items,item) }
	if rows.Err()!=nil { writeError(w,500,"incidents_load_failed","Incidents could not be loaded."); return }
	writeJSON(w,200,map[string]any{"incidents":items,"count":len(items)})
}

func (s *Server) updateIncidentStatus(w http.ResponseWriter,r *http.Request) {
	scope,ok:=organizationFromContext(r.Context()); if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
	id:=r.PathValue("incidentID"); if !organizationIDPattern.MatchString(id) { writeError(w,400,"invalid_incident_id","A valid incident ID is required."); return }
	action:=r.PathValue("action")
	ctx,cancel:=requestContext(r); defer cancel()
	tx,err:=s.db.Begin(ctx); if err!=nil { writeError(w,503,"temporarily_unavailable","Please try again shortly."); return }; defer func(){_=tx.Rollback(ctx)}()
	var status string
	switch action { case "acknowledge": status="acknowledged"; case "investigate": status="investigating"; case "resolve": status="resolved"; default: writeError(w,404,"action_not_found","Incident action was not found."); return }
	var item incidentItem
	row:=tx.QueryRow(ctx,`UPDATE incidents SET status=$1,
		acknowledged_at=CASE WHEN $1='acknowledged' AND acknowledged_at IS NULL THEN now() ELSE acknowledged_at END,
		resolved_at=CASE WHEN $1='resolved' THEN now() ELSE NULL END
		WHERE organization_id=$2 AND id=$3 AND status<>'resolved'
		RETURNING id::text,site_id::text,device_id::text,title,description,severity,status,assigned_user_id::text,opened_at,acknowledged_at,resolved_at`,status,scope.ID,id)
	item,err=scanIncident(row)
	if errors.Is(err,pgx.ErrNoRows) { writeError(w,404,"incident_not_found","An active incident was not found."); return }
	if err!=nil { writeError(w,500,"incident_update_failed","Incident could not be updated."); return }
	_,err=tx.Exec(ctx,`INSERT INTO incident_events (organization_id,incident_id,actor_user_id,event_type,message)
		VALUES ($1,$2,$3,$4,$5)`,scope.ID,id,mustIdentityID(r),map[string]string{"acknowledge":"acknowledged","investigate":"investigating","resolve":"resolved"}[action],map[string]string{"acknowledge":"Incident acknowledged","investigate":"Investigation started","resolve":"Incident manually resolved"}[action])
	if err!=nil { writeError(w,500,"incident_event_failed","Incident activity could not be recorded."); return }
	if err=tx.Commit(ctx); err!=nil { writeError(w,500,"incident_update_failed","Incident could not be updated."); return }
	writeJSON(w,200,item)
}

func (s *Server) assignIncident(w http.ResponseWriter,r *http.Request) {
	scope,ok:=organizationFromContext(r.Context()); if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
	id:=r.PathValue("incidentID"); if !organizationIDPattern.MatchString(id) { writeError(w,400,"invalid_incident_id","A valid incident ID is required."); return }
	var input struct { UserID string `json:"user_id"` }
	if err:=decodeJSON(w,r,&input); err!=nil || !organizationIDPattern.MatchString(input.UserID) { writeError(w,400,"invalid_assignee","A valid organization member user_id is required."); return }
	ctx,cancel:=requestContext(r); defer cancel()
	tx,err:=s.db.Begin(ctx); if err!=nil { writeError(w,503,"temporarily_unavailable","Please try again shortly."); return }; defer func(){_=tx.Rollback(ctx)}()
	var member bool
	if err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM organization_memberships WHERE organization_id=$1 AND user_id=$2)`,scope.ID,input.UserID).Scan(&member); err!=nil { writeError(w,500,"assignee_check_failed","Assignee could not be verified."); return }
	if !member { writeError(w,400,"invalid_assignee","Assignee must belong to this organization."); return }
	tag,err:=tx.Exec(ctx,`UPDATE incidents SET assigned_user_id=$1 WHERE organization_id=$2 AND id=$3 AND status<>'resolved'`,input.UserID,scope.ID,id)
	if err!=nil { writeError(w,500,"incident_assign_failed","Incident could not be assigned."); return }
	if tag.RowsAffected()!=1 { writeError(w,404,"incident_not_found","An active incident was not found."); return }
	_,err=tx.Exec(ctx,`INSERT INTO incident_events (organization_id,incident_id,actor_user_id,event_type,message,metadata)
		VALUES ($1,$2,$3,'assigned','Incident assigned',jsonb_build_object('user_id',$4::text))`,scope.ID,id,mustIdentityID(r),input.UserID)
	if err!=nil { writeError(w,500,"incident_event_failed","Incident activity could not be recorded."); return }
	if err=tx.Commit(ctx); err!=nil { writeError(w,500,"incident_assign_failed","Incident could not be assigned."); return }
	writeJSON(w,200,map[string]string{"status":"assigned","incident_id":id,"user_id":input.UserID})
}

func (s *Server) commentIncident(w http.ResponseWriter,r *http.Request) {
	scope,ok:=organizationFromContext(r.Context()); if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
	id:=r.PathValue("incidentID"); if !organizationIDPattern.MatchString(id) { writeError(w,400,"invalid_incident_id","A valid incident ID is required."); return }
	var input struct { Message string `json:"message"` }
	if err:=decodeJSON(w,r,&input); err!=nil { writeError(w,400,"invalid_request","Provide an incident comment."); return }
	input.Message=strings.TrimSpace(input.Message)
	if len(input.Message)<1 || len(input.Message)>4000 { writeError(w,400,"invalid_comment","Comment must be between 1 and 4000 characters."); return }
	ctx,cancel:=requestContext(r); defer cancel()
	tag,err:=s.db.Exec(ctx,`INSERT INTO incident_events (organization_id,incident_id,actor_user_id,event_type,message)
		SELECT $1,id,$3,'commented',$4 FROM incidents WHERE organization_id=$1 AND id=$2`,scope.ID,id,mustIdentityID(r),input.Message)
	if err!=nil { writeError(w,500,"incident_comment_failed","Comment could not be saved."); return }
	if tag.RowsAffected()!=1 { writeError(w,404,"incident_not_found","Incident was not found."); return }
	writeJSON(w,201,map[string]string{"status":"commented","incident_id":id})
}

func (s *Server) incidentTimeline(w http.ResponseWriter,r *http.Request) {
	scope,ok:=organizationFromContext(r.Context()); if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
	id:=r.PathValue("incidentID"); if !organizationIDPattern.MatchString(id) { writeError(w,400,"invalid_incident_id","A valid incident ID is required."); return }
	ctx,cancel:=requestContext(r); defer cancel()
	rows,err:=s.db.Query(ctx,`SELECT e.id,e.event_type,e.message,e.actor_user_id::text,e.created_at
		FROM incident_events e JOIN incidents i ON i.id=e.incident_id AND i.organization_id=e.organization_id
		WHERE e.organization_id=$1 AND e.incident_id=$2 ORDER BY e.created_at ASC LIMIT 500`,scope.ID,id)
	if err!=nil { writeError(w,500,"incident_timeline_failed","Incident timeline could not be loaded."); return }
	defer rows.Close()
	type event struct { ID int64 `json:"id"`; Type string `json:"type"`; Message *string `json:"message,omitempty"`; ActorID *string `json:"actor_user_id,omitempty"`; CreatedAt time.Time `json:"created_at"` }
	items:=make([]event,0)
	for rows.Next(){ var e event; if err:=rows.Scan(&e.ID,&e.Type,&e.Message,&e.ActorID,&e.CreatedAt); err!=nil { writeError(w,500,"incident_timeline_failed","Incident timeline could not be loaded."); return }; items=append(items,e) }
	if rows.Err()!=nil { writeError(w,500,"incident_timeline_failed","Incident timeline could not be loaded."); return }
	writeJSON(w,200,map[string]any{"events":items,"count":len(items)})
}


// evaluateDeviceAlertRules runs in the same transaction as measurement ingestion.
// It creates one active incident per rule/device pair and resolves it on recovery.
func evaluateDeviceAlertRules(ctx context.Context, tx pgx.Tx, organizationID, deviceID string) error {
	var deviceName, siteID string
	if err := tx.QueryRow(ctx, `SELECT name,site_id::text FROM devices WHERE organization_id=$1 AND id=$2`, organizationID, deviceID).Scan(&deviceName,&siteID); err != nil { return err }
	rows,err:=tx.Query(ctx,`SELECT id::text,name,metric,threshold,severity FROM alert_rules WHERE organization_id=$1 AND enabled=true ORDER BY created_at`,organizationID)
	if err!=nil{return err}
	type rule struct { ID,Name,Metric,Severity string; Threshold *float64 }
	rules:=make([]rule,0)
	for rows.Next(){var x rule;if err:=rows.Scan(&x.ID,&x.Name,&x.Metric,&x.Threshold,&x.Severity);err!=nil{rows.Close();return err};rules=append(rules,x)}
	if err:=rows.Err();err!=nil{rows.Close();return err};rows.Close()

	var recent,timeouts int64
	var packetsSent,packetsReceived int64
	var averageLatency *float64
	err=tx.QueryRow(ctx,`SELECT
		(SELECT count(*) FROM (SELECT result FROM collector_measurements WHERE organization_id=$1 AND device_id=$2
			AND result IN ('success','timeout') AND observed_at>=now()-interval '90 seconds'
			ORDER BY observed_at DESC LIMIT 3) latest),
		(SELECT count(*) FROM (SELECT result FROM collector_measurements WHERE organization_id=$1 AND device_id=$2
			AND result IN ('success','timeout') AND observed_at>=now()-interval '90 seconds'
			ORDER BY observed_at DESC LIMIT 3) latest WHERE result='timeout'),
		(SELECT COALESCE(sum(packets_sent),0) FROM collector_measurements WHERE organization_id=$1 AND device_id=$2
			AND result IN ('success','timeout') AND observed_at>=now()-interval '5 minutes'),
		(SELECT COALESCE(sum(packets_received),0) FROM collector_measurements WHERE organization_id=$1 AND device_id=$2
			AND result IN ('success','timeout') AND observed_at>=now()-interval '5 minutes'),
		(SELECT avg(latency_ms) FROM collector_measurements WHERE organization_id=$1 AND device_id=$2
			AND result='success' AND observed_at>=now()-interval '5 minutes')`,organizationID,deviceID).Scan(&recent,&timeouts,&packetsSent,&packetsReceived,&averageLatency)
	if err!=nil{return err}
	packetLoss:=float64(0)
	if packetsSent>0 { packetLoss=float64(packetsSent-packetsReceived)/float64(packetsSent)*100 }

	for _,item:=range rules {
		breached:=false
		switch item.Metric {
		case "device_unreachable":
			breached=recent==3 && timeouts==3
		case "packet_loss":
			breached=packetsSent>0 && packetLoss>=*item.Threshold
		case "latency":
			breached=averageLatency!=nil && *averageLatency>=*item.Threshold
		}
		key:=fmt.Sprintf("alert:%s:device:%s",item.ID,deviceID)
		if breached {
			var incidentID string
			err=tx.QueryRow(ctx,`INSERT INTO incidents (organization_id,site_id,device_id,title,description,severity,deduplication_key)
				VALUES ($1,$2,$3,$4,$5,$6,$7)
				ON CONFLICT (organization_id,deduplication_key) WHERE status<>'resolved' DO NOTHING
				RETURNING id::text`,organizationID,siteID,deviceID,fmt.Sprintf("%s: %s",item.Name,deviceName),
				fmt.Sprintf("Alert rule '%s' is currently breached (%s).",item.Name,item.Metric),item.Severity,key).Scan(&incidentID)
			if err==nil {
				_,err=tx.Exec(ctx,`INSERT INTO incident_events (organization_id,incident_id,event_type,message)
					VALUES ($1,$2,'created',$3)`,organizationID,incidentID,"Incident opened by alert rule "+item.Name)
				if err!=nil{return err}
				if _,err=tx.Exec(ctx,`INSERT INTO notification_outbox (organization_id,event_type,aggregate_id,payload,deduplication_key)
					SELECT $1,'incident.created',$2::uuid,
						jsonb_build_object('incident_id',$2::uuid::text,'title',i.title,'severity',i.severity,'status',i.status,'site_id',i.site_id::text,'device_id',i.device_id::text),
						'incident.created:'||$2::uuid::text
					FROM incidents i WHERE i.organization_id=$1 AND i.id=$2::uuid
					ON CONFLICT (organization_id,deduplication_key) DO NOTHING`,organizationID,incidentID);err!=nil{return err}
			} else if !errors.Is(err,pgx.ErrNoRows){return err}
		} else {
			var incidentID string
			err=tx.QueryRow(ctx,`UPDATE incidents SET status='resolved',resolved_at=now()
				WHERE organization_id=$1 AND deduplication_key=$2 AND status<>'resolved'
				RETURNING id::text`,organizationID,key).Scan(&incidentID)
			if err==nil {
				_,err=tx.Exec(ctx,`INSERT INTO incident_events (organization_id,incident_id,event_type,message)
					VALUES ($1,$2,'recovered',$3)`,organizationID,incidentID,"Monitoring recovered; alert rule is no longer breached.")
				if err!=nil{return err}
				if _,err=tx.Exec(ctx,`INSERT INTO notification_outbox (organization_id,event_type,aggregate_id,payload,deduplication_key)
					SELECT $1,'incident.recovered',$2::uuid,
						jsonb_build_object('incident_id',$2::uuid::text,'title',i.title,'severity',i.severity,'status',i.status,'site_id',i.site_id::text,'device_id',i.device_id::text),
						'incident.recovered:'||$2::uuid::text
					FROM incidents i WHERE i.organization_id=$1 AND i.id=$2::uuid
					ON CONFLICT (organization_id,deduplication_key) DO NOTHING`,organizationID,incidentID);err!=nil{return err}
			} else if !errors.Is(err,pgx.ErrNoRows){return err}
		}
	}
	return nil
}
