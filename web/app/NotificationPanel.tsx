"use client";

import { useCallback, useEffect, useState } from "react";
import { InboxNotification, NotificationPreferences, endpoints } from "./lib/api";

export default function NotificationPanel({ organizationID }: { organizationID: string }) {
  const [items, setItems] = useState<InboxNotification[]>([]);
  const [unread, setUnread] = useState(0);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [preferences, setPreferences] = useState<NotificationPreferences>({ in_app_enabled: true, email_enabled: false, minimum_severity: "info" });
  const [savingPreferences, setSavingPreferences] = useState(false);

  const refresh = useCallback(async () => {
    try {
      const result = await endpoints.notifications(organizationID);
      setItems(result.notifications);
      setUnread(result.unread_count);
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Notifications could not be loaded.");
    } finally {
      setLoading(false);
    }
  }, [organizationID]);

  useEffect(() => {
    setLoading(true);
    void refresh();
    const timer = window.setInterval(() => void refresh(), 30000);
    return () => window.clearInterval(timer);
  }, [refresh]);

  async function savePreferences(next: NotificationPreferences) {
    setPreferences(next);
    setSavingPreferences(true);
    try {
      const saved = await endpoints.updateNotificationPreferences(organizationID, next);
      setPreferences(saved);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Preferences could not be saved.");
      void refresh();
    } finally { setSavingPreferences(false); }
  }

  async function markRead(id: string) {
    setBusy(id);
    try {
      await endpoints.markNotificationRead(organizationID, id);
      setItems((current) => current.map((item) => item.id === id ? { ...item, read_at: item.read_at || new Date().toISOString() } : item));
      setUnread((count) => Math.max(0, count - 1));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Notification could not be updated.");
    } finally {
      setBusy("");
    }
  }

  async function markAllRead() {
    setBusy("all");
    try {
      await endpoints.markAllNotificationsRead(organizationID);
      const now = new Date().toISOString();
      setItems((current) => current.map((item) => ({ ...item, read_at: item.read_at || now })));
      setUnread(0);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Notifications could not be updated.");
    } finally {
      setBusy("");
    }
  }

  return <section className="data-panel notification-panel">
    <div className="panel-title"><div><h2>Your notifications</h2><p>{unread} unread · Updates automatically every 30 seconds</p></div><div className="notification-actions"><button className="secondary-button" onClick={() => void refresh()}>Refresh</button><button className="secondary-button" disabled={!unread || !!busy} onClick={() => void markAllRead()}>{busy === "all" ? "Updating…" : "Mark all read"}</button></div></div>
    <div className="notification-preferences">
      <label><input type="checkbox" checked={preferences.in_app_enabled} disabled={savingPreferences} onChange={(event) => void savePreferences({ ...preferences, in_app_enabled: event.target.checked })} /> In-app notifications</label>
      <label><input type="checkbox" checked={preferences.email_enabled} disabled={savingPreferences} onChange={(event) => void savePreferences({ ...preferences, email_enabled: event.target.checked })} /> Email incident alerts</label>
      <label>Minimum severity <select value={preferences.minimum_severity} disabled={savingPreferences} onChange={(event) => void savePreferences({ ...preferences, minimum_severity: event.target.value as NotificationPreferences["minimum_severity"] })}><option value="info">Info and above</option><option value="warning">Warning and above</option><option value="major">Major and above</option><option value="critical">Critical only</option></select></label>
      {savingPreferences && <span>Saving…</span>}
    </div>
    {error && <p className="notification-error" role="alert">{error}</p>}
    {loading ? <p className="empty-copy">Loading notifications…</p> : items.length === 0 ? <div className="notification-empty"><strong>You’re all caught up</strong><span>Incident alerts and recovery updates will appear here.</span></div> :
      <div className="notification-list">{items.map((item) => {
        const title = item.payload?.title || (item.event_type === "incident.recovered" ? "Incident recovered" : "New incident");
        const severity = item.payload?.severity || "info";
        return <article className={"notification-row" + (item.read_at ? " is-read" : " is-unread")} key={item.id}>
          <span className={"notification-dot " + severity} />
          <div className="notification-copy"><strong>{title}</strong><span>{item.event_type === "incident.recovered" ? "An incident has recovered." : "A network incident was created."}</span><small>{new Date(item.created_at).toLocaleString()} · {severity}</small></div>
          {!item.read_at && <button className="text-action" disabled={busy === item.id} onClick={() => void markRead(item.id)}>{busy === item.id ? "Saving…" : "Mark read"}</button>}
          {item.read_at && <span className="notification-read-label">Read</span>}
        </article>;
      })}</div>}
  </section>;
}
