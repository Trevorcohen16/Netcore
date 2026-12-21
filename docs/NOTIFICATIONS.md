# Notification Infrastructure

## Goals

Deliver incident notifications asynchronously without coupling monitoring ingestion to an external provider. The notification pipeline is part of Netcore Community.

## Architecture

1. Incident evaluation creates or updates an incident and inserts a notification outbox row in the same PostgreSQL transaction.
2. A separate worker claims due rows using `FOR UPDATE SKIP LOCKED` and a bounded lease.
3. The worker resolves organization and user notification preferences, then dispatches to configured channels. Email delivery is opt-in per member and severity-filtered.
4. Each delivery attempt is recorded. Transient failures are retried with exponential backoff and jitter; permanent failures are marked failed.
5. Operators can inspect delivery status and attempt history without exposing provider credentials.

## Data model

- `notification_outbox`: tenant ID, event type, aggregate ID, JSON payload, status, attempts, available_at, lease owner/expiry, last/failed attempt timestamps, created_at, processed_at.
- `notification_delivery_attempts`: tenant ID, outbox ID, attempt number, worker ID, lifecycle status, start/completion timestamps, duration, and sanitized error code. It never stores provider response bodies or secrets.
- `notification_preferences`: tenant ID, user ID, in-app and email enabled flags, minimum severity.
- `notification_email_deliveries`: tenant, outbox event, recipient membership, and successful email delivery timestamp. A unique key prevents already-recorded recipients from being resent on ordinary outbox retries.
- `notification_webhook_endpoints` stores tenant-scoped HTTPS destinations, encrypted signing-secret envelopes, encryption key IDs, enabled state, and subscribed incident event types. Plaintext secrets are never stored.
- `notification_webhook_deliveries` provides one durable delivery state per tenant/outbox event/endpoint, including retry scheduling and per-delivery lease tokens. Composite foreign keys prevent cross-tenant endpoint/event associations.

Use composite tenant foreign keys for every tenant-owned relationship. Add indexes for due outbox work, delivery history by tenant/time, and active endpoints.

## Reliability and concurrency

- Insert the outbox event in the same transaction as incident creation/recovery.
- Claim rows in short transactions with `FOR UPDATE SKIP LOCKED`; never hold a DB transaction open during network I/O.
- Use a lease so crashed workers do not strand work.
- Make dispatch idempotent using a stable event/delivery key. A provider timeout can occur after the provider accepted a message, so exactly-once delivery cannot be guaranteed; design for at-least-once delivery and duplicate-resistant consumers.
- Retry transient network errors, rate limits, and provider 5xx responses. Do not retry invalid recipients or rejected configuration indefinitely.
- Apply bounded exponential backoff with jitter and a maximum attempt count; retain terminal failures for inspection.
- Bound worker concurrency, request timeouts, payload size, and per-tenant delivery rates.

## Security

- Never store provider credentials or webhook signing secrets in plaintext.
- Do not include passwords, session tokens, collector credentials, SNMP secrets, or sensitive raw telemetry in notification payloads.
- Sanitize provider errors before storing or displaying them.
- Webhooks must use HTTPS, reject credentials in URLs, validate ports and hostnames, block loopback/private/link-local/multicast/reserved IP ranges, and revalidate DNS results at connection time to mitigate DNS rebinding.
- Disable redirects for webhook delivery or revalidate every redirect target under the same SSRF policy.
- Sign outbound webhooks with HMAC and include a timestamp and stable event ID for replay detection.
- Encrypt endpoint secrets with an application-managed key supplied outside the database; support key rotation.
- Keep tenant authorization checks on all preference, endpoint, and delivery-history APIs.

## Initial delivery scope

1. In-app incident notification feed and durable outbox.
2. Email delivery through a provider-neutral interface and one configurable adapter.
3. Signed outbound webhooks with strict SSRF defenses.
4. Per-user preferences and severity thresholds.
5. Delivery history, retry visibility, and operational metrics.

Telegram/SMS, escalation policies, maintenance windows, and multi-provider failover can follow after the initial pipeline is tested.

## Operational requirements

Expose worker health, queue depth, oldest pending event age, retry counts, and terminal failure counts. Provide graceful shutdown and ensure expired leases are recoverable. Document backup/restore implications for the outbox and delivery history.

## Testing

