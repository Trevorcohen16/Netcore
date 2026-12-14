package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type siteResponse struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Code        string     `json:"code,omitempty"`
	Description string     `json:"description,omitempty"`
	Address     string     `json:"address,omitempty"`
	Latitude    *float64   `json:"latitude,omitempty"`
	Longitude   *float64   `json:"longitude,omitempty"`
	Timezone    string     `json:"timezone"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type siteInput struct {
	Name        string   `json:"name"`
	Code        string   `json:"code"`
	Description string   `json:"description"`
	Address     string   `json:"address"`
	Latitude    *float64 `json:"latitude"`
	Longitude   *float64 `json:"longitude"`
	Timezone    string   `json:"timezone"`
}

func validateSiteInput(input *siteInput) error {
	input.Name = strings.TrimSpace(input.Name)
	input.Code = strings.ToUpper(strings.TrimSpace(input.Code))
	input.Description = strings.TrimSpace(input.Description)
	input.Address = strings.TrimSpace(input.Address)
	input.Timezone = strings.TrimSpace(input.Timezone)
	if len(input.Name) < 2 || len(input.Name) > 120 {
		return errors.New("site name must be between 2 and 120 characters")
	}
	if len(input.Code) > 32 || len(input.Description) > 2000 || len(input.Address) > 300 {
		return errors.New("one or more site fields exceed their allowed length")
	}
	if input.Timezone == "" {
		input.Timezone = "UTC"
	}
	if len(input.Timezone) > 64 {
		return errors.New("timezone is too long")
	}
	if _, err := time.LoadLocation(input.Timezone); err != nil {
		return errors.New("timezone must be a valid IANA timezone")
	}
	if (input.Latitude == nil) != (input.Longitude == nil) {
		return errors.New("latitude and longitude must be provided together")
	}
	if input.Latitude != nil && (*input.Latitude < -90 || *input.Latitude > 90 ||
		*input.Longitude < -180 || *input.Longitude > 180) {
		return errors.New("coordinates are outside valid geographic ranges")
	}
	return nil
}

func scanSite(row interface{ Scan(...any) error }) (siteResponse, error) {
	var site siteResponse
	var code, description, address sql.NullString
	var latitude, longitude sql.NullFloat64
	err := row.Scan(&site.ID, &site.Name, &code, &description, &address,
		&latitude, &longitude, &site.Timezone, &site.CreatedAt, &site.UpdatedAt)
	if err != nil {
		return siteResponse{}, err
	}
	if code.Valid { site.Code = code.String }
	if description.Valid { site.Description = description.String }
	if address.Valid { site.Address = address.String }
	if latitude.Valid { value := latitude.Float64; site.Latitude = &value }
	if longitude.Valid { value := longitude.Float64; site.Longitude = &value }
	return site, nil
}

const siteSelect = `SELECT id::text, name, code, description, address, latitude, longitude,
	timezone, created_at, updated_at FROM sites`

func (s *Server) listSites(w http.ResponseWriter, r *http.Request) {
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
	ctx, cancel := requestContext(r)
	defer cancel()
	rows, err := s.db.Query(ctx, siteSelect+` WHERE organization_id=$1 ORDER BY name LIMIT $2`, scope.ID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "sites_load_failed", "Sites could not be loaded.")
		return
	}
	defer rows.Close()
	sites := make([]siteResponse, 0)
	for rows.Next() {
		site, err := scanSite(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "sites_load_failed", "Sites could not be loaded.")
			return
		}
		sites = append(sites, site)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "sites_load_failed", "Sites could not be loaded.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sites": sites, "count": len(sites)})
}

func (s *Server) createSite(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "organization_scope_missing", "Organization access could not be verified.")
		return
	}
	var input siteInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Provide a valid JSON request.")
		return
	}
	if err := validateSiteInput(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_site", err.Error())
		return
	}
	if input.Code != "" && strings.ContainsAny(input.Code, " \t\r\n") {
		writeError(w, http.StatusBadRequest, "invalid_site_code", "Site code cannot contain whitespace.")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()
	row := s.db.QueryRow(ctx, `INSERT INTO sites
		(organization_id, name, code, description, address, latitude, longitude, timezone)
		VALUES ($1, $2, NULLIF($3,''), NULLIF($4,''), NULLIF($5,''), $6, $7, $8)
		RETURNING id::text, name, code, description, address, latitude, longitude, timezone, created_at, updated_at`,
		scope.ID, input.Name, input.Code, input.Description, input.Address,
		input.Latitude, input.Longitude, input.Timezone)
	created, err := scanSite(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "site_code_exists", "A site with that code already exists in this organization.")
			return
		}
		writeError(w, http.StatusInternalServerError, "site_create_failed", "The site could not be created.")
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) getSite(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "organization_scope_missing", "Organization access could not be verified.")
		return
	}
	siteID := r.PathValue("siteID")
	if !organizationIDPattern.MatchString(siteID) {
		writeError(w, http.StatusBadRequest, "invalid_site_id", "A valid site ID is required.")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()
	site, err := scanSite(s.db.QueryRow(ctx, siteSelect+` WHERE organization_id=$1 AND id=$2`, scope.ID, siteID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "site_not_found", "The site was not found.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "site_load_failed", "The site could not be loaded.")
		return
	}
	writeJSON(w, http.StatusOK, site)
}

func (s *Server) updateSite(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "organization_scope_missing", "Organization access could not be verified.")
		return
	}
	var input struct { Name string `json:"name"` }
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Provide a valid JSON request.")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if len(input.Name) < 2 || len(input.Name) > 120 {
		writeError(w, http.StatusBadRequest, "invalid_name", "Site name must be between 2 and 120 characters.")
		return
	}
	siteID := r.PathValue("siteID")
	if !organizationIDPattern.MatchString(siteID) {
		writeError(w, http.StatusBadRequest, "invalid_site_id", "A valid site ID is required.")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()
	site, err := scanSite(s.db.QueryRow(ctx, `UPDATE sites SET name=$1, updated_at=now()
		WHERE organization_id=$2 AND id=$3
		RETURNING id::text, name, code, description, address, latitude, longitude, timezone, created_at, updated_at`,
		input.Name, scope.ID, siteID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "site_not_found", "The site was not found.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "site_update_failed", "The site could not be updated.")
		return
	}
	writeJSON(w, http.StatusOK, site)
}
