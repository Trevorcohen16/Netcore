export type User = { id: string; email: string; display_name: string };
export type Organization = { id: string; name: string; slug: string; role: string };
export type Site = { id: string; name: string; code?: string; address?: string; description?: string; latitude?: number; longitude?: number; timezone: string };
export type Device = { id: string; site_id: string; name: string; hostname: string; management_address: string; vendor: string; model: string; device_type: string; status: string; monitoring_enabled: boolean; last_seen_at: string | null };
export type Collector = { id: string; name: string; site_id?: string; status: "pending" | "active" | "revoked"; agent_version?: string; last_seen_at?: string; created_at: string; enrolled_at?: string; revoked_at?: string };
export type Health = { status: "online" | "degraded" | "unreachable" | "unknown"; reason: string; last_check_at?: string; packet_loss_percent: number; average_latency_ms?: number; consecutive_timeouts: number };
export type History = { range: string; summary: { checks: number; successful: number; timed_out: number; availability_percent: number; packet_loss_percent: number; average_latency_ms: number | null; p95_latency_ms: number | null }; series: Array<{ bucket: string; checks: number; successful: number; timed_out: number; packet_loss_percent: number; average_latency_ms?: number }> };

export type AlertRule = { id: string; name: string; metric: "device_unreachable" | "packet_loss" | "latency"; threshold?: number; severity: "info" | "warning" | "major" | "critical"; enabled: boolean; created_at: string; updated_at: string };
export type Incident = { id: string; site_id?: string; device_id?: string; title: string; description?: string; severity: string; status: "open" | "acknowledged" | "investigating" | "resolved"; assigned_user_id?: string; opened_at: string; acknowledged_at?: string; resolved_at?: string };
export type IncidentEvent = { id: number; type: string; message?: string; actor_user_id?: string; created_at: string };
export type NotificationPreferences = { in_app_enabled: boolean; email_enabled: boolean; minimum_severity: "info" | "warning" | "major" | "critical" };
export type NotificationDeliveryAttempt = { id: string; outbox_id: string; event_type: string; attempt_number: number; worker_id: string; status: "started" | "delivered" | "retryable_failed" | "permanent_failed" | "exhausted" | "abandoned"; started_at: string; completed_at?: string; duration_ms?: number; error_code?: string };
export type NotificationDeliveryHistory = { summary: { pending: number; processing: number; delivered: number; failed: number; oldest_pending_age_seconds: number }; attempts: NotificationDeliveryAttempt[]; count: number };
export type InboxNotification = { id: string; event_type: string; payload: { incident_id?: string; title?: string; severity?: string; status?: string; site_id?: string; device_id?: string }; created_at: string; read_at?: string };
export type WebhookEndpoint = { id: string; label: string; url: string; enabled: boolean; events: string[]; created_at: string; updated_at: string };

type APIError = { message?: string; error?: string };

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await fetch(path, { ...init, credentials: "include", cache: "no-store", headers: { "Content-Type": "application/json", ...init.headers } });
  if (!response.ok) {
    const body = await response.json().catch(() => ({})) as APIError;
    throw new Error(body.message || `Request failed (${response.status})`);
  }
  if (response.status === 204) return undefined as T;
  return response.json() as Promise<T>;
}

