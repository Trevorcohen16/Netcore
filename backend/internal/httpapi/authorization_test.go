package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRolePermissionMatrix(t *testing.T) {
	tests := []struct {
		role string
		permission permission
		want bool
	}{
		{"owner", permissionOrganizationManage, true},
		{"owner", permissionMembersManage, true},
		{"admin", permissionMembersManage, true},
		{"admin", permissionOrganizationManage, false},
		{"operator", permissionOperationsWrite, true},
		{"operator", permissionMembersManage, false},
		{"technician", permissionIncidentsWrite, true},
		{"technician", permissionOperationsWrite, false},
		{"viewer", permissionOrganizationRead, true},
		{"viewer", permissionIncidentsWrite, false},
		{"unknown", permissionOrganizationRead, false},
	}
	for _, tt := range tests {
		t.Run(tt.role+"/"+string(tt.permission), func(t *testing.T) {
			if got := hasPermission(tt.role, tt.permission); got != tt.want {
				t.Fatalf("hasPermission(%q, %q) = %v, want %v", tt.role, tt.permission, got, tt.want)
			}
		})
	}
}

func TestRequireAuthRejectsMissingSession(t *testing.T) {
	server := &Server{}
	handler := server.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("protected handler must not run")
	}))
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected %d, got %d", http.StatusUnauthorized, rec.Code)
	}
}

func TestIdentityContextHelpers(t *testing.T) {
	ctx := context.WithValue(context.Background(), identityContextKey{}, requestIdentity{
		User: authUser{ID: "user-1", Email: "user@example.com"},
	})
	user, ok := identityFromContext(ctx)
	if !ok || user.ID != "user-1" {
		t.Fatalf("identity context not returned: %#v, %v", user, ok)
	}
	if _, ok := organizationFromContext(ctx); ok {
		t.Fatal("organization scope should not exist before authorization")
	}
}
