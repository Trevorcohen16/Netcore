# Authorization and tenant isolation

## Request flow

1. `requireAuth` validates the opaque session cookie against `user_sessions`.
2. The authenticated user identity is placed in request context. Client-supplied user IDs are never trusted.
3. `requireOrganizationPermission` reads `organizationID` from the Go route path value and validates its UUID shape.
4. PostgreSQL is queried for that user's membership in that exact organization.
5. The membership role is checked against the requested permission.
6. The organization scope and role are placed in request context for the handler.

An organization ID in a URL is not proof of access. The membership lookup is the authorization decision. A missing membership returns 404 to avoid disclosing whether another organization's identifier exists. Database failures return 500 rather than being misreported as missing organizations or invalid credentials. An authenticated member lacking a permission receives 403.

## Organization endpoints

| Method | Endpoint | Required permission | Behavior |
|---|---|---|---|
| GET | `/api/v1/organizations/{organizationID}` | `organization:read` | Returns the selected organization's basic details to a member |
| PATCH | `/api/v1/organizations/{organizationID}` | `organization:manage` | Updates the organization name; currently owner-only |

## Site endpoints

| Method | Endpoint | Required permission | Behavior |
|---|---|---|---|
| GET | `/api/v1/organizations/{organizationID}/sites` | `organization:read` | Lists up to 100 sites belonging to the organization; default limit 50 |
| POST | `/api/v1/organizations/{organizationID}/sites` | `operations:write` | Creates a site with optional code, address, coordinates, description and IANA timezone |
| GET | `/api/v1/organizations/{organizationID}/sites/{siteID}` | `organization:read` | Returns one site only if it belongs to the selected organization |
| PATCH | `/api/v1/organizations/{organizationID}/sites/{siteID}` | `operations:write` | Renames a site belonging to the selected organization |

Site codes are unique within an organization, not globally. Latitude and longitude must be supplied together and must be within geographic bounds. The API defaults timezone to UTC and validates IANA timezone names. Site deletion is intentionally not exposed yet: the current schema cascades site deletion to devices, so we must define a safe archival/deletion policy before exposing destructive behavior.

Example:

```bash
# List sites
curl -i -b cookies.txt \
  "http://localhost:8080/api/v1/organizations/ORGANIZATION_UUID/sites?limit=50"

# Create a Kampala POP
curl -i -X POST -b cookies.txt \
  -H 'Content-Type: application/json' \
  -d '{"name":"Kampala POP","code":"KLA-POP-01","address":"Kampala, Uganda","latitude":0.3476,"longitude":32.5825,"timezone":"Africa/Kampala"}' \
  "http://localhost:8080/api/v1/organizations/ORGANIZATION_UUID/sites"

# Rename a site
curl -i -X PATCH -b cookies.txt \
  -H 'Content-Type: application/json' \
  -d '{"name":"Kampala Core POP"}' \
  "http://localhost:8080/api/v1/organizations/ORGANIZATION_UUID/sites/SITE_UUID"
```

## Community role policy

| Role | Read organization | Manage sites/devices | Manage incidents | Manage members | Organization settings / ownership |
|---|---:|---:|---:|---:|---:|
| Owner | Yes | Yes | Yes | Yes | Yes |
| Admin | Yes | Yes | Yes | Yes | No |
| Operator | Yes | Yes | Yes | No | No |
| Technician | Yes | No | Yes | No | No |
| Viewer | Yes | No | No | No | No |

The middleware accepts a permission, not a client-provided role. Route handlers should request the narrowest permission they need. Do not use a generic "admin" check as a substitute for resource authorization.

## Safe handler pattern

Every resource query must use the organization ID from `organizationFromContext(r.Context())`. Site detail and update queries include both organization ID and site ID. The database also has composite foreign keys for child resources, preventing a device from referencing a site in another organization.

Never load a device by device ID alone and then assume it belongs to the active organization. Never accept an organization ID from a JSON body as the authority for data scope.

## Integration verification

`backend/internal/httpapi/tenant_integration_test.go` creates two organizations in a disposable PostgreSQL database. It proves that a member of organization A can read A's site but receives 404 when attempting to read or update organization B's site. It is enabled by setting `NETCORE_TEST_DATABASE_URL`.

GitHub Actions now provisions PostgreSQL 16 for the backend job and sets this variable, so the integration test runs as part of `go test ./...`. This test covers the site routes implemented so far; it does not yet prove isolation for devices, measurements, incidents, or every future resource endpoint.
