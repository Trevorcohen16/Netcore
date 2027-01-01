"use client";

import { useCallback, useEffect, useState } from "react";
import { endpoints, NotificationDeliveryHistory } from "./lib/api";

const dateTime = (value: string) => new Date(value).toLocaleString();
const duration = (value?: number) => value == null ? "—" : value < 1000 ? `${value} ms` : `${(value / 1000).toFixed(2)} s`;

export default function NotificationDeliveryPanel({ organizationID }: { organizationID: string }) {
  const [data, setData] = useState<NotificationDeliveryHistory | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");

  const refresh = useCallback(async (quiet = false) => {
    if (quiet) setRefreshing(true); else setLoading(true);
    try {
      setData(await endpoints.notificationDeliveries(organizationID));
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Delivery history could not be loaded.");
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, [organizationID]);

  useEffect(() => { void refresh(); }, [refresh]);

  const summary = data?.summary;
  return <div className="delivery-dashboard">
    <section className="delivery-metrics">
      <DeliveryMetric label="PENDING" value={summary?.pending ?? "—"} detail="Waiting for a worker" />
      <DeliveryMetric label="PROCESSING" value={summary?.processing ?? "—"} detail="Currently leased" />
      <DeliveryMetric label="DELIVERED" value={summary?.delivered ?? "—"} detail="Successfully completed" tone="good" />
      <DeliveryMetric label="FAILED" value={summary?.failed ?? "—"} detail="Requires attention" tone="bad" />
    </section>
    <section className="data-panel delivery-history">
      <div className="panel-title">
        <div><h2>Recent delivery attempts</h2><p>Auditable worker activity with sanitized error details.</p></div>
        <button className="secondary-button" onClick={() => void refresh(true)} disabled={refreshing}>{refreshing ? "Refreshing…" : "↻ Refresh"}</button>
      </div>
      {summary && <p className="delivery-age">Oldest pending event: <strong>{summary.oldest_pending_age_seconds ? `${Math.floor(summary.oldest_pending_age_seconds / 60)}m ${summary.oldest_pending_age_seconds % 60}s` : "None waiting"}</strong></p>}
      {error && <p className="notification-error">{error}</p>}
      {loading ? <div className="loading-panel"><span className="loader" /> Loading delivery history…</div> :
        !data?.attempts.length ? <div className="notification-empty"><strong>No delivery attempts yet</strong><span>Attempts will appear here when the notification worker processes an event.</span></div> :
        <div className="delivery-table-wrap"><table className="delivery-table">
          <thead><tr><th>EVENT</th><th>ATTEMPT</th><th>WORKER</th><th>STATUS</th><th>DURATION</th><th>STARTED</th></tr></thead>
          <tbody>{data.attempts.map((attempt) => <tr key={attempt.id}>
            <td><strong>{attempt.event_type.replaceAll(".", " ")}</strong><small>{attempt.outbox_id.slice(0, 8)}…</small></td>
            <td>#{attempt.attempt_number}</td>
            <td>{attempt.worker_id}</td>
            <td><span className={`delivery-status ${attempt.status}`}>{attempt.status.replaceAll("_", " ")}</span>{attempt.error_code && <small className="delivery-error-code">{attempt.error_code}</small>}</td>
            <td>{duration(attempt.duration_ms)}</td>
            <td>{dateTime(attempt.started_at)}</td>
          </tr>)}</tbody>
        </table></div>}
    </section>
  </div>;
}

function DeliveryMetric({ label, value, detail, tone = "" }: { label: string; value: string | number; detail: string; tone?: string }) {
  return <article className="delivery-metric"><span>{label}</span><strong className={tone}>{value}</strong><small>{detail}</small></article>;
}