Test transaction rollback, concurrent claiming, lease expiry, idempotency, retry schedules, permanent vs transient errors, tenant isolation, preference filtering, secret redaction, webhook SSRF cases (including IPv4/IPv6 and DNS rebinding), and worker shutdown.


## Worker implementation status

The Go worker package at `backend/internal/notification` implements bounded batch claiming with `FOR UPDATE SKIP LOCKED`, expiring leases, dispatch outside database transactions, bounded concurrency, per-delivery timeouts, graceful cancellation, retry backoff with jitter, terminal failure handling, and sanitized persisted error codes. It deliberately requires a `Dispatcher`; no provider is configured by this package, so events must not be marked delivered until a real delivery adapter succeeds. Unit tests use a fake store and dispatcher. PostgreSQL integration coverage now exercises exclusive concurrent claims, successful completion, retryable and permanent failures, and expired-lease recovery. These tests still need a green CI run on the latest branch head before this milestone is considered verified.

## Implemented in-app delivery

- `backend/cmd/netcore-notifications` runs the standalone notification worker. It reads `DATABASE_URL`, applies migrations, and shuts down on SIGINT/SIGTERM.
- The worker claims outbox rows in bounded batches with `FOR UPDATE SKIP LOCKED`, commits leases before dispatch, and recovers expired processing leases.
- `InboxDispatcher` fans incident events out to the organization's current members. A unique `(organization_id, outbox_id, user_id)` constraint makes retries idempotent.
- `notification_inbox` stores each user's notification with read state. The API exposes list, unread filtering/count, mark-one-read, and mark-all-read routes under the organization scope.
- Every inbox query is scoped by organization and authenticated user. Members cannot read or update another member's inbox.

Run the worker from the backend module with `go run ./cmd/netcore-notifications`. The API and worker can both apply migrations safely through the migration runner's database lock. The worker composes in-app delivery, optional SMTP email delivery, and signed webhooks when the webhook encryption keyring is configured. The webhook dispatcher is registered before the composite is constructed, and a separate poller retries durable endpoint deliveries independently after the primary outbox event is acknowledged.

## Current limitations

- Worker and dispatcher unit coverage exists. PostgreSQL worker lifecycle tests cover concurrent claims, completion, retryable/permanent failure, and lease recovery; end-to-end inbox delivery and crash-after-provider-acceptance tests remain outstanding.
- The worker is a separate process and must be deployed as a background service alongside the API. The API does not start a hidden worker goroutine.
- Signed webhook transport and secret encryption primitives exist, and migration 000012 establishes tenant-scoped endpoint storage plus per-endpoint delivery state/lease fields. Keyring-aware API encryption, signed worker dispatch, per-endpoint durable delivery leases, and a separate retry poller are implemented. Bulk key re-encryption tooling and PostgreSQL delivery concurrency/failure-injection tests remain future work.


## Per-user in-app preferences

Each organization member can configure their own in-app notification delivery using `GET` and `PUT /api/v1/organizations/{organizationID}/notification-preferences`. Defaults are enabled with minimum severity `info`. Supported minimum severity values are `info`, `warning`, `major`, and `critical`; the inbox dispatcher filters each event against the recipient's preference before creating an inbox row. Preferences are scoped to both organization and authenticated user, and are removed when membership is removed. Email and webhook preferences are not yet available.


## Delivery observability

Migration `000009_notification_delivery_observability` adds a durable attempt ledger and queue timestamps. Each claim creates a `started` attempt in the same transaction that leases the outbox event. Success marks that attempt `delivered`; retryable and permanent failures become `retryable_failed` and `permanent_failed`. If a worker lease expires while an attempt is still active, the next claimant closes it as `abandoned` with the safe code `worker_lease_expired`.

The authenticated organization-scoped endpoint `GET /api/v1/organizations/{organizationID}/notification-deliveries` returns queue counts (pending, processing, delivered, failed), the age of the oldest pending/processing event, and recent attempt records. The optional `limit` is bounded to 1–100. No provider secrets or raw provider error messages are exposed. Access follows the organization's `organization:read` permission.

This is an operational API foundation, not yet a visual delivery dashboard or a complete metrics exporter. PostgreSQL integration tests in `backend/internal/notification/worker_integration_test.go` exercise actual worker claim/complete/retry/lease-expiry transitions. CI verification is required before production use.
## Optional incident email delivery

