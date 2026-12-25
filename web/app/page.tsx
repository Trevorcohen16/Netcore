"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { Device, Health, History, Organization, Site, User, endpoints } from "./lib/api";
import CollectorPanel from "./CollectorPanel";
import AlertingPanel from "./AlertingPanel";
import NotificationPanel from "./NotificationPanel";
import NotificationDeliveryPanel from "./NotificationDeliveryPanel";
import WebhookPanel from "./WebhookPanel";

type View = "overview" | "devices" | "sites" | "collectors" | "incidents" | "notifications" | "delivery" | "webhooks";
type LoadState = "loading" | "ready" | "error";

export default function Home() {
  const [user, setUser] = useState<User | null>(null);
  const [organizations, setOrganizations] = useState<Organization[]>([]);
  const [organizationID, setOrganizationID] = useState("");
  const [devices, setDevices] = useState<Device[]>([]);
  const [sites, setSites] = useState<Site[]>([]);
  const [health, setHealth] = useState<Record<string, Health>>({});
  const [view, setView] = useState<View>("overview");
  const [state, setState] = useState<LoadState>("loading");
  const [error, setError] = useState("");
  const [authMode, setAuthMode] = useState<"login" | "register">("login");
  const [authBusy, setAuthBusy] = useState(false);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [organizationName, setOrganizationName] = useState("");
  const [selectedDevice, setSelectedDevice] = useState<Device | null>(null);
  const [history, setHistory] = useState<History | null>(null);
  const [historyRange, setHistoryRange] = useState("24h");
  const [showSiteForm, setShowSiteForm] = useState(false);
  const [showDeviceForm, setShowDeviceForm] = useState(false);
  const [siteName, setSiteName] = useState("");
  const [siteCode, setSiteCode] = useState("");
  const [siteAddress, setSiteAddress] = useState("");
  const [siteTimezone, setSiteTimezone] = useState("Africa/Kampala");
  const [deviceName, setDeviceName] = useState("");
  const [deviceAddress, setDeviceAddress] = useState("");
  const [deviceType, setDeviceType] = useState("router");
  const [deviceSiteID, setDeviceSiteID] = useState("");
  const [saving, setSaving] = useState(false);

  const loadWorkspace = useCallback(async (orgID: string) => {
    setState("loading");
    setError("");
    try {
      const [deviceResult, siteResult] = await Promise.all([endpoints.devices(orgID), endpoints.sites(orgID)]);
      setDevices(deviceResult.devices);
      setSites(siteResult.sites);
      const healthEntries = await Promise.all(deviceResult.devices.map(async (device) => {
        try { return [device.id, await endpoints.health(orgID, device.id)] as const; }
        catch { return [device.id, { status: "unknown", reason: "health_unavailable", packet_loss_percent: 0, consecutive_timeouts: 0 } as Health] as const; }
      }));
      setHealth(Object.fromEntries(healthEntries));
      setState("ready");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Workspace data could not be loaded.");
      setState("error");
    }
  }, []);

  useEffect(() => {
    endpoints.me().then((result) => {
      setUser(result.user);
      setOrganizations(result.organizations);
      if (result.organizations[0]) {
        setOrganizationID(result.organizations[0].id);
        void loadWorkspace(result.organizations[0].id);
      } else setState("ready");
    }).catch(() => setState("ready"));
  }, [loadWorkspace]);

  const activeOrganization = organizations.find((item) => item.id === organizationID);
  const canManageOperations = ["owner", "admin", "operator"].includes(activeOrganization?.role || "");
  const online = devices.filter((device) => health[device.id]?.status === "online").length;
  const degraded = devices.filter((device) => health[device.id]?.status === "degraded").length;
  const unreachable = devices.filter((device) => health[device.id]?.status === "unreachable").length;
  const siteNames = useMemo(() => new Map(sites.map((site) => [site.id, site.name])), [sites]);

  async function submitAuth(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setAuthBusy(true); setError("");
    try {
      if (authMode === "register") {
        const result = await endpoints.register({ email, password, display_name: displayName, organization_name: organizationName });
        setUser(result.user);
        const me = await endpoints.me();
        setOrganizations(me.organizations);
        if (me.organizations[0]) {
          setOrganizationID(me.organizations[0].id);
          await loadWorkspace(me.organizations[0].id);
        }
      } else {
        const result = await endpoints.login(email, password);
        setUser(result.user);
        const me = await endpoints.me();
        setOrganizations(me.organizations);
        if (me.organizations[0]) {
          setOrganizationID(me.organizations[0].id);
          await loadWorkspace(me.organizations[0].id);
        }
      }
    } catch (err) { setError(err instanceof Error ? err.message : "Sign-in could not be completed."); }
    finally { setAuthBusy(false); }
  }

  async function createSite(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSaving(true); setError("");
    try {
      await endpoints.createSite(organizationID, { name: siteName, code: siteCode, address: siteAddress, timezone: siteTimezone });
      setSiteName(""); setSiteCode(""); setSiteAddress(""); setShowSiteForm(false);
      await loadWorkspace(organizationID);
    } catch (err) { setError(err instanceof Error ? err.message : "The site could not be created."); }
    finally { setSaving(false); }
  }

  async function createDevice(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSaving(true); setError("");
    try {
      await endpoints.createDevice(organizationID, { site_id: deviceSiteID, name: deviceName, management_address: deviceAddress, device_type: deviceType });
      setDeviceName(""); setDeviceAddress(""); setShowDeviceForm(false);
      await loadWorkspace(organizationID);
    } catch (err) { setError(err instanceof Error ? err.message : "The device could not be created."); }
    finally { setSaving(false); }
  }

  async function toggleMonitoring() {
    if (!selectedDevice) return;
    setSaving(true); setError("");
    try {
      await endpoints.updateDevice(organizationID, selectedDevice.id, { name: selectedDevice.name, monitoring_enabled: !selectedDevice.monitoring_enabled });
      await loadWorkspace(organizationID);
      const updated = (await endpoints.devices(organizationID)).devices.find((device) => device.id === selectedDevice.id);
      if (updated) setSelectedDevice(updated);
    } catch (err) { setError(err instanceof Error ? err.message : "Monitoring settings could not be updated."); }
    finally { setSaving(false); }
  }

  async function openDevice(device: Device) {
    setSelectedDevice(device); setHistory(null);
    try { setHistory(await endpoints.history(organizationID, device.id, historyRange)); }
    catch (err) { setError(err instanceof Error ? err.message : "Monitoring history could not be loaded."); }
  }

  async function changeHistoryRange(range: string) {
    setHistoryRange(range);
    if (selectedDevice) {
      try { setHistory(await endpoints.history(organizationID, selectedDevice.id, range)); }
      catch (err) { setError(err instanceof Error ? err.message : "Monitoring history could not be loaded."); }
    }
  }

  if (!user) return <main className="auth-shell"><section className="auth-card"><div className="brand auth-brand"><div className="brand-mark"><span /></div><div><strong>netcore</strong><small>NETWORK OPERATIONS</small></div></div><span className="eyebrow">NETWORK OPERATIONS PLATFORM</span><h1>{authMode === "login" ? "Welcome back" : "Create your workspace"}</h1><p className="auth-intro">Monitor infrastructure, understand network health and coordinate operations.</p><form onSubmit={submitAuth}>{authMode === "register" && <><label>Your name<input required minLength={2} value={displayName} onChange={(e) => setDisplayName(e.target.value)} placeholder="Full name" /></label><label>Organization name<input required minLength={2} value={organizationName} onChange={(e) => setOrganizationName(e.target.value)} placeholder="Your company or network" /></label></>}<label>Email address<input type="email" required value={email} onChange={(e) => setEmail(e.target.value)} placeholder="you@company.com" /></label><label>Password<input type="password" required minLength={authMode === "register" ? 12 : 1} value={password} onChange={(e) => setPassword(e.target.value)} placeholder={authMode === "register" ? "At least 12 characters" : "Your password"} /></label>{error && <p className="form-error">{error}</p>}<button className="primary-button auth-submit" disabled={authBusy}>{authBusy ? "Please wait…" : authMode === "login" ? "Sign in" : "Create account"}</button></form><p className="auth-switch">{authMode === "login" ? "New to Netcore?" : "Already have an account?"} <button onClick={() => { setAuthMode(authMode === "login" ? "register" : "login"); setError(""); }}> {authMode === "login" ? "Create an account" : "Sign in"}</button></p><small className="auth-foot">Netcore Community · Self-hosted network operations</small></section></main>;

  return <main className="app-shell">
    <aside className="app-sidebar"><div className="brand"><div className="brand-mark"><span /></div><div><strong>netcore</strong><small>NETWORK OPERATIONS</small></div></div>
      <div className="workspace-switch"><div className="workspace-avatar">{activeOrganization?.name?.slice(0, 2).toUpperCase() || "NC"}</div><div className="workspace-copy"><strong>{activeOrganization?.name || "Your workspace"}</strong><span>{activeOrganization?.role || "Organization"}</span></div></div>
      <nav className="app-nav"><p>WORKSPACE</p><button className={view === "overview" ? "active" : ""} onClick={() => { setView("overview"); setSelectedDevice(null); }}>▦ <span>Overview</span></button><button className={view === "devices" ? "active" : ""} onClick={() => { setView("devices"); setSelectedDevice(null); }}>◫ <span>Infrastructure</span></button><button className={view === "sites" ? "active" : ""} onClick={() => { setView("sites"); setSelectedDevice(null); }}>⌖ <span>Sites</span></button><p>MANAGEMENT</p><button className={view === "collectors" ? "active" : ""} onClick={() => { setView("collectors"); setSelectedDevice(null); }}>◉ <span>Collectors</span></button><button className={view === "incidents" ? "active" : ""} onClick={() => { setView("incidents"); setSelectedDevice(null); }}>! <span>Alerting & incidents</span></button><button className={view === "notifications" ? "active" : ""} onClick={() => { setView("notifications"); setSelectedDevice(null); }}>♧ <span>Notifications</span></button><button className={view === "delivery" ? "active" : ""} onClick={() => { setView("delivery"); setSelectedDevice(null); }}>◷ <span>Delivery history</span></button><button className={view === "webhooks" ? "active" : ""} onClick={() => { setView("webhooks"); setSelectedDevice(null); }}>↗ <span>Webhooks</span></button><button onClick={() => loadWorkspace(organizationID)}>↻ <span>Refresh data</span></button></nav>
      <div className="sidebar-user"><div className="profile-avatar">{user.display_name.slice(0,1).toUpperCase()}</div><div><strong>{user.display_name}</strong><span>{user.email}</span></div><button title="Sign out" onClick={async () => { await endpoints.logout(); setUser(null); setOrganizations([]); setDevices([]); }}>↗</button></div>
    </aside>
    <section className="app-main"><header className="app-topbar"><div><span>Workspace</span><b>/</b><strong>{selectedDevice?.name || (view === "overview" ? "Overview" : view === "devices" ? "Infrastructure" : view === "collectors" ? "Collectors" : view === "incidents" ? "Alerting & incidents" : view === "notifications" ? "Notifications" : view === "delivery" ? "Delivery history" : view === "webhooks" ? "Webhooks" : "Sites")}</strong></div><span className="connection-label"><i /> Live API connection</span></header>
      <div className="app-content">
        <div className="page-heading"><div><span className="eyebrow">NETWORK OPERATIONS</span><h1>{selectedDevice ? selectedDevice.name : view === "overview" ? "Network overview" : view === "devices" ? "Infrastructure" : view === "collectors" ? "Collectors" : view === "incidents" ? "Alerting & incidents" : view === "notifications" ? "Notifications" : view === "delivery" ? "Notification delivery" : "Sites & locations"}</h1><p>{selectedDevice ? selectedDevice.management_address : "Operational visibility across your connected network."}</p></div><div className="heading-actions">{organizations.length > 1 && <select value={organizationID} onChange={(e) => { setOrganizationID(e.target.value); void loadWorkspace(e.target.value); }}>{organizations.map((org) => <option key={org.id} value={org.id}>{org.name}</option>)}</select>}<button className="secondary-button" onClick={() => loadWorkspace(organizationID)}>↻ Refresh</button></div></div>
        {error && <div className="app-alert">{error}<button onClick={() => setError("")}>Dismiss</button></div>}
        {state === "loading" && <div className="loading-panel"><span className="loader" /> Loading organization data…</div>}
        {state === "error" && <div className="empty-panel"><h2>We couldn&apos;t load this workspace</h2><p>{error}</p><button className="primary-button" onClick={() => loadWorkspace(organizationID)}>Try again</button></div>}
        {state === "ready" && !organizationID && <div className="empty-panel"><h2>No organization found</h2><p>Create an account with an organization to start monitoring infrastructure.</p></div>}
        {state === "ready" && !selectedDevice && view === "overview" && <><div className="metric-grid"><Metric label="REGISTERED DEVICES" value={devices.length.toString()} detail="In this organization" /><Metric label="ONLINE" value={online.toString()} detail="Recent healthy checks" tone="good" /><Metric label="DEGRADED" value={degraded.toString()} detail="Needs investigation" tone="warn" /><Metric label="UNREACHABLE" value={unreachable.toString()} detail="Repeated probe timeouts" tone="bad" /></div><section className="data-panel"><div className="panel-title"><div><h2>Device health</h2><p>Derived from recent collector observations. Unknown means no fresh result is available.</p></div><button className="text-action" onClick={() => setView("devices")}>View inventory →</button></div><DeviceTable devices={devices.slice(0,8)} health={health} siteNames={siteNames} onSelect={openDevice} /></section><section className="data-panel"><div className="panel-title"><div><h2>Network sites</h2><p>Registered sites and points of presence</p></div><button className="text-action" onClick={() => setView("sites")}>View all sites →</button></div><SiteList sites={sites.slice(0,5)} /></section></>}
        {state === "ready" && !selectedDevice && view === "devices" && <section className="data-panel"><div className="panel-title"><div><h2>Device inventory</h2><p>{devices.length} registered devices</p></div>{canManageOperations && <button className="primary-button" onClick={() => { setDeviceSiteID(sites[0]?.id || ""); setShowDeviceForm(!showDeviceForm); }}>Add device</button>}</div>{showDeviceForm && <form className="management-form" onSubmit={createDevice}><label>Site<select required value={deviceSiteID} onChange={(e) => setDeviceSiteID(e.target.value)}><option value="">Select a site</option>{sites.map((site) => <option key={site.id} value={site.id}>{site.name}</option>)}</select></label><label>Device name<input required minLength={2} maxLength={120} value={deviceName} onChange={(e) => setDeviceName(e.target.value)} placeholder="Core router" /></label><label>Management IP address<input required value={deviceAddress} onChange={(e) => setDeviceAddress(e.target.value)} placeholder="192.0.2.10" /></label><label>Device type<select value={deviceType} onChange={(e) => setDeviceType(e.target.value)}>{["router","switch","firewall","access_point","server","olt","onu","other"].map((type) => <option key={type} value={type}>{type.replaceAll("_"," ")}</option>)}</select></label><div className="form-actions"><button type="button" className="secondary-button" onClick={() => setShowDeviceForm(false)}>Cancel</button><button className="primary-button" disabled={saving || !sites.length}>{saving ? "Saving…" : "Create device"}</button></div>{!sites.length && <p className="form-hint">Create a site before adding a device.</p>}</form>}<DeviceTable devices={devices} health={health} siteNames={siteNames} onSelect={openDevice} /></section>}
        {state === "ready" && !selectedDevice && view === "collectors" && <CollectorPanel organizationID={organizationID} role={activeOrganization?.role || ""} devices={devices} sites={sites} />}
        {state === "ready" && !selectedDevice && view === "incidents" && <AlertingPanel organizationID={organizationID} role={activeOrganization?.role || ""} userID={user.id} />}
        {state === "ready" && !selectedDevice && view === "notifications" && <NotificationPanel organizationID={organizationID} />}
        {state === "ready" && !selectedDevice && view === "delivery" && <NotificationDeliveryPanel organizationID={organizationID} />}
        {state === "ready" && !selectedDevice && view === "webhooks" && <WebhookPanel organizationID={organizationID} role={activeOrganization?.role || ""} />}
        {state === "ready" && !selectedDevice && view === "sites" && <section className="data-panel"><div className="panel-title"><div><h2>Sites & locations</h2><p>{sites.length} registered locations</p></div>{canManageOperations && <button className="primary-button" onClick={() => setShowSiteForm(!showSiteForm)}>Add site</button>}</div>{showSiteForm && <form className="management-form" onSubmit={createSite}><label>Site name<input required minLength={2} maxLength={120} value={siteName} onChange={(e) => setSiteName(e.target.value)} placeholder="Kampala POP" /></label><label>Site code<input maxLength={32} value={siteCode} onChange={(e) => setSiteCode(e.target.value.toUpperCase())} placeholder="KLA-POP-01" /></label><label>Address<input maxLength={300} value={siteAddress} onChange={(e) => setSiteAddress(e.target.value)} placeholder="Area, city, country" /></label><label>Timezone<input required value={siteTimezone} onChange={(e) => setSiteTimezone(e.target.value)} placeholder="Africa/Kampala" /></label><div className="form-actions"><button type="button" className="secondary-button" onClick={() => setShowSiteForm(false)}>Cancel</button><button className="primary-button" disabled={saving}>{saving ? "Saving…" : "Create site"}</button></div></form>}<SiteList sites={sites} /></section>}
        {selectedDevice && <section className="data-panel"><div className="panel-title"><div><h2>Monitoring history</h2><p>Recorded observations for this device</p></div><select value={historyRange} onChange={(e) => void changeHistoryRange(e.target.value)}><option value="1h">Last hour</option><option value="24h">Last 24 hours</option><option value="7d">Last 7 days</option><option value="30d">Last 30 days</option></select></div><div className="detail-health"><HealthPill status={health[selectedDevice.id]?.status || "unknown"} /><span>{health[selectedDevice.id]?.reason?.replaceAll("_"," ") || "No recent health data"}</span><span>Last check: {health[selectedDevice.id]?.last_check_at ? new Date(health[selectedDevice.id].last_check_at!).toLocaleString() : "Not available"}</span>{canManageOperations && <button className="secondary-button" disabled={saving} onClick={() => void toggleMonitoring()}>{selectedDevice.monitoring_enabled ? "Pause monitoring" : "Enable monitoring"}</button>}</div>{history ? <><div className="history-metrics"><Metric label="AVAILABILITY" value={history.summary.checks ? history.summary.availability_percent.toFixed(2)+"%" : "—"} detail={history.summary.checks+" checks"} /><Metric label="PACKET LOSS" value={history.summary.checks ? history.summary.packet_loss_percent.toFixed(2)+"%" : "—"} detail={history.summary.timed_out+" timeouts"} /><Metric label="AVG. LATENCY" value={history.summary.average_latency_ms == null ? "—" : history.summary.average_latency_ms.toFixed(1)+" ms"} detail="Successful checks" /><Metric label="P95 LATENCY" value={history.summary.p95_latency_ms == null ? "—" : history.summary.p95_latency_ms.toFixed(1)+" ms"} detail="Successful checks" /></div><div className="history-list">{history.series.length ? history.series.map((point) => <div key={point.bucket}><span>{new Date(point.bucket).toLocaleString()}</span><strong>{point.successful}/{point.checks} successful</strong><span>{point.packet_loss_percent.toFixed(1)}% loss</span><span>{point.average_latency_ms == null ? "—" : point.average_latency_ms.toFixed(1)+" ms"}</span></div>) : <p className="empty-copy">No observations have been received for this period yet.</p>}</div></> : <p className="empty-copy">Loading monitoring history…</p>}<button className="secondary-button back-button" onClick={() => setSelectedDevice(null)}>← Back to {view === "overview" ? "overview" : "inventory"}</button></section>}
        {state === "ready" && devices.length === 0 && view !== "sites" && view !== "collectors" && <div className="empty-panel"><h2>No devices registered yet</h2><p>Add your first site and device through the Netcore API, then enroll a collector to begin receiving real monitoring data.</p></div>}
        <footer className="app-footer"><span>NETCORE COMMUNITY · 0.1.0-DEV</span><span>Only verified API data is shown. No sample telemetry is mixed into this workspace.</span></footer>
      </div>
    </section>
  </main>;
}

