package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateSiteInput(t *testing.T) {
	lat, lon := 0.3476, 32.5825
	input := siteInput{
		Name: "  Kampala POP  ", Code: " kampala-01 ",
		Latitude: &lat, Longitude: &lon,
	}
	if err := validateSiteInput(&input); err != nil {
		t.Fatalf("valid site rejected: %v", err)
	}
	if input.Name != "Kampala POP" || input.Code != "KAMPALA-01" || input.Timezone != "UTC" {
		t.Fatalf("site input was not normalized: %#v", input)
	}
}

func TestValidateSiteInputRejectsInvalidCoordinates(t *testing.T) {
	lat := 0.3
	input := siteInput{Name: "Kampala POP", Latitude: &lat}
	if err := validateSiteInput(&input); err == nil {
		t.Fatal("expected coordinate pair validation error")
	}
	lon := 200.0
	input.Longitude = &lon
	if err := validateSiteInput(&input); err == nil {
		t.Fatal("expected out-of-range coordinate error")
	}
}

func TestValidateSiteInputRejectsInvalidName(t *testing.T) {
	input := siteInput{Name: " "}
	if err := validateSiteInput(&input); err == nil {
		t.Fatal("expected invalid site name error")
	}
}

func TestSiteRoutesRequireAuthentication(t *testing.T) {
	handler := New(nil)
	routes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/organizations/00000000-0000-4000-8000-000000000001/sites", ""},
		{http.MethodPost, "/api/v1/organizations/00000000-0000-4000-8000-000000000001/sites", `{"name":"Kampala POP"}`},
		{http.MethodGet, "/api/v1/organizations/00000000-0000-4000-8000-000000000001/sites/00000000-0000-4000-8000-000000000002", ""},
		{http.MethodPatch, "/api/v1/organizations/00000000-0000-4000-8000-000000000001/sites/00000000-0000-4000-8000-000000000002", `{"name":"Updated POP"}`},
	}
	for _, route := range routes {
		req := httptest.NewRequest(route.method, route.path, strings.NewReader(route.body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: expected %d, got %d", route.method, route.path, http.StatusUnauthorized, rec.Code)
		}
	}
}
