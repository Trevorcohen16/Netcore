"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";
import { AlertRule, Incident, IncidentEvent, endpoints } from "./lib/api";

type Props = { organizationID: string; role: string; userID: string };
export default function AlertingPanel({ organizationID, role, userID }: Props) {
  const canManage = ["owner", "admin", "operator"].includes(role);
  const canRespond = ["owner", "admin", "operator", "technician"].includes(role);
  const [rules,setRules]=useState<AlertRule[]>([]);
  const [incidents,setIncidents]=useState<Incident[]>([]);
  const [filter,setFilter]=useState("");
  const [loading,setLoading]=useState(true);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [tab,setTab]=useState<"incidents"|"rules">("incidents");
  const [name,setName]=useState("");
  const [metric,setMetric]=useState<AlertRule["metric"]>("device_unreachable");
  const [threshold,setThreshold]=useState("20");
  const [severity,setSeverity]=useState("major");
  const [showForm,setShowForm]=useState(false);
  const [expanded,setExpanded]=useState("");
  const [timeline,setTimeline]=useState<Record<string,IncidentEvent[]>>({});
  const [comment,setComment]=useState("");

  const load=useCallback(async()=>{
    setLoading(true);
    try {
      const [ruleResult,incidentResult]=await Promise.all([endpoints.alertRules(organizationID),endpoints.incidents(organizationID,filter)]);
      setRules(ruleResult.rules);setIncidents(incidentResult.incidents);setError("");
    } catch(e){setError(e instanceof Error?e.message:"Alerting data could not be loaded.");}
    finally{setLoading(false);}
  },[organizationID,filter]);
  useEffect(()=>{void load();},[load]);

  async function createRule(e:FormEvent<HTMLFormElement>){
    e.preventDefault();setBusy(true);setError("");
    try{
      await endpoints.createAlertRule(organizationID,{name,metric,severity,...(metric==="device_unreachable"?{}:{threshold:Number(threshold)})});
      setName("");setShowForm(false);await load();
    }catch(e){setError(e instanceof Error?e.message:"Alert rule could not be created.");}
    finally{setBusy(false);}
  }
  async function toggleRule(rule:AlertRule){
    setBusy(true);setError("");
    try{await endpoints.updateAlertRule(organizationID,rule,!rule.enabled);await load();}
    catch(e){setError(e instanceof Error?e.message:"Alert rule could not be updated.");}
    finally{setBusy(false);}
  }
  async function action(incident:Incident,kind:"acknowledge"|"investigate"|"resolve"){
    setBusy(true);setError("");
    try{await endpoints.incidentAction(organizationID,incident.id,kind);await load();}
    catch(e){setError(e instanceof Error?e.message:"Incident action failed.");}
    finally{setBusy(false);}
  }
  async function assignToMe(incident:Incident){
    setBusy(true);setError("");
    try{await endpoints.assignIncident(organizationID,incident.id,userID);await load();}
    catch(e){setError(e instanceof Error?e.message:"Incident could not be assigned to you.");}
    finally{setBusy(false);}
  }
  async function toggleTimeline(incident:Incident){
    if(expanded===incident.id){setExpanded("");return;}
    setExpanded(incident.id);
    try{const result=await endpoints.incidentTimeline(organizationID,incident.id);setTimeline(current=>({...current,[incident.id]:result.events}));}
    catch(e){setError(e instanceof Error?e.message:"Incident timeline could not be loaded.");}
  }
  async function addComment(incident:Incident){
    if(!comment.trim())return;
    setBusy(true);setError("");
    try{await endpoints.commentIncident(organizationID,incident.id,comment);setComment("");const result=await endpoints.incidentTimeline(organizationID,incident.id);setTimeline(current=>({...current,[incident.id]:result.events}));}
    catch(e){setError(e instanceof Error?e.message:"Comment could not be saved.");}
    finally{setBusy(false);}
  }

  return <section className="data-panel">
    <div className="panel-title"><div><h2>Alerting & incidents</h2><p>Turn network conditions into actionable operational work.</p></div>{tab==="rules"&&canManage&&<button className="primary-button" onClick={()=>setShowForm(v=>!v)}>Create alert rule</button>}</div>
    <div className="alerting-tabs"><button className={tab==="incidents"?"selected":""} onClick={()=>setTab("incidents")}>Incidents</button><button className={tab==="rules"?"selected":""} onClick={()=>setTab("rules")}>Alert rules ({rules.length})</button></div>
    {error&&<div className="app-alert">{error}<button onClick={()=>setError("")}>Dismiss</button></div>}
    {tab==="rules"&&showForm&&canManage&&<form className="management-form alert-rule-form" onSubmit={createRule}>
      <label>Rule name<input required minLength={2} maxLength={120} value={name} onChange={e=>setName(e.target.value)} placeholder="Core router unavailable"/></label>
      <label>Condition<select value={metric} onChange={e=>setMetric(e.target.value as AlertRule["metric"])}><option value="device_unreachable">Device unreachable (3 consecutive timeouts)</option><option value="packet_loss">Packet loss exceeds threshold</option><option value="latency">Average latency exceeds threshold</option></select></label>
      {metric!=="device_unreachable"&&<label>{metric==="packet_loss"?"Packet loss threshold (%)":"Latency threshold (ms)"}<input type="number" min="0.1" max={metric==="packet_loss"?"100":"600000"} step="0.1" required value={threshold} onChange={e=>setThreshold(e.target.value)}/></label>}
      <label>Severity<select value={severity} onChange={e=>setSeverity(e.target.value)}><option value="info">Info</option><option value="warning">Warning</option><option value="major">Major</option><option value="critical">Critical</option></select></label>
      <div className="form-actions"><button type="button" className="secondary-button" onClick={()=>setShowForm(false)}>Cancel</button><button className="primary-button" disabled={busy}>{busy?"Saving…":"Save rule"}</button></div>
    </form>}
    {tab==="incidents"&&<div className="incident-filter"><label>Filter incidents<select value={filter} onChange={e=>setFilter(e.target.value)}><option value="">All statuses</option><option value="open">Open</option><option value="acknowledged">Acknowledged</option><option value="investigating">Investigating</option><option value="resolved">Resolved</option></select></label></div>}
    {loading?<p className="empty-copy">Loading alerting data…</p>:tab==="rules"?rules.length===0?<p className="empty-copy">No alert rules yet. Create a rule to automatically open incidents when monitoring detects a problem.</p>:<div className="alert-rule-list">{rules.map(rule=><article className="alert-rule-row" key={rule.id}><div><strong>{rule.name}</strong><span>{rule.metric.replaceAll("_"," ")}{rule.threshold!==undefined?" · "+rule.threshold+(rule.metric==="latency"?" ms":"%"):" · 3 consecutive timeouts"}</span><small>{rule.severity} severity</small></div><span className={"rule-state "+(rule.enabled?"enabled":"disabled")}>{rule.enabled?"Enabled":"Paused"}</span>{canManage&&<button className="secondary-button" disabled={busy} onClick={()=>void toggleRule(rule)}>{rule.enabled?"Pause":"Enable"}</button>}</article>)}</div>:incidents.length===0?<p className="empty-copy">No incidents match this filter. When an enabled rule is breached by fresh collector measurements, Netcore will open an incident automatically.</p>:<div className="incident-list">{incidents.map(incident=><article className="incident-card" key={incident.id}><div className="incident-card-main"><span className={"incident-severity "+incident.severity}>{incident.severity}</span><div className="incident-summary"><strong>{incident.title}</strong><p>{incident.description||"Automatically detected network condition."}</p><small>{new Date(incident.opened_at).toLocaleString()} · {incident.status.replaceAll("_"," ")}</small></div></div><div className="incident-card-actions"><button className="text-action" onClick={()=>void toggleTimeline(incident)}>{expanded===incident.id?"Hide timeline":"Timeline"}</button>{canRespond&&incident.status!=="resolved"&&<><button className="secondary-button" disabled={busy||incident.assigned_user_id===userID} onClick={()=>void assignToMe(incident)}>{incident.assigned_user_id===userID?"Assigned to me":"Assign to me"}</button><button className="secondary-button" disabled={busy} onClick={()=>void action(incident,"acknowledge")}>Acknowledge</button><button className="secondary-button" disabled={busy} onClick={()=>void action(incident,"investigate")}>Investigate</button><button className="danger-button" disabled={busy} onClick={()=>void action(incident,"resolve")}>Resolve</button></>}</div>{expanded===incident.id&&<div className="incident-timeline">{(timeline[incident.id]||[]).map(event=><div key={event.id}><i/><span><strong>{event.type.replaceAll("_"," ")}</strong>{event.message&&" — "+event.message}<small>{new Date(event.created_at).toLocaleString()}</small></span></div>)}{canRespond&&<div className="incident-comment"><input value={comment} onChange={e=>setComment(e.target.value)} maxLength={4000} placeholder="Add an incident update…"/><button className="primary-button" disabled={busy||!comment.trim()} onClick={()=>void addComment(incident)}>Add note</button></div>}</div>}</article>)}</div>}
    <p className="collector-footnote">Rules are evaluated when new collector measurements arrive. Unreachable requires three consecutive fresh timeouts; packet loss and latency use a rolling five-minute window. Email and webhook delivery are the next notification milestone.</p>
  </section>;
}
