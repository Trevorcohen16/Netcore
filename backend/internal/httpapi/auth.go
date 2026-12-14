package httpapi

import (
	"context"
	"database/sql"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/Trevorcohen16/Netcore/backend/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	sessionCookieName = "netcore_session"
	sessionLifetime   = 30 * 24 * time.Hour
)

var emailPattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

type registerRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
	Organization string `json:"organization_name"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type authUser struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
}

type authResponse struct {
	User         authUser `json:"user"`
	Organization struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Slug string `json:"slug"`
	} `json:"organization"`
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var input registerRequest
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Provide a valid JSON request.")
		return
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	input.Organization = strings.TrimSpace(input.Organization)
	if len(input.Email) > 320 || !emailPattern.MatchString(input.Email) ||
		len(input.DisplayName) < 2 || len(input.DisplayName) > 100 ||
		len(input.Organization) < 2 || len(input.Organization) > 120 ||
		len(input.Password) < 12 || len(input.Password) > 128 {
		writeError(w, http.StatusBadRequest, "invalid_input", "Enter a valid email, a display name and organization name, and a password of 12–128 characters.")
		return
	}

	passwordHash, err := auth.HashPassword(input.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "The account could not be created.")
		return
	}
	slug, err := organizationSlug(input.Organization)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "The account could not be created.")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "temporarily_unavailable", "Please try again shortly.")
		return
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var response authResponse
	err = tx.QueryRow(ctx, `INSERT INTO users (email, display_name, password_hash)
		VALUES ($1, $2, $3) RETURNING id::text, email, display_name`,
		input.Email, input.DisplayName, passwordHash).
		Scan(&response.User.ID, &response.User.Email, &response.User.DisplayName)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "account_exists", "An account with that email already exists.")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "The account could not be created.")
		return
	}
	err = tx.QueryRow(ctx, `INSERT INTO organizations (name, slug)
		VALUES ($1, $2) RETURNING id::text, name, slug`,
		input.Organization, slug).
		Scan(&response.Organization.ID, &response.Organization.Name, &response.Organization.Slug)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "The organization could not be created.")
		return
	}
	if _, err = tx.Exec(ctx, `INSERT INTO organization_memberships (organization_id, user_id, role)
		VALUES ($1, $2, 'owner')`, response.Organization.ID, response.User.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "The organization membership could not be created.")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "The account could not be created.")
		return
	}
	if err := s.createSession(w, r, response.User.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "session_error", "The account was created, but a session could not be started. Please sign in.")
		return
	}
	writeJSON(w, http.StatusCreated, response)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var input loginRequest
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Provide a valid JSON request.")
		return
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	if len(input.Email) > 320 || len(input.Password) == 0 || len(input.Password) > 128 {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Email or password is incorrect.")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var user authUser
	var passwordHash sql.NullString
	err := s.db.QueryRow(ctx, `SELECT id::text, email, display_name, password_hash
		FROM users WHERE email=$1`, input.Email).
		Scan(&user.ID, &user.Email, &user.DisplayName, &passwordHash)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!passwordHash.Valid || !auth.VerifyPassword(passwordHash.String, input.Password))) {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Email or password is incorrect.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "authentication_unavailable", "Sign-in could not be completed.")
		return
	}
	if err := s.createSession(w, r, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "session_error", "A session could not be started.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]authUser{"user": user})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName)
	if err == nil && cookie.Value != "" {
		hash := sha256.Sum256([]byte(cookie.Value))
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		_, _ = s.db.Exec(ctx, "UPDATE user_sessions SET revoked_at=now() WHERE token_hash=$1 AND revoked_at IS NULL", hash[:])
	}
	s.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "authentication_unavailable", "Your session could not be verified.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	rows, err := s.db.Query(ctx, `SELECT o.id::text, o.name, o.slug, m.role
		FROM organization_memberships m
		JOIN organizations o ON o.id=m.organization_id
		WHERE m.user_id=$1 ORDER BY o.name`, user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Account details could not be loaded.")
		return
	}
	defer rows.Close()
	type membership struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Slug string `json:"slug"`
		Role string `json:"role"`
	}
	memberships := make([]membership, 0)
	for rows.Next() {
		var item membership
		if err := rows.Scan(&item.ID, &item.Name, &item.Slug, &item.Role); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Account details could not be loaded.")
			return
		}
		memberships = append(memberships, item)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Account details could not be loaded.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "organizations": memberships})
}

func (s *Server) currentUser(r *http.Request) (authUser, error) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return authUser{}, pgx.ErrNoRows
	}
	hash := sha256.Sum256([]byte(cookie.Value))
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var user authUser
	err = s.db.QueryRow(ctx, `SELECT u.id::text, u.email, u.display_name
		FROM user_sessions s JOIN users u ON u.id=s.user_id
		WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at > now()`,
		hash[:]).Scan(&user.ID, &user.Email, &user.DisplayName)
	if err != nil {
		return authUser{}, err
	}
	_, _ = s.db.Exec(ctx, "UPDATE user_sessions SET last_seen_at=now() WHERE token_hash=$1", hash[:])
	return user, nil
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request, userID string) error {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return fmt.Errorf("generate session token: %w", err)
	}
	rawToken := hex.EncodeToString(token)
	hash := sha256.Sum256([]byte(rawToken))
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var userAgent string
	if len(r.UserAgent()) > 512 {
		userAgent = r.UserAgent()[:512]
	} else {
		userAgent = r.UserAgent()
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	_, err := s.db.Exec(ctx, `INSERT INTO user_sessions (user_id, token_hash, expires_at, user_agent, ip_address)
		VALUES ($1, $2, $3, $4, NULLIF($5, '')::inet)`,
		userID, hash[:], time.Now().UTC().Add(sessionLifetime), userAgent, ip)
	if err != nil {
		return fmt.Errorf("store session: %w", err)
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: rawToken, Path: "/", HttpOnly: true,
		Secure: s.cookieSecure, SameSite: http.SameSiteLaxMode,
		Expires: time.Now().Add(sessionLifetime), MaxAge: int(sessionLifetime.Seconds()),
	})
	return nil
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: "", Path: "/", HttpOnly: true,
		Secure: s.cookieSecure, SameSite: http.SameSiteLaxMode,
		Expires: time.Unix(0, 0), MaxAge: -1,
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("request must contain one JSON object")
	}
	return nil
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}

func organizationSlug(name string) (string, error) {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if r <= 127 {
				b.WriteRune(r)
				lastDash = false
			}
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	base := strings.Trim(b.String(), "-")
	if base == "" { base = "organization" }
	suffix := make([]byte, 4)
	if _, err := rand.Read(suffix); err != nil { return "", err }
	return base + "-" + hex.EncodeToString(suffix), nil
}
