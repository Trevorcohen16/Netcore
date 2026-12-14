# Site inventory API

A site is a physical or logical network location such as an ISP point of presence (POP), tower, office, data centre, or customer facility. Devices will be attached to sites in the next inventory milestone.

All endpoints are nested under an organization and require a valid authenticated session plus membership in that organization.

| Method | Path | Permission |
|---|---|---|
| GET | `/api/v1/organizations/{organizationID}/sites` | `organization:read` |
| POST | `/api/v1/organizations/{organizationID}/sites` | `operations:write` |
| GET | `/api/v1/organizations/{organizationID}/sites/{siteID}` | `organization:read` |
| PATCH | `/api/v1/organizations/{organizationID}/sites/{siteID}` | `operations:write` |

## Create a site

```json
{
  "name": "Kampala POP",
  "code": "KLA-POP-01",
  "description": "Primary metro point of presence",
  "address": "Kampala, Uganda",
  "latitude": 0.3476,
  "longitude": 32.5825,
  "timezone": "Africa/Kampala"
}
```

Fields:
- `name`: required, 2–120 characters.
- `code`: optional, up to 32 characters, normalized to uppercase, unique within the organization.
- `description`: optional, up to 2,000 characters.
- `address`: optional, up to 300 characters.
- `latitude` and `longitude`: optional but must be supplied together; ranges are -90..90 and -180..180.
- `timezone`: optional IANA timezone; defaults to `UTC`.

## List sites

The list endpoint defaults to 50 records. Use `?limit=1` through `?limit=100` to control the result size. Pagination cursors will be added when the inventory grows.

## Update a site

PATCH currently accepts a required `name` field and renames the site. Additional editable fields will be added with explicit partial-update semantics.

## Deletion policy

There is no delete endpoint yet. The current database schema cascades site deletion to devices. We will not expose destructive deletion until we implement safe archival/decommissioning and decide how to preserve incident history.
