package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"
)

type organizationResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func requestContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 3*time.Second)
}

func (s *Server) getOrganization(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "organization_scope_missing", "Organization access could not be verified.")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()
	var organization organizationResponse
	err := s.db.QueryRow(ctx, `SELECT id::text, name, slug, created_at, updated_at
		FROM organizations WHERE id=$1`, scope.ID).
		Scan(&organization.ID, &organization.Name, &organization.Slug, &organization.CreatedAt, &organization.UpdatedAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "organization_load_failed", "Organization details could not be loaded.")
		return
	}
	writeJSON(w, http.StatusOK, organization)
}

func (s *Server) updateOrganization(w http.ResponseWriter, r *http.Request) {
	scope, ok := organizationFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "organization_scope_missing", "Organization access could not be verified.")
		return
	}
	var input struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Provide a valid JSON request.")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if len(input.Name) < 2 || len(input.Name) > 120 {
		writeError(w, http.StatusBadRequest, "invalid_name", "Organization name must be between 2 and 120 characters.")
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()
	var organization organizationResponse
	err := s.db.QueryRow(ctx, `UPDATE organizations SET name=$1, updated_at=now()
		WHERE id=$2 RETURNING id::text, name, slug, created_at, updated_at`, input.Name, scope.ID).
		Scan(&organization.ID, &organization.Name, &organization.Slug, &organization.CreatedAt, &organization.UpdatedAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "organization_update_failed", "Organization details could not be updated.")
		return
	}
	writeJSON(w, http.StatusOK, organization)
}
