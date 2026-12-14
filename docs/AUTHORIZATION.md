# Authorization and tenant isolation

## Request flow

1. `requireAuth` validates the opaque session cookie against `user_sessions`.
2. The authenticated user identity is placed in request context. Client-supplied user IDs are never trusted.
3. `requireOrganizationPermission` reads `organizationID` from the Go route path value.
4. PostgreSQL is queried for that user's membership in that exact organization.
5. The membership role is checked against the requested permission.
6. The organization scope and role are placed in request context for the handler.

An organization ID in a URL is not proof of access. The membership lookup is the authorization decision. A missing membership returns 404 to avoid disclosing whether another organization's identifier exists; an authenticated member lacking a permission receives 403.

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

Register a route with an organization path variable named exactly `organizationID`, and wrap it with `requireOrganizationPermission(permissionOperationsWrite, handler)`. Inside the handler, use `organizationFromContext(r.Context())` and scope every query by that organization ID. For child resources, include both organization and resource identifiers in the SQL predicate or rely on the composite foreign keys already present in the schema.

Never load a device by device ID alone and then assume it belongs to the active organization. Never accept an organization ID from a JSON body as the authority for data scope.

## Verification limits

Unit tests cover the role matrix, missing-session rejection, and context helpers. Full cross-tenant integration tests require a disposable PostgreSQL database and must prove that a member of organization A cannot read, update, or delete organization B's sites, devices, measurements, or incidents. The current API has not yet exposed those resource routes, so this milestone does not claim that end-to-end tenant isolation has been proven.
