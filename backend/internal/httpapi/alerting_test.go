package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateAlertRule(t *testing.T) {
	threshold := 25.0
	tests := []struct{name string; input alertRuleInput; valid bool}{
		{"unreachable",alertRuleInput{Name:"Device unavailable",Metric:"device_unreachable",Severity:"critical"},true},
		{"packet loss",alertRuleInput{Name:"Packet loss",Metric:"packet_loss",Threshold:&threshold,Severity:"warning"},true},
		{"latency missing threshold",alertRuleInput{Name:"Latency",Metric:"latency",Severity:"major"},false},
		{"unreachable with threshold",alertRuleInput{Name:"Unreachable",Metric:"device_unreachable",Threshold:&threshold,Severity:"critical"},false},
		{"invalid severity",alertRuleInput{Name:"Latency",Metric:"latency",Threshold:&threshold,Severity:"urgent"},false},
		{"invalid packet loss",alertRuleInput{Name:"Loss",Metric:"packet_loss",Threshold:func()*float64{x:=101.0;return &x}(),Severity:"warning"},false},
	}
	for _,tt:=range tests { t.Run(tt.name,func(t *testing.T){ err:=validateAlertRule(&tt.input); if (err==nil)!=tt.valid { t.Fatalf("valid=%v, error=%v",tt.valid,err) } }) }
}

func TestAlertAndIncidentRoutesRequireAuthentication(t *testing.T) {
	handler:=New(nil)
	routes:=[]struct{method,path,body string}{
		{http.MethodGet,"/api/v1/organizations/00000000-0000-4000-8000-000000000001/alert-rules",""},
		{http.MethodPost,"/api/v1/organizations/00000000-0000-4000-8000-000000000001/alert-rules",`{"name":"Ping down","metric":"device_unreachable","severity":"critical"}`},
		{http.MethodGet,"/api/v1/organizations/00000000-0000-4000-8000-000000000001/incidents",""},
		{http.MethodPost,"/api/v1/organizations/00000000-0000-4000-8000-000000000001/incidents/00000000-0000-4000-8000-000000000002/acknowledge","{}"},
		{http.MethodGet,"/api/v1/organizations/00000000-0000-4000-8000-000000000001/incidents/00000000-0000-4000-8000-000000000002/timeline",""},
	}
	for _,route:=range routes { req:=httptest.NewRequest(route.method,route.path,strings.NewReader(route.body)); rec:=httptest.NewRecorder(); handler.ServeHTTP(rec,req); if rec.Code!=http.StatusUnauthorized { t.Errorf("%s %s: expected 401, got %d",route.method,route.path,rec.Code) } }
}