function Metric({ label, value, detail, tone = "" }: { label: string; value: string; detail: string; tone?: string }) {
  return <section className="metric-card"><span>{label}</span><strong className={tone}>{value}</strong><small>{detail}</small></section>;
}
function HealthPill({ status }: { status: string }) {
  return <span className={"health-pill "+status}><i />{status}</span>;
}
function DeviceTable({ devices, health, siteNames, onSelect }: { devices: Device[]; health: Record<string, Health>; siteNames: Map<string,string>; onSelect: (device: Device) => void }) {
  if (!devices.length) return <p className="empty-copy">No devices registered. Add a device through the API to see it here.</p>;
  return <div className="table-scroll"><table className="data-table"><thead><tr><th>DEVICE</th><th>SITE</th><th>TYPE</th><th>HEALTH</th><th>LAST CHECK</th></tr></thead><tbody>{devices.map((device) => <tr key={device.id} onClick={() => onSelect(device)}><td><strong>{device.name}</strong><small>{device.management_address}</small></td><td>{siteNames.get(device.site_id) || "—"}</td><td>{device.device_type.replaceAll("_"," ")}</td><td><HealthPill status={health[device.id]?.status || "unknown"} /></td><td>{health[device.id]?.last_check_at ? new Date(health[device.id].last_check_at!).toLocaleString() : "—"}</td></tr>)}</tbody></table></div>;
}
function SiteList({ sites }: { sites: Site[] }) {
  if (!sites.length) return <p className="empty-copy">No sites registered in this organization yet.</p>;
  return <div className="site-list">{sites.map((site) => <div className="site-row" key={site.id}><div className="site-pin">⌖</div><div className="site-name"><strong>{site.name}</strong><span>{site.code} · {site.address || site.timezone}</span></div><span className="site-health healthy">Registered</span></div>)}</div>;
}
