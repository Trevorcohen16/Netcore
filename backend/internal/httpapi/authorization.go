package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

var organizationIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

)

type requestIdentity struct {
	User authUser
}

type organizationScope struct {
	ID   string
	Role string
}

type identityContextKey struct{}
type organizationContextKey struct{}

type permission string

const (
	permissionOrganizationRead    permission = "organization:read"
	permissionOperationsWrite     permission = "operations:write"
	permissionIncidentsWrite      permission = "incidents:write"
	permissionMembersManage       permission = "members:manage"
	permissionOrganizationManage  permission = "organization:manage"
)

// rolePermissions is the Community edition's explicit authorization policy.
// Security controls are not edition-gated.
var rolePermissions = map[string]map[permission]bool{
	"owner": {
		permissionOrganizationRead: true, permissionOperationsWrite: true,
		permissionIncidentsWrite: true, permissionMembersManage: true,
		permissionOrganizationManage: true,
	},
	"admin": {
		permissionOrganizationRead: true, permissionOperationsWrite: true,
		permissionIncidentsWrite: true, permissionMembersManage: true,
	},
	"operator": {
		permissionOrganizationRead: true, permissionOperationsWrite: true,
		permissionIncidentsWrite: true,
	},
	"technician": {
		permissionOrganizationRead: true, permissionIncidentsWrite: true,
	},
	"viewer": {
		permissionOrganizationRead: true,
	},
}

func hasPermission(role string, wanted permission) bool {
	return rolePermissions[role][wanted]
}

// requireAuth resolves the server-side session and places the user identity
// into request context. Handlers must never accept a user ID from the client.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := s.currentUser(r)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "authentication_unavailable", "Your session could not be verified.")
			return
		}
		ctx := context.WithValue(r.Context(), identityContextKey{}, requestIdentity{User: user})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// requireOrganizationPermission loads membership from PostgreSQL for every
// request. The organization ID is only a selector; membership is the authority.
func (s *Server) requireOrganizationPermission(wanted permission, next http.Handler) http.Handler {
	return s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := r.Context().Value(identityContextKey{}).(requestIdentity)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
			return
		}
		organizationID := r.PathValue("organizationID")
		if !organizationIDPattern.MatchString(organizationID) {
			writeError(w, http.StatusBadRequest, "invalid_organization_id", "A valid organization ID is required.")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		var role string
		err := s.db.QueryRow(ctx, `SELECT role FROM organization_memberships
			WHERE organization_id=$1 AND user_id=$2`, organizationID, identity.User.ID).Scan(&role)
		if errors.Is(err, pgx.ErrNoRows) {
			// Deliberately conceal whether an organization exists for non-members.
			writeError(w, http.StatusNotFound, "organization_not_found", "The organization was not found.")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "authorization_unavailable", "Organization access could not be verified.")
			return
		}
		if !hasPermission(role, wanted) {
			writeError(w, http.StatusForbidden, "permission_denied", "You do not have permission to perform this action.")
			return
		}
		ctx = context.WithValue(r.Context(), organizationContextKey{}, organizationScope{ID: organizationID, Role: role})
		next.ServeHTTP(w, r.WithContext(ctx))
	}))
}

func identityFromContext(ctx context.Context) (authUser, bool) {
	identity, ok := ctx.Value(identityContextKey{}).(requestIdentity)
	return identity.User, ok
}

func organizationFromContext(ctx context.Context) (organizationScope, bool) {
	scope, ok := ctx.Value(organizationContextKey{}).(organizationScope)
	return scope, ok
}
