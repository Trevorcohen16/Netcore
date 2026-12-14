# Netcore — Product Requirements

**Primary market hypothesis:** small and mid-sized ISPs/WISPs, followed by MSPs and multi-site IT teams.

## Product thesis

Netcore is a network operations platform that helps operators understand the health and service quality of distributed infrastructure, detect incidents earlier, and coordinate resolution.

It is not initially an ISP billing/CRM replacement, a full SIEM, or a general-purpose network configuration controller. It should integrate with systems that already perform those jobs well.

## Problems and outcomes

| Problem | Operational impact | Netcore response | Success measure |
| --- | --- | --- | --- |
| Outages are discovered through customer complaints | Longer downtime and support load | Active checks, event ingestion, alerts | Detection and acknowledgement time |
| Infrastructure is spread across sites and tools | Slow fault isolation | Site/device inventory and topology | Time to identify affected site/device |
| Congestion is noticed after service degrades | Poor experience and reactive upgrades | Interface utilization and trends | Earlier identification of sustained saturation |
| Troubleshooting is manual and inconsistent | Repeat work and slow resolution | Guided diagnostics and incident history | Median time to resolve |
| MSPs switch between customer environments | Operational overhead and tenant risk | Multi-organization operations | Sites managed per operator; isolation tests |
| SLA evidence is difficult to assemble | Weak reporting and capacity decisions | Retained measurements and reports | Report generation time and data completeness |

## Target users

### ISP / WISP operations teams
- See core, distribution, access, tower, and backhaul health.
- Identify affected sites and likely service impact.
- Monitor interfaces, radio links, and CPE telemetry where supported.
- Produce availability and performance evidence.
- Integrate with RADIUS, billing, ticketing, and provisioning systems.

### MSPs
- Manage multiple customer organizations and sites from one console.
- Scope technician access to assigned customers.
- Keep customer data, credentials, and audit trails isolated.
- Reuse monitoring templates and incident workflows.

### Enterprise / campus IT
- Monitor branches, campuses, servers, switches, firewalls, and Wi-Fi.
- Understand service degradation and recurring failures.
- Produce operational reports.

## Product boundaries

**MVP scope**
- Organization/site/device inventory.
- Availability, latency, packet-loss, and interface metrics.
- SNMPv3 monitoring and site collectors.
- Alert rules, incident workflow, maintenance windows, notifications.
- Tenant-aware access control and audit events.
- Integrations and data export.

**Deferred**
- Billing, invoicing, payment collection, and full CRM.
- Autonomous changes to network equipment.
- Deep packet inspection or content surveillance.
- Replacement for RADIUS, AAA, SIEM, or vendor controllers.
- AI configuration changes without explicit human approval.

## MVP acceptance criteria

1. Create an organization and one or more sites.
2. Register a device with a site and monitoring profile.
3. A collector reports timestamped check results over authenticated transport.
4. Store device identity, check history, and status transitions.
5. Show online, degraded, unreachable, maintenance, and unknown states. Missing telemetry must never mean healthy.
6. Repeated failures update one incident instead of creating alert floods.
7. Operators can acknowledge, assign, annotate, and resolve incidents.
8. Automated tests verify tenant isolation.
9. Self-hosted installation and upgrade steps are documented.
10. Metrics, structured logs, backups, and retention are documented.

## Commercial hypotheses

These are hypotheses, not published prices:
- Open-source core for self-hosting and community adoption.
- Paid hosted control plane or managed deployment.
- Paid onboarding, integrations, and SLA-backed support.
- Advanced MSP/enterprise governance may become commercial offerings after customer value is proven.

Pricing should align with transparent units such as sites, collectors, or monitored infrastructure scale. Do not gate basic monitoring, export, or security controls merely to force upgrades.

## Market research and competitive landscape

Public product pages demonstrate an existing category and willingness to pay, but do not prove demand for Netcore specifically.

- **Domotz** publishes per-site/collector pricing and lists discovery, monitoring, alerts, topology, SNMP, diagnostics, and MSP workflows. Its published MSP/commercial rate is $35 per collector/month, with volume discounts. https://www.domotz.com/pricing.php
- **Splynx** positions itself as an ISP operations suite covering billing, CRM, ticketing, network management, IPAM, maps, APIs, and integrations. Its pricing page shows a $255/month entry example and subscriber-based scaling. https://splynx.com/pricing/
- **Zabbix** is a free open-source monitoring platform with SNMP polling/traps, discovery, alerting, templates, and network metrics. https://www.zabbix.com/network_monitoring
- **MikroTik RouterOS** includes an SNMP agent and documents collection of router and interface data by NMS tools. https://manual.mikrotik.com/docs/diagnostics-monitoring-and-troubleshooting/snmp/
- **Uganda Communications Commission** publishes quarterly market intelligence reports that can inform local sector research. https://www.ucc.co.ug/market-performance-reports/

### Competitive implication

Do not compete by claiming more charts than Zabbix or more billing features than Splynx. A plausible wedge is a simpler operator workflow for smaller ISPs/WISPs and MSPs: site-aware monitoring, clear incident impact, lightweight edge collectors, practical integrations, and a deployable open core.

The biggest product risk is scope. Billing, monitoring, wireless management, IPAM, security, and AI are each substantial products. Keep the MVP narrow.