export const endpoints = {
  me: () => api<{ user: User; organizations: Organization[] }>("/api/v1/auth/me"),
  login: (email: string, password: string) => api<{ user: User }>("/api/v1/auth/login", { method: "POST", body: JSON.stringify({ email, password }) }),
  register: (input: { email: string; password: string; display_name: string; organization_name: string }) => api<{ user: User; organization: Organization }>("/api/v1/auth/register", { method: "POST", body: JSON.stringify(input) }),
  logout: () => api<void>("/api/v1/auth/logout", { method: "POST" }),
  sites: (org: string) => api<{ sites: Site[]; count: number }>(`/api/v1/organizations/${org}/sites`),
  createSite: (org: string, input: { name: string; code?: string; address?: string; description?: string; timezone?: string }) => api<Site>(`/api/v1/organizations/${org}/sites`, { method: "POST", body: JSON.stringify(input) }),
  updateSite: (org: string, site: string, name: string) => api<Site>(`/api/v1/organizations/${org}/sites/${site}`, { method: "PATCH", body: JSON.stringify({ name }) }),
  devices: (org: string) => api<{ devices: Device[]; count: number }>(`/api/v1/organizations/${org}/devices?limit=100`),
  createDevice: (org: string, input: { site_id: string; name: string; management_address: string; hostname?: string; vendor?: string; model?: string; device_type: string }) => api<Device>(`/api/v1/organizations/${org}/devices`, { method: "POST", body: JSON.stringify(input) }),
  updateDevice: (org: string, device: string, input: { name: string; monitoring_enabled?: boolean }) => api<Device>(`/api/v1/organizations/${org}/devices/${device}`, { method: "PATCH", body: JSON.stringify(input) }),
  collectors: (org: string) => api<{ collectors: Collector[]; count: number }>(`/api/v1/organizations/${org}/collectors`),
  createCollector: (org: string, input: { name: string; site_id: string; device_ids: string[] }) => api<{ collector_id: string; name: string; status: string; enrollment_token: string; expires_at: string; warning: string }>(`/api/v1/organizations/${org}/collectors`, { method: "POST", body: JSON.stringify(input) }),
  rotateCollector: (org: string, collector: string) => api<{ collector_id: string; credential: string; credential_version: number; message: string }>(`/api/v1/organizations/${org}/collectors/${collector}/rotate`, { method: "POST" }),
  revokeCollector: (org: string, collector: string) => api<{ status: string; collector_id: string }>(`/api/v1/organizations/${org}/collectors/${collector}/revoke`, { method: "POST" }),

  alertRules: (org: string) => api<{ rules: AlertRule[]; count: number }>(`/api/v1/organizations/${org}/alert-rules`),
  createAlertRule: (org: string, input: { name: string; metric: string; threshold?: number; severity: string }) => api<AlertRule>(`/api/v1/organizations/${org}/alert-rules`, { method: "POST", body: JSON.stringify(input) }),
  updateAlertRule: (org: string, rule: AlertRule, enabled: boolean) => api<AlertRule>(`/api/v1/organizations/${org}/alert-rules/${rule.id}`, { method: "PATCH", body: JSON.stringify({ name: rule.name, metric: rule.metric, threshold: rule.threshold ?? null, severity: rule.severity, enabled }) }),
  incidents: (org: string, status = "") => api<{ incidents: Incident[]; count: number }>(`/api/v1/organizations/${org}/incidents${status ? `?status=${status}` : ""}`),
  incidentAction: (org: string, id: string, action: "acknowledge" | "investigate" | "resolve") => api<Incident>(`/api/v1/organizations/${org}/incidents/${id}/${action}`, { method: "POST" }),
  assignIncident: (org: string, id: string, userID: string) => api<{ status: string }>(`/api/v1/organizations/${org}/incidents/${id}/assign`, { method: "POST", body: JSON.stringify({ user_id: userID }) }),
  commentIncident: (org: string, id: string, message: string) => api<{ status: string }>(`/api/v1/organizations/${org}/incidents/${id}/comments`, { method: "POST", body: JSON.stringify({ message }) }),
  incidentTimeline: (org: string, id: string) => api<{ events: IncidentEvent[]; count: number }>(`/api/v1/organizations/${org}/incidents/${id}/timeline`),
  webhooks: (org: string) => api<{ endpoints: WebhookEndpoint[]; count: number }>(`/api/v1/organizations/${org}/webhooks`),
  createWebhook: (org: string, input: { label: string; url: string; events: string[] }) => api<{ endpoint: WebhookEndpoint; signing_secret: string; warning: string }>(`/api/v1/organizations/${org}/webhooks`, { method: "POST", body: JSON.stringify(input) }),
  rotateWebhook: (org: string, id: string) => api<{ endpoint_id: string; signing_secret: string; warning: string }>(`/api/v1/organizations/${org}/webhooks/${id}/rotate-secret`, { method: "POST" }),
  revokeWebhook: (org: string, id: string) => api<void>(`/api/v1/organizations/${org}/webhooks/${id}/revoke`, { method: "POST" }),
  notificationPreferences: (org: string) => api<NotificationPreferences>(`/api/v1/organizations/${org}/notification-preferences`),
  updateNotificationPreferences: (org: string, preferences: NotificationPreferences) => api<NotificationPreferences>(`/api/v1/organizations/${org}/notification-preferences`, { method: "PUT", body: JSON.stringify(preferences) }),
  notifications: (org: string) => api<{ notifications: InboxNotification[]; count: number; unread_count: number }>(`/api/v1/organizations/${org}/notifications?limit=50`),
  notificationDeliveries: (org: string) => api<NotificationDeliveryHistory>(`/api/v1/organizations/${org}/notification-deliveries?limit=50`),
  markNotificationRead: (org: string, id: string) => api<{ status: string }>(`/api/v1/organizations/${org}/notifications/${id}/read`, { method: "POST" }),
  markAllNotificationsRead: (org: string) => api<{ status: string; updated: number }>(`/api/v1/organizations/${org}/notifications/read-all`, { method: "POST" }),
  health: (org: string, device: string) => api<Health>(`/api/v1/organizations/${org}/devices/${device}/health`),
  history: (org: string, device: string, range: string) => api<History>(`/api/v1/organizations/${org}/devices/${device}/history?range=${range}`),
};
