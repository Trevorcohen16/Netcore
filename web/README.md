# Netcore Web

Next.js operator console for the Netcore network operations platform.

## Local development

1. Start PostgreSQL and the Go API using the repository's Docker Compose instructions.
2. Copy `.env.example` to `.env.local` in the `web` directory (or export the variable in your shell).
3. Set `NETCORE_API_URL=http://127.0.0.1:8080` when the Go API is running locally.
4. Install dependencies and start the dashboard:

```bash
npm install
npm run dev
```

Open http://localhost:3000.

## API connection

The Next.js server rewrites same-origin `/api/*` requests to `NETCORE_API_URL`. This keeps the browser on the dashboard origin and allows the HttpOnly session cookie to be proxied to the Go API without exposing credentials to client-side JavaScript.

For deployment, set `NETCORE_API_URL` to the HTTPS origin of the deployed Netcore API. The API must use production cookie settings (`NETCORE_ENV=production`) when served over HTTPS.

## Current functionality

- Account registration and sign-in through the Go API.
- Organization membership discovery.
- Live site and device inventory.
- Per-device derived health and historical monitoring data.
- Clear empty and unknown states when telemetry has not arrived.

The dashboard intentionally does not fabricate traffic, uptime, incident, or device readings. SNMP telemetry, traffic analytics, incident workflows, and device/site creation UI are later roadmap milestones.
