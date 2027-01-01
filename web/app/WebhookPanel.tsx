"use client";

import { useCallback, useEffect, useState } from "react";
import { WebhookEndpoint, endpoints } from "./lib/api";

type SecretNotice = { endpointID: string; secret: string; warning: string };

export default function WebhookPanel({ organizationID, role }: { organizationID: string; role: string }) {
  const [items, setItems] = useState<WebhookEndpoint[]>([]);
  const [label, setLabel] = useState("");
  const [url, setURL] = useState("");
  const [createdSecret, setCreatedSecret] = useState<SecretNotice | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [busyID, setBusyID] = useState("");
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const isOwner = role === "owner";

  const refresh = useCallback(async () => {
    setError("");
    try {
      const result = await endpoints.webhooks(organizationID);
      setItems(result.endpoints);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Webhook endpoints could not be loaded.");
    } finally {
      setLoading(false);
    }
  }, [organizationID]);

  useEffect(() => { void refresh(); }, [refresh]);

  async function createEndpoint(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSaving(true); setError(""); setMessage(""); setCreatedSecret(null);
    try {
      const result = await endpoints.createWebhook(organizationID, { label: label.trim(), url: url.trim(), events: ["incident.created", "incident.recovered"] });
      setCreatedSecret({ endpointID: result.endpoint.id, secret: result.signing_secret, warning: result.warning });
      setLabel(""); setURL("");
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Webhook endpoint could not be created.");
    } finally { setSaving(false); }
  }

  async function rotateSecret(item: WebhookEndpoint) {
    if (!window.confirm("Rotate this signing secret? The old secret will stop working immediately.")) return;
    setBusyID(item.id); setError(""); setMessage(""); setCreatedSecret(null);
    try {
      const result = await endpoints.rotateWebhook(organizationID, item.id);
      setCreatedSecret({ endpointID: item.id, secret: result.signing_secret, warning: result.warning });
      setMessage("Signing secret rotated. Update the receiving service now.");
    } catch (err) { setError(err instanceof Error ? err.message : "Signing secret could not be rotated."); }
    finally { setBusyID(""); }
  }

  async function revoke(item: WebhookEndpoint) {
    if (!window.confirm("Revoke this endpoint? It will stop receiving events and cannot be re-enabled.")) return;
    setBusyID(item.id); setError(""); setMessage(""); setCreatedSecret(null);
    try {
      await endpoints.revokeWebhook(organizationID, item.id);
      setMessage("Webhook endpoint revoked.");
      await refresh();
    } catch (err) { setError(err instanceof Error ? err.message : "Webhook endpoint could not be revoked."); }
    finally { setBusyID(""); }
  }

  return <section className="data-panel webhook-panel">
    <div className="panel-title"><div><h2>Outbound webhooks</h2><p>Send signed incident events to systems your team controls.</p></div><button className="secondary-button" onClick={() => void refresh()}>Refresh</button></div>
    {!isOwner && <p className="webhook-note">Only organization owners can manage webhook destinations and signing secrets.</p>}
    {error && <p className="notification-error" role="alert">{error}</p>}
    {message && <p className="webhook-success" role="status">{message}</p>}
    {createdSecret && <div className="webhook-secret" role="alert"><strong>Copy this signing secret now</strong><p>{createdSecret.warning}</p><code>{createdSecret.secret}</code><small>Endpoint ID: {createdSecret.endpointID}. The secret is shown only once and is not available again through the API.</small></div>}
    {isOwner && <form className="management-form webhook-create-form" onSubmit={createEndpoint}>
      <label>Endpoint label<input required minLength={1} maxLength={100} value={label} onChange={(event) => setLabel(event.target.value)} placeholder="Production incident receiver" /></label>
      <label>HTTPS destination URL<input required type="url" value={url} onChange={(event) => setURL(event.target.value)} placeholder="https://hooks.example.com/netcore" /></label>
      <p className="form-hint">Only public HTTPS destinations on port 443 are accepted. Both incident-created and incident-recovered events are enabled.</p>
      <div className="form-actions"><button className="primary-button" disabled={saving}>{saving ? "Creating…" : "Create webhook"}</button></div>
    </form>}
    <div className="webhook-list">
      {loading ? <p className="empty-copy">Loading webhook endpoints…</p> : items.length === 0 ? <div className="notification-empty"><strong>No webhook endpoints</strong><span>Create one to deliver incident events to your external systems.</span></div> : items.map((item) => <article className="webhook-row" key={item.id}>
        <div className="webhook-copy"><strong>{item.label}</strong><span>{item.url}</span><small>{item.events.join(" · ")} · Added {new Date(item.created_at).toLocaleDateString()}</small></div>
        <span className={"webhook-state " + (item.enabled ? "enabled" : "disabled")}>{item.enabled ? "Enabled" : "Revoked"}</span>
        {isOwner && item.enabled && <div className="webhook-actions"><button className="secondary-button" disabled={!!busyID} onClick={() => void rotateSecret(item)}>{busyID === item.id ? "Working…" : "Rotate secret"}</button><button className="danger-button" disabled={!!busyID} onClick={() => void revoke(item)}>Revoke</button></div>}
      </article>)}
    </div>
    <p className="webhook-footnote">Webhook delivery is at-least-once. Receiving systems should verify the HMAC signature and timestamp, then deduplicate using the event ID.</p>
  </section>;
}
