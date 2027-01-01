"use client";

import { useCallback, useEffect, useState } from "react";
import { Collector, Device, Site, endpoints } from "./lib/api";

type Props = { organizationID: string; role: string; devices: Device[]; sites: Site[] };
type OneTimeSecret = { title: string; value: string; expiresAt?: string; note: string };

export default function CollectorPanel({ organizationID, role, devices, sites }: Props) {
  const canManage = role === "owner" || role === "admin";
  const [collectors, setCollectors] = useState<Collector[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [name, setName] = useState("");
  const [siteID, setSiteID] = useState("");
  const [deviceIDs, setDeviceIDs] = useState<string[]>([]);
  const [showForm, setShowForm] = useState(false);
  const [secret, setSecret] = useState<OneTimeSecret | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const result = await endpoints.collectors(organizationID);
      setCollectors(result.collectors);
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Collectors could not be loaded.");
    } finally { setLoading(false); }
  }, [organizationID]);

  useEffect(() => { void load(); }, [load]);

  const eligibleDevices = devices.filter((device) => device.monitoring_enabled && (!siteID || device.site_id === siteID));
  function toggleDevice(id: string) {
    setDeviceIDs((current) => current.includes(id) ? current.filter((item) => item !== id) : [...current, id]);
  }

  async function create(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true); setError(""); setSecret(null);
    try {
      const result = await endpoints.createCollector(organizationID, { name, site_id: siteID, device_ids: deviceIDs });
      setSecret({ title: "Enrollment token — shown once", value: result.enrollment_token, expiresAt: result.expires_at, note: result.warning });
      setName(""); setSiteID(""); setDeviceIDs([]); setShowForm(false);
      await load();
    } catch (err) { setError(err instanceof Error ? err.message : "Collector could not be created."); }
    finally { setBusy(false); }
  }

  async function rotate(collector: Collector) {
    if (!window.confirm("Rotate this collector credential? Its current credential will stop working immediately.")) return;
    setBusy(true); setError(""); setSecret(null);
    try {
      const result = await endpoints.rotateCollector(organizationID, collector.id);
      setSecret({ title: "New collector credential — shown once", value: result.credential, note: result.message });
      await load();
    } catch (err) { setError(err instanceof Error ? err.message : "Credential rotation failed."); }
    finally { setBusy(false); }
  }

  async function revoke(collector: Collector) {
    if (!window.confirm("Revoke this collector? It will no longer authenticate or send monitoring data.")) return;
    setBusy(true); setError(""); setSecret(null);
    try { await endpoints.revokeCollector(organizationID, collector.id); await load(); }
    catch (err) { setError(err instanceof Error ? err.message : "Collector revocation failed."); }
    finally { setBusy(false); }
  }

  return <section className="data-panel">
    <div className="panel-title"><div><h2>Collectors</h2><p>Manage the agents authorized to monitor assigned devices.</p></div>{canManage && <button className="primary-button" onClick={() => { setShowForm(!showForm); setSecret(null); }}>Register collector</button>}</div>
    {error && <div className="app-alert">{error}<button onClick={() => setError("")}>Dismiss</button></div>}
    {secret && <div className="secret-panel"><div><strong>{secret.title}</strong><p>{secret.note}</p>{secret.expiresAt && <small>Expires: {new Date(secret.expiresAt).toLocaleString()}</small>}</div><code>{secret.value}</code><button className="secondary-button" onClick={() => void navigator.clipboard.writeText(secret.value)}>Copy secret</button><button className="text-action" onClick={() => setSecret(null)}>Close</button></div>}
    {showForm && canManage && <form className="management-form collector-form" onSubmit={create}>
      <label>Collector name<input required minLength={2} maxLength={120} value={name} onChange={(event) => setName(event.target.value)} placeholder="Kampala POP collector" /></label>
      <label>Limit to site (optional)<select value={siteID} onChange={(event) => { setSiteID(event.target.value); setDeviceIDs([]); }}><option value="">Any site</option>{sites.map((site) => <option key={site.id} value={site.id}>{site.name}</option>)}</select></label>
      <div className="assignment-picker"><strong>Assign monitored devices</strong><p>Select only devices this collector is allowed to probe.</p>{eligibleDevices.length ? eligibleDevices.map((device) => <label className="assignment-option" key={device.id}><input type="checkbox" checked={deviceIDs.includes(device.id)} onChange={() => toggleDevice(device.id)} /><span>{device.name}</span><small>{device.management_address}</small></label>) : <p className="empty-copy">No monitoring-enabled devices available for this site.</p>}</div>
      <div className="form-actions"><button type="button" className="secondary-button" onClick={() => setShowForm(false)}>Cancel</button><button className="primary-button" disabled={busy || !name.trim() || deviceIDs.length === 0}>{busy ? "Registering…" : "Create collector"}</button></div>
    </form>}
    {loading ? <p className="empty-copy">Loading collectors…</p> : collectors.length === 0 ? <p className="empty-copy">No collectors registered. Create one and install the Netcore Collector Agent on a trusted host.</p> : <div className="collector-list">{collectors.map((collector) => <article className="collector-row" key={collector.id}><div className="collector-status"><span className={"collector-dot " + collector.status} /></div><div className="collector-info"><strong>{collector.name}</strong><span>{collector.site_id ? sites.find((site) => site.id === collector.site_id)?.name || "Assigned site" : "Organization-wide assignment"}</span><small>{collector.agent_version ? "Agent " + collector.agent_version : "Agent not yet reporting"} · {collector.last_seen_at ? "Last heartbeat " + new Date(collector.last_seen_at).toLocaleString() : "No heartbeat received"}</small></div><span className={"collector-badge " + collector.status}>{collector.status}</span>{canManage && <div className="collector-actions">{collector.status === "active" && <button className="secondary-button" disabled={busy} onClick={() => void rotate(collector)}>Rotate credential</button>}{collector.status !== "revoked" && <button className="danger-button" disabled={busy} onClick={() => void revoke(collector)}>Revoke</button>}</div>}</article>)}</div>}
    <p className="collector-footnote">Enrollment tokens expire after 15 minutes and are shown once. Rotating a credential immediately invalidates the previous one. Revocation is permanent for that collector identity.</p>
  </section>;
}
