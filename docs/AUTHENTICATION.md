# Authentication API

This document describes the initial authentication endpoints in Netcore Community.

Base path: `/api/v1/auth`

All request bodies must be JSON. Unknown fields are rejected and request bodies are limited to 16 KiB.

## Register the first organization owner

```http
POST /api/v1/auth/register
Content-Type: application/json

{
  "email": "admin@example.com",
  "password": "a-long-unique-password",
  "display_name": "Network Administrator",
  "organization_name": "Example ISP"
}
```

A successful response uses HTTP 201 and returns the new user and organization. The first user receives the `owner` role. Registration creates the user, organization, and membership in one database transaction.

Password requirements currently enforce 12–128 characters. Use a unique password; production deployments should also provide a password manager recommendation and account recovery process.

## Sign in

```http
POST /api/v1/auth/login
Content-Type: application/json

{
  "email": "admin@example.com",
  "password": "a-long-unique-password"
}
```

A successful response uses HTTP 200 and sets the `netcore_session` cookie. Invalid credentials return the same generic error whether the email does not exist or the password is incorrect.

## Get the current user

```http
GET /api/v1/auth/me
Cookie: netcore_session=<browser-managed>
```

Returns the authenticated user and the organizations in which they are members, including their membership role. Missing, expired, or revoked sessions return HTTP 401.

## Sign out

```http
POST /api/v1/auth/logout
Cookie: netcore_session=<browser-managed>
```

Revokes the matching server-side session and expires the browser cookie. The endpoint is safe to call more than once.

## Browser cookie behavior

- HttpOnly: browser JavaScript cannot read the session token.
- SameSite=Lax: reduces cross-site cookie sending for common cross-site requests.
- Secure in production: the cookie is sent only over HTTPS.
- Path=/: the cookie is available to API routes on the host.
- 30-day maximum lifetime: the server independently checks its database expiry and revocation state.

The browser should send cookies using same-origin requests or an explicitly configured credentialed CORS policy. Do not use wildcard CORS origins with credentials.

## Local curl walkthrough

Use a cookie jar so curl stores and resends the session cookie:

```bash
curl -i -c cookies.txt \
  -H 'Content-Type: application/json' \
  -d '{"email":"admin@example.com","password":"a-long-unique-password","display_name":"Network Administrator","organization_name":"Example ISP"}' \
  http://localhost:8080/api/v1/auth/register

curl -i -b cookies.txt http://localhost:8080/api/v1/auth/me

curl -i -b cookies.txt -c cookies.txt -X POST \
  http://localhost:8080/api/v1/auth/logout
```

Use a new email address for each registration test. Do not use real customer information in local development.

## Not yet production complete

This initial slice is intended for continued development and local testing. Before public internet exposure, add distributed rate limiting, email verification, password reset, session management UI, security-event audit records, CSRF/origin checks for cookie-authenticated write endpoints, and PostgreSQL-backed integration tests. The API does not yet protect organization resources with reusable authentication and role authorization middleware; do not treat an authenticated session as permission to access arbitrary organization IDs.
