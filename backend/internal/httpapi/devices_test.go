package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateDeviceInput(t *testing.T) {
	input := deviceInput{
		SiteID: "00000000-0000-4000-8000-000000000001",
		Name: " Core Router ", ManagementAddress: "192.0.2.10",
		DeviceType: "ROUTER",
	}
	address, err := validateDeviceInput(&input)
	if err != nil {
		t.Fatalf("valid device rejected: %v", err)
	}
	if address != "192.0.2.10" || input.Name != "Core Router" || input.DeviceType != "router" {
		t.Fatalf("device input was not normalized: %#v, %q", input, address)
	}
}

func TestValidateDeviceInputAcceptsIPv6(t *testing.T) {
	input := deviceInput{
		SiteID: "00000000-0000-4000-8000-000000000001",
		Name: "Edge Router", ManagementAddress: "2001:db8::1",
	}
	address, err := validateDeviceInput(&input)
	if err != nil {
		t.Fatalf("valid IPv6 address rejected: %v", err)
	}
	if address != "2001:db8::1" {
		t.Fatalf("unexpected normalized address %q", address)
	}
}

func TestValidateDeviceInputRejectsInvalidAddressAndType(t *testing.T) {
	input := deviceInput{
		SiteID: "00000000-0000-4000-8000-000000000001",
		Name: "Core Router", ManagementAddress: "not-an-ip",
	}
	if _, err := validateDeviceInput(&input); err == nil {
		t.Fatal("expected invalid address error")
	}
	input.ManagementAddress = "192.0.2.11"
	input.DeviceType = "unknown-device"
	if _, err := validateDeviceInput(&input); err == nil {
		t.Fatal("expected invalid device type error")
	}
}

func TestValidateDeviceInputRejectsUnspecifiedAndMulticast(t *testing.T) {
	for _, address := range []string{"0.0.0.0", "224.0.0.1", "::", "ff02::1"} {
		input := deviceInput{
			SiteID: "00000000-0000-4000-8000-000000000001",
			Name: "Router", ManagementAddress: address,
		}
		if _, err := validateDeviceInput(&input); err == nil {
			t.Errorf("expected address %q to be rejected", address)
		}
	}
}

func TestDeviceRoutesRequireAuthentication(t *testing.T) {
	handler := New(nil)
	routes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/organizations/00000000-0000-4000-8000-000000000001/devices", ""},
		{http.MethodPost, "/api/v1/organizations/00000000-0000-4000-8000-000000000001/devices", `{"site_id":"00000000-0000-4000-8000-000000000002","name":"Core Router","management_address":"192.0.2.1"}`},
		{http.MethodGet, "/api/v1/organizations/00000000-0000-4000-8000-000000000001/devices/00000000-0000-4000-8000-000000000003", ""},
		{http.MethodPatch, "/api/v1/organizations/00000000-0000-4000-8000-000000000001/devices/00000000-0000-4000-8000-000000000003", `{"name":"Updated Router"}`},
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
