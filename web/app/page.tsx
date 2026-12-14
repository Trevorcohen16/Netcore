"use client";

import { useState } from "react";

const devices = [
  { name: "Core Router — HQ", type: "Router", site: "Kampala Core", address: "10.10.0.1", status: "Online", latency: "4.8 ms" },
  { name: "Distribution Switch 01", type: "Switch", site: "Kampala Core", address: "10.10.0.12", status: "Online", latency: "1.2 ms" },
  { name: "Nakasero Tower AP", type: "Wireless AP", site: "Nakasero POP", address: "10.20.1.1", status: "Degraded", latency: "86 ms" },
  { name: "Edge Router — East", type: "Router", site: "Ntinda POP", address: "10.30.0.1", status: "Online", latency: "8.1 ms" },
];

const incidents = [
  { level: "critical", title: "Backhaul link unreachable", detail: "Bwaise POP · Backhaul Link — North", time: "4 min ago", state: "Investigating" },
  { level: "warning", title: "High latency detected", detail: "Nakasero POP · Nakasero Tower AP", time: "12 min ago", state: "Acknowledged" },
  { level: "info", title: "Interface utilization above 70%", detail: "Kampala Core · uplink-1", time: "28 min ago", state: "Open" },
];

const nav = [
  { group: "WORKSPACE", items: [["Overview", "▦"], ["Infrastructure", "◫"], ["Sites & Towers", "⌖"], ["Topology", "⌘"]] },
  { group: "OPERATIONS", items: [["Traffic & Capacity", "⌁"], ["Incidents", "⚑"], ["Diagnostics", "⌕"], ["Reports", "▤"]] },
  { group: "MANAGEMENT", items: [["Organizations", "▧"], ["Integrations", "⇄"], ["Settings", "⚙"]] },
];

