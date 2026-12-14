package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthEndpoint(t *testing.T) {
	handler := New(nil)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK { t.Fatalf("expected %d, got %d", http.StatusOK, rec.Code) }
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" { t.Fatalf("unexpected header %q", got) }
}

func TestVersionEndpoint(t *testing.T) {
	handler := New(nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/version", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK { t.Fatalf("expected %d, got %d", http.StatusOK, rec.Code) }
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" { t.Fatalf("unexpected content type %q", got) }
}
