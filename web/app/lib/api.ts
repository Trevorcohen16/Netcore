export type User = { id: string; email: string; display_name: string };
export type Organization = { id: string; name: string; slug: string; role: string };
export type Site = { id: string; name: string; code: string; address: string; description: string; timezone: string };
export type Device = { id: string; site_id: string; name: string; hostname: string; management_address: string; vendor: string; model: string; device_type: string; status: string; monitoring_enabled: boolean; last_seen_at: string | null };
export type Health = { status: "online" | "degraded" | "unreachable" | "unknown"; reason: string; last_check_at?: string; packet_loss_percent: number; average_latency_ms?: number; consecutive_timeouts: number };
export type History = { range: string; summary: { checks: number; successful: number; timed_out: number; availability_percent: number; packet_loss_percent: number; average_latency_ms: number | null; p95_latency_ms: number | null }; series: Array<{ bucket: string; checks: number; successful: number; timed_out: number; packet_loss_percent: number; average_latency_ms?: number }> };
type APIError = { message?: string; error?: string };

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await fetch(path, {
    ...init,
    credentials: "include",
    cache: "no-store",
    headers: { "Content-Type": "application/json", ...init.headers },
  });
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
  devices: (org: string) => api<{ devices: Device[]; count: number }>(`/api/v1/organizations/${org}/devices?limit=100`),
  health: (org: string, device: string) => api<Health>(`/api/v1/organizations/${org}/devices/${device}/health`),
  history: (org: string, device: string, range: string) => api<History>(`/api/v1/organizations/${org}/devices/${device}/history?range=${range}`),
};