export default function Home() {
  const [active, setActive] = useState("Overview");
  const [range, setRange] = useState("Last 24 hours");
  const [menuOpen, setMenuOpen] = useState(false);
  return (
    <main className="shell">
      <aside className={`sidebar ${menuOpen ? "sidebar-open" : ""}`}>
        <div className="brand"><div className="brand-mark"><span /></div><div><strong>netcore</strong><small>NETWORK OPERATIONS</small></div></div>
        <div className="workspace-switch"><div className="workspace-avatar">NW</div><div className="workspace-copy"><strong>Northwave Networks</strong><span>ISP workspace</span></div><span className="chevron">⌄</span></div>
        <nav className="nav">{nav.map((section) => <div className="nav-section" key={section.group}><p>{section.group}</p>{section.items.map(([label, icon]) => <button key={label} className={active === label ? "nav-item active" : "nav-item"} onClick={() => { setActive(label); setMenuOpen(false); }}><span className="nav-icon">{icon}</span>{label}{label === "Incidents" && <em>3</em>}</button>)}</div>)}</nav>
        <div className="sidebar-bottom"><div className="collector-card"><div className="collector-head"><span className="pulse-dot" /> Collector status</div><strong>2 of 2 connected</strong><small>All collectors reporting</small></div><div className="profile"><div className="profile-avatar">NA</div><div><strong>Network Admin</strong><span>Administrator</span></div><button aria-label="Profile options">•••</button></div></div>
      </aside>
      <section className="main-area">
        <header className="topbar"><button className="mobile-menu" onClick={() => setMenuOpen(!menuOpen)} aria-label="Toggle menu">☰</button><div className="breadcrumbs">Workspace <span>/</span> <strong>{active}</strong></div><div className="top-actions"><span className="environment"><i /> Demo environment</span><button className="icon-button" aria-label="Notifications">♧<b /></button><button className="help-button">Help & docs ↗</button></div></header>
        <div className="content">
          <div className="page-heading"><div><div className="eyebrow">NETWORK OPERATIONS <span className="live-label"><i /> SAMPLE DATA</span></div><h1>{active === "Overview" ? "Network overview" : active}</h1><p>A clear operational picture of your network infrastructure.</p></div><div className="heading-actions"><select value={range} onChange={(e) => setRange(e.target.value)} aria-label="Time range"><option>Last 24 hours</option><option>Last 7 days</option><option>Last 30 days</option></select><button className="primary-button" onClick={() => setActive("Infrastructure")}>＋ Add device</button></div></div>
          <div className="notice"><span>ⓘ</span><div><strong>Preview workspace</strong><p>Illustrative sample values only — not readings from a connected network. Connect a Netcore collector to display real infrastructure data.</p></div><button onClick={() => setActive("Integrations")}>Explore collectors →</button></div>
          <div className="metric-grid">
            <Metric label="NETWORK AVAILABILITY" value="99.94%" change="↑ 0.08%" note="vs previous period" icon="◉" tone="green" />
            <Metric label="MONITORED DEVICES" value="128" change="124 online" note="2 degraded · 2 offline" icon="▣" tone="blue" />
            <Metric label="ACTIVE INCIDENTS" value="3" change="1 critical" note="2 require attention" icon="⚑" tone="red" />
            <Metric label="AVG. LATENCY" value="18.6 ms" change="↓ 2.4 ms" note="vs previous period" icon="⌁" tone="violet" />
          </div>
          <div className="dashboard-grid">
            <section className="panel traffic-panel"><div className="panel-heading"><div><h2>Network traffic</h2><p>Aggregate interface throughput</p></div><button className="subtle-button">View analytics ↗</button></div><div className="traffic-summary"><div><span className="legend down" /> Download <strong>428.6 Mbps</strong></div><div><span className="legend up" /> Upload <strong>96.2 Mbps</strong></div></div><div className="chart"><div className="y-labels"><span>600</span><span>450</span><span>300</span><span>150</span><span>0</span></div><svg viewBox="0 0 760 220" preserveAspectRatio="none" role="img" aria-label="Illustrative network traffic chart"><defs><linearGradient id="downloadFill" x1="0" x2="0" y1="0" y2="1"><stop offset="0%" stopColor="#3178d4" stopOpacity=".20"/><stop offset="100%" stopColor="#3178d4" stopOpacity="0"/></linearGradient><linearGradient id="uploadFill" x1="0" x2="0" y1="0" y2="1"><stop offset="0%" stopColor="#20a681" stopOpacity=".15"/><stop offset="100%" stopColor="#20a681" stopOpacity="0"/></linearGradient></defs>{[25,65,105,145,185].map(y => <line key={y} x1="0" x2="760" y1={y} y2={y} stroke="#e9eef4" strokeDasharray="4 5" />)}<path d="M0 150 C40 140 55 154 90 130 S150 105 185 119 S245 85 280 101 S340 118 375 82 S430 94 465 72 S530 89 565 56 S630 80 665 52 S720 66 760 34 L760 185 L0 185Z" fill="url(#downloadFill)"/><path d="M0 150 C40 140 55 154 90 130 S150 105 185 119 S245 85 280 101 S340 118 375 82 S430 94 465 72 S530 89 565 56 S630 80 665 52 S720 66 760 34" fill="none" stroke="#3178d4" strokeWidth="2.5"/><path d="M0 176 C45 170 60 178 95 163 S155 151 190 160 S250 145 285 151 S345 163 380 139 S435 150 470 132 S535 145 570 125 S635 138 670 119 S725 128 760 110 L760 185 L0 185Z" fill="url(#uploadFill)"/><path d="M0 176 C45 170 60 178 95 163 S155 151 190 160 S250 145 285 151 S345 163 380 139 S435 150 470 132 S535 145 570 125 S635 138 670 119 S725 128 760 110" fill="none" stroke="#20a681" strokeWidth="2.5"/></svg></div><div className="x-labels"><span>00:00</span><span>04:00</span><span>08:00</span><span>12:00</span><span>16:00</span><span>20:00</span><span>Now</span></div></section>
            <section className="panel site-panel"><div className="panel-heading"><div><h2>Site health</h2><p>Network locations</p></div><button className="more-button">•••</button></div><div className="site-score"><div className="score-ring"><div><strong>94</strong><span>HEALTH</span></div></div><div><strong>Good overall</strong><p>3 of 4 sites operational</p></div></div><div className="site-list"><Site name="Kampala Core" detail="Core network" health="Healthy" percent="100%" /><Site name="Nakasero POP" detail="Wireless access" health="Degraded" percent="82%" /><Site name="Ntinda POP" detail="Distribution" health="Healthy" percent="99%" /><Site name="Bwaise POP" detail="Backhaul" health="Critical" percent="61%" /></div><button className="full-link" onClick={() => setActive("Sites & Towers")}>View all sites →</button></section>
          </div>
          <div className="lower-grid"><section className="panel incidents-panel"><div className="panel-heading"><div><h2>Recent incidents</h2><p>Events that need operator attention</p></div><button className="subtle-button" onClick={() => setActive("Incidents")}>All incidents ↗</button></div><div className="incident-list">{incidents.map((incident) => <div className="incident-row" key={incident.title}><span className={`incident-indicator ${incident.level}`} /><div className="incident-copy"><strong>{incident.title}</strong><span>{incident.detail}</span></div><span className="incident-time">{incident.time}</span><span className={`status-pill ${incident.level}`}>{incident.state}</span></div>)}</div></section>
          <section className="panel devices-panel"><div className="panel-heading"><div><h2>Device status</h2><p>Recently monitored infrastructure</p></div><button className="subtle-button" onClick={() => setActive("Infrastructure")}>Inventory ↗</button></div><div className="table-wrap"><table><thead><tr><th>DEVICE</th><th>SITE</th><th>STATUS</th><th>LATENCY</th></tr></thead><tbody>{devices.map((device) => <tr key={device.name}><td><strong>{device.name}</strong><small>{device.type} · {device.address}</small></td><td>{device.site}</td><td><span className={`device-status ${device.status.toLowerCase()}`}><i />{device.status}</span></td><td>{device.latency}</td></tr>)}</tbody></table></div></section></div>
          <footer className="footer"><span>NETCORE <b>0.1.0-dev</b></span><span>Built for the people who keep networks connected.</span><span>Documentation ↗</span></footer>
        </div>
      </section>
    </main>
  );
}

function Metric({ label, value, change, note, icon, tone }: { label: string; value: string; change: string; note: string; icon: string; tone: string }) {
  return <section className="metric-card"><div className="metric-top"><span>{label}</span><i className={`metric-icon ${tone}`}>{icon}</i></div><div className="metric-value">{value}</div><div className="metric-bottom"><strong className={tone}>{change}</strong><span>{note}</span></div></section>;
}

function Site({ name, detail, health, percent }: { name: string; detail: string; health: string; percent: string }) {
  const state = health.toLowerCase();
  return <div className="site-row"><div className="site-pin">⌖</div><div className="site-name"><strong>{name}</strong><span>{detail}</span></div><span className={`site-health ${state}`}>{health}</span><strong className="site-percent">{percent}</strong></div>;
}