The notification worker supports an optional SMTP transport. Configure NETCORE_SMTP_HOST, NETCORE_SMTP_PORT, NETCORE_SMTP_USERNAME, NETCORE_SMTP_PASSWORD, and NETCORE_SMTP_FROM in the worker's secret environment; never commit real credentials. The transport requires STARTTLS with certificate verification and TLS 1.2 or newer. If the host is unset, email delivery remains disabled and in-app delivery continues normally.

Email is opt-in per member through the notification preferences API and the Notifications settings panel. The default is disabled. The email dispatcher sends only incident-created and incident-recovered messages, respects each recipient's minimum-severity preference, and uses plain text rather than rendering untrusted event content as HTML. Provider response bodies and recipient addresses are not persisted in delivery error records.

The current SMTP adapter is a first provider implementation behind the provider-neutral EmailSender interface. Delivery is at-least-once: if an SMTP server accepts a message but the worker loses the acknowledgement, a retry may produce a duplicate. A future provider adapter with idempotency support and a channel-specific delivery ledger should reduce that ambiguity before high-volume production use. Configure SPF, DKIM, and DMARC for the sender domain before enabling production email.


## Email recipient retry protection

Migration `000011_notification_email_delivery_ledger` records successful delivery per organization, outbox event, and member. The email dispatcher skips recipients already recorded as delivered, so a later retry after another recipient failed does not resend to the successful recipients. It also passes a stable event-and-recipient idempotency key through the provider-neutral `EmailMessage` contract for providers that support idempotency.

The SMTP adapter cannot guarantee exactly-once delivery: SMTP has no standard idempotency-key contract, and a process can fail after the server accepts a message but before the database records success. In that narrow failure window a duplicate remains possible. This is explicitly at-least-once delivery, not an exactly-once guarantee. PostgreSQL integration tests verify severity filtering, successful-recipient ledger writes, and ordinary retry deduplication; real SMTP delivery still requires staging credentials and provider testing.


## Signed webhook transport foundation

The notification package now includes an HTTPS webhook sender with HMAC-SHA256 signatures over the timestamp, stable event ID, and exact JSON payload (`timestamp.event_id.payload`). Requests include the stable event ID, timestamp, signature version, and Netcore user agent; binding the event ID prevents an intermediary from substituting that header without invalidating the signature. The sender bounds payload and response sizes, uses TLS 1.2+, applies a strict timeout, and refuses redirects.

The destination policy requires HTTPS on port 443, rejects URL credentials/query/fragment, and blocks loopback, private, link-local, multicast, unspecified, carrier-grade NAT, documentation, benchmarking, and other reserved address ranges. DNS answers are checked before dispatch and resolved again inside the custom dialer; every returned address must be public, and the connection is made directly to a checked IP while preserving the original hostname for TLS verification. Mixed public/private DNS answers are rejected.

This is a transport/security foundation only. Tenant-scoped endpoint management, encrypted-at-rest secret storage and key rotation, per-recipient webhook preferences, durable delivery ledger, API/UI, and PostgreSQL integration tests are not yet implemented. Do not expose webhook configuration as a production feature until those pieces and real deployment tests are complete.


## Webhook secret encryption foundation

The notification package provides an AES-256-GCM secret cipher. Configure its key as base64-encoded 32-byte random key material from a runtime secret manager; never commit it or store it in PostgreSQL. Envelopes include a format version, a fresh random nonce, and authenticated ciphertext. Callers must supply associated data containing both organization and endpoint IDs, which prevents moving an encrypted secret between tenants or endpoints. Secret generation uses 256 bits from the operating-system cryptographic random source and should be returned only once during endpoint creation or rotation.

This encryption primitive is not endpoint management by itself. Production integration still requires a key-rotation strategy (including key IDs/versioning), tenant-scoped endpoint CRUD, transactional audit records, durable per-endpoint delivery claims/ledger, and operational recovery procedures. Do not enable webhook configuration until those controls and end-to-end tests are complete.


## Webhook endpoint management API

Webhook management is restricted to organization owners. Configure `NETCORE_WEBHOOK_ENCRYPTION_KEY` as a base64-encoded, cryptographically random 32-byte key in the API secret environment. Optionally set `NETCORE_WEBHOOK_ENCRYPTION_KEY_ID` (defaults to `primary`). The API deliberately returns 503 for create/rotate operations when encryption is unavailable; it never falls back to plaintext storage.

