package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

type inboxNotification struct {
	ID string `json:"id"`
	EventType string `json:"event_type"`
	Payload []byte `json:"payload"`
	CreatedAt time.Time `json:"created_at"`
	ReadAt *time.Time `json:"read_at,omitempty"`
}

func (s *Server) listNotifications(w http.ResponseWriter,r *http.Request) {
	scope,ok:=organizationFromContext(r.Context())
	if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
	user,ok:=identityFromContext(r.Context())
	if !ok { writeError(w,401,"unauthenticated","Sign in to continue."); return }
	limit:=50
	if raw:=r.URL.Query().Get("limit"); raw!="" {
		value,err:=strconv.Atoi(raw)
		if err!=nil || value<1 || value>100 { writeError(w,400,"invalid_limit","Limit must be between 1 and 100."); return }
		limit=value
	}
	unreadOnly:=false
	if raw:=r.URL.Query().Get("unread_only"); raw!="" {
		value,err:=strconv.ParseBool(raw)
		if err!=nil { writeError(w,400,"invalid_unread_filter","unread_only must be true or false."); return }
		unreadOnly=value
	}
	ctx,cancel:=requestContext(r); defer cancel()
	rows,err:=s.db.Query(ctx,`SELECT id::text,event_type,payload,created_at,read_at
		FROM notification_inbox
		WHERE organization_id=$1 AND user_id=$2 AND ($3=false OR read_at IS NULL)
		ORDER BY created_at DESC LIMIT $4`,scope.ID,user.ID,unreadOnly,limit)
	if err!=nil { writeError(w,500,"notifications_load_failed","Notifications could not be loaded."); return }
	defer rows.Close()
	items:=make([]inboxNotification,0)
	for rows.Next() {
		var item inboxNotification
		if err:=rows.Scan(&item.ID,&item.EventType,&item.Payload,&item.CreatedAt,&item.ReadAt);err!=nil {
			writeError(w,500,"notifications_load_failed","Notifications could not be loaded."); return
		}
		items=append(items,item)
	}
	if rows.Err()!=nil { writeError(w,500,"notifications_load_failed","Notifications could not be loaded."); return }
	var unread int
	if err:=s.db.QueryRow(ctx,`SELECT count(*) FROM notification_inbox WHERE organization_id=$1 AND user_id=$2 AND read_at IS NULL`,scope.ID,user.ID).Scan(&unread);err!=nil {
		writeError(w,500,"notifications_load_failed","Notifications could not be loaded."); return
	}
	writeJSON(w,200,map[string]any{"notifications":items,"count":len(items),"unread_count":unread})
}

func (s *Server) markNotificationRead(w http.ResponseWriter,r *http.Request) {
	scope,ok:=organizationFromContext(r.Context())
	if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
	user,ok:=identityFromContext(r.Context())
	if !ok { writeError(w,401,"unauthenticated","Sign in to continue."); return }
	id:=r.PathValue("notificationID")
	if !organizationIDPattern.MatchString(id) { writeError(w,400,"invalid_notification_id","A valid notification ID is required."); return }
	ctx,cancel:=requestContext(r); defer cancel()
	tag,err:=s.db.Exec(ctx,`UPDATE notification_inbox SET read_at=COALESCE(read_at,now())
		WHERE organization_id=$1 AND user_id=$2 AND id=$3`,scope.ID,user.ID,id)
	if err!=nil { writeError(w,500,"notification_update_failed","Notification could not be updated."); return }
	if tag.RowsAffected()!=1 { writeError(w,404,"notification_not_found","Notification was not found."); return }
	writeJSON(w,200,map[string]string{"status":"read","notification_id":id})
}

func (s *Server) markAllNotificationsRead(w http.ResponseWriter,r *http.Request) {
	scope,ok:=organizationFromContext(r.Context())
	if !ok { writeError(w,500,"organization_scope_missing","Organization access could not be verified."); return }
	user,ok:=identityFromContext(r.Context())
	if !ok { writeError(w,401,"unauthenticated","Sign in to continue."); return }
	ctx,cancel:=requestContext(r); defer cancel()
	tag,err:=s.db.Exec(ctx,`UPDATE notification_inbox SET read_at=now()
		WHERE organization_id=$1 AND user_id=$2 AND read_at IS NULL`,scope.ID,user.ID)
	if err!=nil { writeError(w,500,"notification_update_failed","Notifications could not be updated."); return }
	writeJSON(w,200,map[string]any{"status":"read","updated":tag.RowsAffected()})
}

var _ = strings.TrimSpace
