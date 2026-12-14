package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegisterRejectsWeakPasswordBeforeDatabaseAccess(t *testing.T) {
	handler := New(nil)
	body := `{"email":"person@example.com","password":"short","display_name":"Example User","organization_name":"Example ISP"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest { t.Fatalf("expected %d, got %d", http.StatusBadRequest, rec.Code) }
}

func TestRegisterRejectsUnknownJSONFields(t *testing.T) {
	handler := New(nil)
	body := `{"email":"person@example.com","password":"long-enough-password","display_name":"Example User","organization_name":"Example ISP","is_admin":true}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest { t.Fatalf("expected %d, got %d", http.StatusBadRequest, rec.Code) }
}
