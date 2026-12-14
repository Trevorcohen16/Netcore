# Device inventory API

A device is a managed network asset such as a router, switch, firewall, access point, server, OLT, or ONU. Every device belongs to one site and one organization.

All endpoints require an authenticated session and membership in the organization.

| Method | Path | Permission |
|---|---|---|
| GET | `/api/v1/organizations/{organizationID}/devices` | `organization:read` |
| POST | `/api/v1/organizations/{organizationID}/devices` | `operations:write` |
| GET | `/api/v1/organizations/{organizationID}/devices/{deviceID}` | `organization:read` |
| PATCH | `/api/v1/organizations/{organizationID}/devices/{deviceID}` | `operations:write` |

## Create a device

```json
{
  "site_id": "SITE_UUID",
  "name": "Kampala Core Router",
  "hostname": "core-rtr-01",
  "management_address": "192.168.10.1",
  "vendor": "Example Networks",
  "model": "Edge Router X",
  "device_type": "router"
}
```

Required fields:
- `site_id`: UUID of a site belonging to the same organization.
- `name`: 2–120 characters.
- `management_address`: valid unicast IPv4 or IPv6 address.

Optional fields:
- `hostname`: up to 253 characters.
- `vendor` and `model`: up to 100 characters each.
- `device_type`: `router`, `switch`, `firewall`, `access_point`, `server`, `olt`, `onu`, or `other`; defaults to `other`.

Management addresses are normalized and stored using PostgreSQL `INET`. A management address must be unique within one organization; different organizations may use overlapping private address ranges.

## List and filter

The list endpoint defaults to 50 devices and accepts `?limit=1` through `?limit=100`. Filter by site with `?site_id=SITE_UUID`.

## Update

PATCH requires `name` and optionally accepts `monitoring_enabled`:

```json
{
  "name": "Kampala Core Router - Primary",
  "monitoring_enabled": true
}
```

Device status is not client-editable. New devices begin as `unknown`; an authenticated collector will eventually report health observations.

## Safety boundaries

Creating an inventory record does not connect to, scan, or configure the supplied IP address. SNMP credentials and other device secrets are not accepted in this API. They require a dedicated encrypted secret-management design. Device deletion/decommissioning is not exposed until we define retention and incident-history behavior.
