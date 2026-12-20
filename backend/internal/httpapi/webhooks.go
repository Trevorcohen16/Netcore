package httpapi

import (
 "errors"
 "net/http"
 "strings"
 "time"
 "github.com/Trevorcohen16/Netcore/backend/internal/notification"
)

type webhookEndpoint struct {
 ID string `json:"id"`
 Label string `json:"label"`
 URL string `json:"url"`
 Enabled bool `json:"enabled"`
 Events []string `json:"events"`
 CreatedAt time.Time `json:"created_at"`
 UpdatedAt time.Time `json:"updated_at"`
}
type webhookEndpointInput struct { Label string `json:"label"`; URL string `json:"url"`; Events []string `json:"events"` }

func (s *Server) webhookEncryptionReady(w http.ResponseWriter) bool {
 if s.webhookCipher==nil { writeError(w,503,"webhook_encryption_unavailable","Webhook secret encryption is not configured on this API instance."); return false }; return true
}
func validateWebhookEvents(events []string)([]string,error){
 if len(events)==0 { return []string{"incident.created","incident.recovered"},nil }
 if len(events)>2 { return nil,errors.New("only incident.created and incident.recovered events are supported") }
 normalized:=make([]string,0,len(events)); seen:=map[string]bool{}; for _,e:=range events { e=strings.TrimSpace(e); if (e!="incident.created"&&e!="incident.recovered")||seen[e] { return nil,errors.New("events must be unique incident.created or incident.recovered values") }; seen[e]=true; normalized=append(normalized,e) }; return normalized,nil
}
func (s *Server) listWebhookEndpoints(w http.ResponseWriter,r *http.Request){
 scope,ok:=organizationFromContext(r.Context()); if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
 ctx,cancel:=requestContext(r); defer cancel()
 rows,err:=s.db.Query(ctx,`SELECT id::text,label,url,enabled,subscribed_events,created_at,updated_at FROM notification_webhook_endpoints WHERE organization_id=$1 ORDER BY created_at DESC LIMIT 100`,scope.ID)
 if err!=nil { writeError(w,500,"webhooks_load_failed","Webhook endpoints could not be loaded."); return }; defer rows.Close()
 items:=make([]webhookEndpoint,0); for rows.Next(){ var x webhookEndpoint; if err:=rows.Scan(&x.ID,&x.Label,&x.URL,&x.Enabled,&x.Events,&x.CreatedAt,&x.UpdatedAt); err!=nil { writeError(w,500,"webhooks_load_failed","Webhook endpoints could not be loaded."); return }; items=append(items,x) }
 if rows.Err()!=nil { writeError(w,500,"webhooks_load_failed","Webhook endpoints could not be loaded."); return }; writeJSON(w,200,map[string]any{"endpoints":items,"count":len(items)})
}
func (s *Server) createWebhookEndpoint(w http.ResponseWriter,r *http.Request){
 if !s.webhookEncryptionReady(w){return}; scope,ok:=organizationFromContext(r.Context()); if !ok {writeError(w,500,"organization_scope_missing","Organization access could not be verified.");return}
 var in webhookEndpointInput; if err:=decodeJSON(w,r,&in); err!=nil {writeError(w,400,"invalid_request","Provide a valid webhook endpoint.");return}
 in.Label=strings.TrimSpace(in.Label); if len(in.Label)<1||len(in.Label)>100 {writeError(w,400,"invalid_label","Label must be between 1 and 100 characters.");return}
 u,err:=notification.ValidateWebhookURL(in.URL); if err!=nil {writeError(w,400,"invalid_webhook_url","Use a public HTTPS URL on port 443 without credentials, query, or fragment.");return}
 events,err:=validateWebhookEvents(in.Events); if err!=nil {writeError(w,400,"invalid_webhook_events",err.Error());return}
 secret,err:=notification.GenerateWebhookSecret(); if err!=nil {writeError(w,500,"webhook_secret_generation_failed","Webhook secret could not be generated.");return}
 ctx,cancel:=requestContext(r); defer cancel(); tx,err:=s.db.Begin(ctx); if err!=nil {writeError(w,503,"temporarily_unavailable","Please try again shortly.");return}; defer func(){_=tx.Rollback(ctx)}()
 var id string; if err=tx.QueryRow(ctx,"SELECT gen_random_uuid()::text").Scan(&id); err!=nil {writeError(w,500,"webhook_create_failed","Webhook endpoint could not be created.");return}
 envelope,err:=s.webhookCipher.Encrypt(secret,scope.ID+":"+id); if err!=nil {writeError(w,500,"webhook_secret_encryption_failed","Webhook endpoint could not be created.");return}
 item:=webhookEndpoint{ID:id,Label:in.Label,URL:u.String(),Enabled:true,Events:events}
 err=tx.QueryRow(ctx,`INSERT INTO notification_webhook_endpoints(organization_id,id,label,url,encrypted_secret,encryption_key_id,subscribed_events) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING created_at,updated_at`,scope.ID,id,in.Label,u.String(),envelope,s.webhookKeyID,events).Scan(&item.CreatedAt,&item.UpdatedAt)
 if err!=nil {writeError(w,500,"webhook_create_failed","Webhook endpoint could not be created.");return}
 _,err=tx.Exec(ctx,`INSERT INTO notification_webhook_audit_events(organization_id,endpoint_id,actor_user_id,event_type) VALUES($1,$2,$3,'created')`,scope.ID,id,mustIdentityID(r)); if err!=nil {writeError(w,500,"webhook_audit_failed","Webhook endpoint could not be created.");return}
 if err=tx.Commit(ctx);err!=nil {writeError(w,500,"webhook_create_failed","Webhook endpoint could not be created.");return}
 w.Header().Set("Cache-Control","no-store"); writeJSON(w,201,map[string]any{"endpoint":item,"signing_secret":secret,"warning":"Copy this secret now. It will not be shown again."})
}
func (s *Server) rotateWebhookSecret(w http.ResponseWriter,r *http.Request){
 if !s.webhookEncryptionReady(w){return}; scope,ok:=organizationFromContext(r.Context());if !ok {writeError(w,500,"organization_scope_missing","Organization access could not be verified.");return}
 id:=r.PathValue("endpointID");if !organizationIDPattern.MatchString(id){writeError(w,400,"invalid_endpoint_id","A valid endpoint ID is required.");return}
 secret,err:=notification.GenerateWebhookSecret();if err!=nil {writeError(w,500,"webhook_secret_generation_failed","Webhook secret could not be generated.");return}
 envelope,err:=s.webhookCipher.Encrypt(secret,scope.ID+":"+id);if err!=nil {writeError(w,500,"webhook_secret_encryption_failed","Webhook secret could not be rotated.");return}
 ctx,cancel:=requestContext(r);defer cancel();tx,err:=s.db.Begin(ctx);if err!=nil {writeError(w,503,"temporarily_unavailable","Please try again shortly.");return};defer func(){_=tx.Rollback(ctx)}()
 tag,err:=tx.Exec(ctx,`UPDATE notification_webhook_endpoints SET encrypted_secret=$1,encryption_key_id=$2,updated_at=now() WHERE organization_id=$3 AND id=$4 AND enabled=true`,envelope,s.webhookKeyID,scope.ID,id)
 if err!=nil {writeError(w,500,"webhook_secret_rotation_failed","Webhook secret could not be rotated.");return};if tag.RowsAffected()!=1 {writeError(w,404,"webhook_not_found","An active webhook endpoint was not found.");return}
 _,err=tx.Exec(ctx,`INSERT INTO notification_webhook_audit_events(organization_id,endpoint_id,actor_user_id,event_type) VALUES($1,$2,$3,'secret_rotated')`,scope.ID,id,mustIdentityID(r));if err!=nil {writeError(w,500,"webhook_audit_failed","Webhook secret could not be rotated.");return}
 if err=tx.Commit(ctx);err!=nil {writeError(w,500,"webhook_secret_rotation_failed","Webhook secret could not be rotated.");return};w.Header().Set("Cache-Control","no-store");writeJSON(w,200,map[string]string{"endpoint_id":id,"signing_secret":secret,"warning":"The previous secret is now invalid. Copy this new secret; it will not be shown again."})
}
func (s *Server) revokeWebhookEndpoint(w http.ResponseWriter,r *http.Request){
 scope,ok:=organizationFromContext(r.Context());if !ok {writeError(w,500,"organization_scope_missing","Organization access could not be verified.");return};id:=r.PathValue("endpointID");if !organizationIDPattern.MatchString(id){writeError(w,400,"invalid_endpoint_id","A valid endpoint ID is required.");return}
 ctx,cancel:=requestContext(r);defer cancel();tx,err:=s.db.Begin(ctx);if err!=nil {writeError(w,503,"temporarily_unavailable","Please try again shortly.");return};defer func(){_=tx.Rollback(ctx)}()
 tag,err:=tx.Exec(ctx,`UPDATE notification_webhook_endpoints SET enabled=false,encrypted_secret=''::bytea,updated_at=now() WHERE organization_id=$1 AND id=$2 AND enabled=true`,scope.ID,id)
 if err!=nil {writeError(w,500,"webhook_revoke_failed","Webhook endpoint could not be revoked.");return};if tag.RowsAffected()!=1 {writeError(w,404,"webhook_not_found","An active webhook endpoint was not found.");return}
 _,err=tx.Exec(ctx,`UPDATE notification_webhook_deliveries SET status='permanent_failed',failed_at=now(),last_error_code='invalid_endpoint',lease_owner=NULL,lease_token=NULL,lease_expires_at=NULL WHERE organization_id=$1 AND endpoint_id=$2 AND status IN('pending','processing')`,scope.ID,id)
 if err!=nil {writeError(w,500,"webhook_revoke_failed","Webhook endpoint could not be revoked.");return}
 _,err=tx.Exec(ctx,`INSERT INTO notification_webhook_audit_events(organization_id,endpoint_id,actor_user_id,event_type) VALUES($1,$2,$3,'revoked')`,scope.ID,id,mustIdentityID(r));if err!=nil {writeError(w,500,"webhook_audit_failed","Webhook endpoint could not be revoked.");return}
 if err=tx.Commit(ctx);err!=nil {writeError(w,500,"webhook_revoke_failed","Webhook endpoint could not be revoked.");return};w.WriteHeader(http.StatusNoContent)
}