- `GET /api/v1/organizations/{organizationID}/webhooks` lists endpoint metadata without secrets.
- `POST /api/v1/organizations/{organizationID}/webhooks` creates an HTTPS endpoint and returns its signing secret once.
- `POST /api/v1/organizations/{organizationID}/webhooks/{endpointID}/rotate-secret` replaces the secret and invalidates the old one.
- `POST /api/v1/organizations/{organizationID}/webhooks/{endpointID}/revoke` disables the endpoint, clears its encrypted secret, and terminally closes pending deliveries.

Creation currently permits only `incident.created` and `incident.recovered`. The URL validator rejects non-HTTPS URLs, non-443 ports, URL credentials, query strings, fragments, and local hostnames; the sender repeats public-address resolution and connection-time checks. The encryption key ID is stored with each endpoint. The API now supports a configured keyring for decrypting historical keys and encrypting new or rotated secrets; keep historical keys configured until all dependent records have been re-encrypted. Webhook dispatch is not yet connected to the notification worker, so endpoint CRUD does not imply events are being sent.

### Webhook management integration coverage

The HTTP API PostgreSQL integration suite covers the owner-only endpoint lifecycle:
- create returns a one-time signing secret with `Cache-Control: no-store`;
- stored credentials are encrypted with AES-256-GCM and bound to organization and endpoint IDs;
- list responses never expose signing secrets;
- administrators without owner permission are denied, and cross-tenant access is concealed;
- rotation replaces the previous encrypted secret;
- revocation disables the endpoint, clears its encrypted secret, and records an audit event.

These tests run as part of `go test ./...` when `NETCORE_TEST_DATABASE_URL` points to a disposable PostgreSQL database. They do not yet validate outbound webhook delivery; the worker is still not connected to the webhook delivery ledger.


## Webhook encryption keyring

The API supports a keyring through `NETCORE_WEBHOOK_ENCRYPTION_KEYS`, a JSON object mapping stable key IDs to base64-encoded 32-byte AES keys, and `NETCORE_WEBHOOK_ENCRYPTION_KEY_ID`, which selects the active key for new endpoint secrets. For example, configure the JSON value as `{"primary":"<base64-key>","previous":"<base64-old-key>"}` and set the active ID to `primary`. Keep every historical key needed by existing endpoint rows until those rows have been re-encrypted and verified; remove an old key only after no row references it. Key IDs are validated and unknown IDs fail closed. The older single-key `NETCORE_WEBHOOK_ENCRYPTION_KEY` setting remains supported for compatibility, but it cannot decrypt records after changing key material under the same ID. Do not rotate key material under an existing ID.

The notification package provides `SecretKeyring.Encrypt`, `Decrypt`, and `Reencrypt`: new writes use only the active key, while reads select the exact key ID stored with the endpoint. Re-encryption preserves organization/endpoint associated-data binding. This primitive is now integrated into API create/rotate operations; bulk re-encryption tooling and worker-side decryption/dispatch are still pending. Invalid JSON, invalid key material, or a missing active key is logged at API startup and leaves webhook creation and rotation unavailable rather than falling back to plaintext. If no key is configured, the API emits a startup warning; ordinary API readiness remains available because webhook delivery is an optional integration.


## Signed webhook delivery worker

The notification worker can deliver signed webhooks when its runtime has the same `NETCORE_WEBHOOK_ENCRYPTION_KEYS` keyring (or the legacy single-key setting) and active key ID as the API. The worker creates one durable delivery record per subscribed endpoint/outbox event, claims each record with a unique lease token, and records delivery, retryable failure, or permanent failure independently from the shared notification outbox. Retry delays use bounded exponential backoff with jitter; stale workers cannot update a delivery after its lease token has been replaced. Endpoint revocation clears pending/processing delivery leases in the same transaction as disabling the endpoint.

Webhook payloads are reconstructed from the trusted incident event columns and bounded before signing. The sender uses HTTPS on port 443, public-address validation at resolution and connection time, no redirects or proxy, and HMAC-SHA256 signatures binding timestamp, event ID, and exact payload bytes. Provider response bodies and raw errors are not persisted.

Delivery is **at least once**, not exactly once: if the receiver accepts a request but the worker loses its connection before receiving the response, a later retry can send the same event again. Receivers should deduplicate using `X-Netcore-Event-ID`. The endpoint must also verify the signature and enforce a timestamp replay window. The worker's per-endpoint retry lifecycle is independent of inbox/email delivery; permanent endpoint failures do not block those other channels.
