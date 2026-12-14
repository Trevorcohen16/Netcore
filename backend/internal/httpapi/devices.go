package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var allowedDeviceTypes = map[string]bool{
	"router": true, "switch": true, "firewall": true,
	"access_point": true, "server": true, "olt": true,
	"onu": true, "other": true,
}

type deviceResponse struct {
	ID                string     `json:"id"`
	SiteID            string     `json:"site_id"`
	Name              string     `json:"name"`
	Hostname          string     `json:"hostname,omitempty"`
	ManagementAddress string     `json:"management_address"`
	Vendor            string     `json:"vendor,omitempty"`
	Model             string     `json:"model,omitempty"`
	DeviceType        string     `json:"device_type"`
	Status            string     `json:"status"`
	MonitoringEnabled bool       `json:"monitoring_enabled"`
	LastSeenAt        *time.Time `json:"last_seen_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type deviceInput struct {
	SiteID            string `json:"site_id"`
	Name              string `json:"name"`
	Hostname          string `json:"hostname"`
	ManagementAddress string `json:"management_address"`
	Vendor            string `json:"vendor"`
	Model             string `json:"model"`
	DeviceType        string `json:"device_type"`
}

func validateDeviceInput(input *deviceInput) (string, error) {
	input.SiteID = strings.TrimSpace(input.SiteID)
	input.Name = strings.TrimSpace(input.Name)
	input.Hostname = strings.TrimSpace(input.Hostname)
	input.Vendor = strings.TrimSpace(input.Vendor)
	input.Model = strings.TrimSpace(input.Model)
	input.DeviceType = strings.ToLower(strings.TrimSpace(input.DeviceType))
	if !organizationIDPattern.MatchString(input.SiteID) {
		return "", errors.New("a valid site_id is required")
	}
	if len(input.Name) < 2 || len(input.Name) > 120 {
		return "", errors.New("device name must be between 2 and 120 characters")
	}
	if len(input.Hostname) > 253 || len(input.Vendor) > 100 || len(input.Model) > 100 {
		return "", errors.New("one or more device fields exceed their allowed length")
	}
	if input.DeviceType == "" {
		input.DeviceType = "other"
	}
	if !allowedDeviceTypes[input.DeviceType] {
		return "", errors.New("device_type must be router, switch, firewall, access_point, server, olt, onu, or other")
	}
	address, err := netip.ParseAddr(strings.TrimSpace(input.ManagementAddress))
	if err != nil || address.IsUnspecified() || address.IsMulticast() {
		return "", errors.New("management_address must be a valid unicast IPv4 or IPv6 address")
	}
	return address.Unmap().String(), nil
}

func scanDevice(row interface{ Scan(...any) error }) (deviceResponse, error) {
	var device deviceResponse
	var hostname, vendor, model sql.NullString
	var lastSeen sql.NullTime
	err := row.Scan(&device.ID, &device.SiteID, &device.Name, &hostname,
		&device.ManagementAddress, &vendor, &model, &device.DeviceType,
		&device.Status, &device.MonitoringEnabled, &lastSeen,
		&device.CreatedAt, &device.UpdatedAt)
	if err != nil {
		return deviceResponse{}, err
	}
	if hostname.Valid { device.Hostname = hostname.String }
	if vendor.Valid { device.Vendor = vendor.String }
	if model.Valid { device.Model = model.String }
	if lastSeen.Valid { value := lastSeen.Time; device.LastSeenAt = &value }
	return device, nil
}

const deviceSelect = `SELECT id::text, site_id::text, name, hostname, management_address::text,
	vendor, model, device_type, status, monitoring_enabled, last_seen_at, created_at, updated_at
	FROM devices`

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "organization_scope_missing", "Organization access could not be verified.")
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "Limit must be a number between 1 and 100.")
			return
		}
		limit = parsed
	}
	siteID := r.URL.Query().Get("site_id")
	if siteID != "" && !organizationIDPattern.MatchString(siteID) {
		writeError(w, http.StatusBadRequest, "invalid_site_id", "A valid site_id is required.")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()
	rows, err := s.db.Query(ctx, deviceSelect+` WHERE organization_id=$1
		AND ($2::text = '' OR site_id=NULLIF($2::text,'')::uuid)
		ORDER BY name LIMIT $3`, scope.ID, siteID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "devices_load_failed", "Devices could not be loaded.")
		return
	}
	defer rows.Close()
	devices := make([]deviceResponse, 0)
	for rows.Next() {
		device, err := scanDevice(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "devices_load_failed", "Devices could not be loaded.")
			return
		}
		devices = append(devices, device)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "devices_load_failed", "Devices could not be loaded.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": devices, "count": len(devices)})
}

func (s *Server) createDevice(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "organization_scope_missing", "Organization access could not be verified.")
		return
	}
	var input deviceInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Provide a valid JSON request.")
		return
	}
	address, err := validateDeviceInput(&input)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_device", err.Error())
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()
	device, err := scanDevice(s.db.QueryRow(ctx, `INSERT INTO devices
		(organization_id, site_id, name, hostname, management_address, vendor, model, device_type)
		SELECT $1, sites.id, $3, NULLIF($4,''), $5::inet, NULLIF($6,''), NULLIF($7,''), $8
		FROM sites WHERE sites.organization_id=$1 AND sites.id=$2
		RETURNING id::text, site_id::text, name, hostname, management_address::text, vendor, model,
			device_type, status, monitoring_enabled, last_seen_at, created_at, updated_at`,
		scope.ID, input.SiteID, input.Name, input.Hostname, address, input.Vendor, input.Model, input.DeviceType))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusBadRequest, "site_not_in_organization", "The selected site does not belong to this organization.")
		return
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "device_address_exists", "A device with that management address already exists in this organization.")
			return
		}
		writeError(w, http.StatusInternalServerError, "device_create_failed", "The device could not be created.")
		return
	}
	writeJSON(w, http.StatusCreated, device)
}

func (s *Server) getDevice(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "organization_scope_missing", "Organization access could not be verified.")
		return
	}
	deviceID := r.PathValue("deviceID")
	if !organizationIDPattern.MatchString(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid_device_id", "A valid device ID is required.")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()
	device, err := scanDevice(s.db.QueryRow(ctx, deviceSelect+` WHERE organization_id=$1 AND id=$2`, scope.ID, deviceID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "device_not_found", "The device was not found.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "device_load_failed", "The device could not be loaded.")
		return
	}
	writeJSON(w, http.StatusOK, device)
}

func (s *Server) updateDevice(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "organization_scope_missing", "Organization access could not be verified.")
		return
	}
	deviceID := r.PathValue("deviceID")
	if !organizationIDPattern.MatchString(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid_device_id", "A valid device ID is required.")
		return
	}
	var input struct {
		Name              string `json:"name"`
		MonitoringEnabled *bool  `json:"monitoring_enabled"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Provide a valid JSON request.")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if len(input.Name) < 2 || len(input.Name) > 120 {
		writeError(w, http.StatusBadRequest, "invalid_name", "Device name must be between 2 and 120 characters.")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()
	device, err := scanDevice(s.db.QueryRow(ctx, `UPDATE devices SET name=$1,
		monitoring_enabled=COALESCE($2, monitoring_enabled), updated_at=now()
		WHERE organization_id=$3 AND id=$4
		RETURNING id::text, site_id::text, name, hostname, management_address::text, vendor, model,
			device_type, status, monitoring_enabled, last_seen_at, created_at, updated_at`,
		input.Name, input.MonitoringEnabled, scope.ID, deviceID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "device_not_found", "The device was not found.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "device_update_failed", "The device could not be updated.")
		return
	}
	writeJSON(w, http.StatusOK, device)
}
