// Workflows that keep going (CONCEPTS §2.2): loops, review loops,
// pipelines, schedules, triggers and watches. Their mark on a tree or card
// (WorkflowBadge) and the popover to pause, run now or disable them
// (WorkflowControls; WorkflowMenu is the two together), the badges on a
// tree head from its task's badge keys (TreeBadges), and the card for a
// workflow_limit approval (LimitCard). No emoji: semantic icon names.

import { useState } from "preact/hooks";
import { Paddock, type Approval, type Task, type Workspace, type WorkflowInfo } from "./mygo";
import { workspace, errText, clock, ago, until } from "./lib";
import { Icon } from "./ui";
import { t } from "./i18n";

/** Each kind's icon and name (English; shown through t()). */
export const workflowKinds: Record<string, { icon: string; name: string }> = {
  single: { icon: "people", name: "Single agent" },
  lead_workers: { icon: "people", name: "Lead + workers" },
  versions: { icon: "arrow.triangle.branch", name: "Best of versions" },
  loop: { icon: "loop", name: "Loop until done" },
  review: { icon: "loop", name: "Implement + review loop" },
  pipeline: { icon: "arrow.right", name: "Pipeline" },
  schedule: { icon: "schedule", name: "Scheduled" },
  trigger: { icon: "trigger", name: "Event trigger" },
  watch: { icon: "watch", name: "Watch" },
};

export const triggerSources: [string, string][] = [["push", "Push"], ["pr", "PR opened"], ["ci_failed", "CI failed"], ["file_change", "File change"], ["webhook", "Webhook"]];
export const watchTargets: [string, string][] = [["pr", "PR"], ["ci", "CI run"], ["deploy", "Deploy"]];
const label = (list: [string, string][], v?: string) => t(list.find(([k]) => k === v)?.[1] ?? v ?? "");

/** workflowOf finds the workflow a tree (a task) belongs to: its current
 *  run or one of its past runs. */
export function workflowOf(w: Workspace | undefined, taskId: string): WorkflowInfo | undefined {
  const wid = w?.tasks.find((x) => x.id === taskId)?.workflow;
  return w?.workflows?.find((f) => (wid && f.id === wid) || f.task_id === taskId || f.runs?.some((r) => r.task_id === taskId));
}

const fullTime = (iso?: string) => (iso ? new Date(iso).toLocaleString() : "");

/** The short text after a workflow's icon. */
function shortText(f: WorkflowInfo): string {
  if (f.disabled) return t("Off");
  if (f.paused) return t("Paused");
  switch (f.kind) {
    case "schedule": return f.next_run ? clock(f.next_run) : "";
    case "trigger": return label(triggerSources, f.trigger?.source);
    case "watch": return label(watchTargets, f.watch?.target);
    case "loop": case "review": return f.limits?.max_rounds ? `${f.round ?? 0}/${f.limits.max_rounds}` : String(f.round ?? "");
    default: return "";
  }
}

/** One line saying what the workflow waits for or where it is. */
function metaText(f: WorkflowInfo): string {
  switch (f.kind) {
    case "schedule": return f.next_run && !f.disabled ? t("Next {0} · in {1}", clock(f.next_run), until(f.next_run)) : f.cron ?? "";
    case "trigger": return [label(triggerSources, f.trigger?.source), f.trigger?.filter].filter(Boolean).join(" · ");
    case "watch": return label(watchTargets, f.watch?.target) + " · " + (f.watch?.ref ?? "").replace(/^https?:\/\/(www\.)?/, "");
    case "loop": case "review": return [t("Round {0}", f.round ?? 0) + (f.limits?.max_rounds ? " / " + f.limits.max_rounds : ""), f.cost_usd ? "$" + f.cost_usd.toFixed(2) : ""].filter(Boolean).join(" · ");
    default: return "";
  }
}

function tooltip(f: WorkflowInfo): string {
  const k = workflowKinds[f.kind];
  return [t(k?.name ?? f.kind), f.title, metaText(f), f.cron, f.next_run ? t("Next run: {0}", fullTime(f.next_run)) : "", f.id].filter(Boolean).join("\n");
}

/** WorkflowBadge marks a tree or card that a workflow started: the kind's
 *  icon and a short state (next run, round, event). */
export function WorkflowBadge({ info }: { info: WorkflowInfo }) {
  const k = workflowKinds[info.kind];
  const s = shortText(info);
  return <span class={"wfbadge" + (info.paused || info.disabled ? " off" : "") + (info.status === "waiting" ? " ask" : "")} title={tooltip(info)}>
    <Icon name={info.paused ? "pause" : k?.icon ?? "schedule"} size={11} />{s && <span>{s}</span>}
  </span>;
}

/** WorkflowControls is the popover a badge opens: what it waits for, the
 *  last runs, and pause / run now / disable. The parent positions it
 *  (position: relative around it; align "end" opens it leftwards from the
 *  right edge); onClose closes it. */
export function WorkflowControls({ info, onClose, onOpenTask, align = "start" }: { info: WorkflowInfo; onClose: () => void; onOpenTask?: (taskId: string) => void; align?: "start" | "end" }) {
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState("");
  const [copied, setCopied] = useState(false);
  const k = workflowKinds[info.kind];
  const keepsGoing = !["single", "lead_workers", "versions"].includes(info.kind);
  const act = async (what: string, f: () => Promise<unknown>) => {
    setBusy(what); setErr("");
    try { await f(); await workspace.refresh(); } catch (e) { setErr(errText(e)); } finally { setBusy(""); }
  };
  const runs = (info.runs ?? []).slice(0, 5);
  return <>
    <div class="wfpop-shade" onClick={onClose} />
    <div class={"card wfpop" + (align === "end" ? " end" : "")} onClick={(e) => e.stopPropagation()}>
      <div class="row" style={{ gap: 7 }}>
        <Icon name={k?.icon ?? "schedule"} size={14} />
        <b class="small grow nowrap" title={tooltip(info)}>{info.title}</b>
        {info.paused && <span class="chip">{t("Paused")}</span>}
        {info.disabled && <span class="chip">{t("Off")}</span>}
      </div>
      <div class="faint tiny nowrap" title={info.watch?.ref ?? info.cron ?? ""}>{metaText(info) || t(k?.name ?? info.kind)}</div>
      {info.webhook_url && <div class="row" style={{ gap: 4 }}>
        <code class="mono tiny grow nowrap wfhook" title={info.webhook_url}>{info.webhook_url}</code>
        <button class="btn sm ghost" onClick={() => { navigator.clipboard?.writeText(info.webhook_url!); setCopied(true); setTimeout(() => setCopied(false), 1500); }}>
          <Icon name={copied ? "check" : "link"} size={12} />{copied ? t("Copied") : t("Copy")}</button>
      </div>}
      {runs.length > 0 && <div class="wfruns">
        {runs.map((r) => <div key={r.id} class={"wfrun" + (r.task_id && onOpenTask ? " click" : "")} onClick={() => r.task_id && onOpenTask?.(r.task_id)}
          title={[r.summary, t("Started {0}", fullTime(r.started)), r.ended ? t("Ended {0}", fullTime(r.ended)) : "", r.trigger, r.cost_usd ? "$" + r.cost_usd.toFixed(2) : "", r.id].filter(Boolean).join("\n")}>
          <span class={"status " + r.status}><span class="dot" /></span>
          <span class="tiny faint wfrun-when">{ago(r.started)}</span>
          <span class="tiny grow nowrap">{r.skipped ? t("Skipped") : r.summary || t(r.status === "running" ? "Running" : r.status)}</span>
        </div>)}
      </div>}
      {err && <div class="err-item">{err}</div>}
      {keepsGoing && <div class="row" style={{ gap: 6 }}>
        <button class="btn sm" disabled={!!busy || info.disabled} onClick={() => act("pause", () => Paddock.pauseWorkflow(info.id, !info.paused))}>
          <Icon name={info.paused ? "play" : "pause"} size={12} />{info.paused ? t("Resume") : t("Pause")}</button>
        <button class="btn sm" disabled={!!busy || info.disabled || info.status === "waiting"} onClick={() => act("run", () => Paddock.runWorkflowNow(info.id))}>
          {busy === "run" ? <span class="spin" /> : <Icon name="play" size={12} />}{t("Run now")}</button>
        <span class="grow" />
        <button class={"btn sm ghost" + (info.disabled ? "" : " danger")} disabled={!!busy} onClick={() => act("disable", () => Paddock.disableWorkflow(info.id, !info.disabled))}>
          {info.disabled ? t("Turn on") : t("Turn off")}</button>
      </div>}
    </div>
  </>;
}

/** WorkflowMenu is a badge that opens its controls. */
export function WorkflowMenu({ info, onOpenTask, align }: { info: WorkflowInfo; onOpenTask?: (taskId: string) => void; align?: "start" | "end" }) {
  const [open, setOpen] = useState(false);
  return <span class="wfmenu" onClick={(e) => e.stopPropagation()}>
    <button class="wfbtn" onClick={() => setOpen(!open)}><WorkflowBadge info={info} /></button>
    {open && <WorkflowControls info={info} align={align} onClose={() => setOpen(false)} onOpenTask={onOpenTask && ((id) => { setOpen(false); onOpenTask(id); })} />}
  </span>;
}

/** The badge keys the Hub sends (Task.badges) and their names. */
const badgeName: Record<string, string> = { loop: "Loop", schedule: "Scheduled", trigger: "Event trigger", watch: "Watch" };

/** What a badge's hover says: the next run and the last result. */
function badgeTip(key: string, f?: WorkflowInfo): string {
  const last = f?.runs?.find((r) => r.status !== "running");
  return [
    t(badgeName[key] ?? key) + (f ? " · " + f.title : ""),
    f?.next_run ? t("Next run: {0}", fullTime(f.next_run)) : "",
    f && (f.kind === "loop" || f.kind === "review") && f.round ? metaText(f) : "",
    last ? t("Last: {0}", [t(last.status === "done" ? "Done" : last.status === "error" ? "Error" : last.status), last.summary].filter(Boolean).join(" · ")) : "",
    f?.paused ? t("Paused") : "",
  ].filter(Boolean).join("\n");
}

/** TreeBadges marks a tree head with its workflow's badges (the task's
 *  badge keys: loop, schedule, trigger, watch) as small glass badges; the
 *  hover shows the next run and the last result. Click opens the
 *  controls when the workflow is known. */
export function TreeBadges({ w, task, align, onOpenTask }: { w: Workspace; task: Task; align?: "start" | "end"; onOpenTask?: (taskId: string) => void }) {
  const [open, setOpen] = useState(false);
  const keys = task.badges ?? [];
  if (!keys.length) return null;
  const f = workflowOf(w, task.id);
  return <span class="wfmenu" onClick={(e) => e.stopPropagation()}>
    <button class="wfbtn tb" disabled={!f} onClick={() => setOpen(!open)}>
      {keys.map((k) => <span key={k} class={"wfbadge glass" + (f?.paused ? " off" : "") + (f?.status === "waiting" ? " ask" : "")} title={badgeTip(k, f)}>
        <Icon name={k} size={11} />{k === "schedule" && f?.next_run && !f.paused ? <span>{clock(f.next_run)}</span> : k === "loop" && f?.round ? <span>{shortText(f)}</span> : null}
      </span>)}
    </button>
    {open && f && <WorkflowControls info={f} align={align} onClose={() => setOpen(false)} onOpenTask={onOpenTask && ((id) => { setOpen(false); onOpenTask(id); })} />}
  </span>;
}

/** LimitCard is the approval card for a workflow_limit item: which limit
 *  the run reached, how much is used, and continue / stop. Only a
 *  person's explicit answer counts: batch answers leave these out. */
export function LimitCard({ ap, onAnswered }: { ap: Approval; onAnswered?: () => void }) {
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState("");
  const li = ap.limit;
  const unit = (v: number) => li?.limit === "cost" ? "$" + v.toFixed(2) : li?.limit === "duration" ? Math.round(v / 60) + t(" min") : String(Math.round(v));
  const pct = li && li.max ? Math.min(100, (li.used / li.max) * 100) : 100;
  const answer = async (d: "continue" | "stop") => {
    setBusy(d); setErr("");
    try { await Paddock.answer(ap.id, d); await workspace.refresh(); onAnswered?.(); } catch (e) { setErr(errText(e)); } finally { setBusy(""); }
  };
  return <div class="card wflimit" title={[li?.run_name, li?.run, ap.id].filter(Boolean).join("\n")}>
    <div class="row" style={{ gap: 7 }}>
      <Icon name={li?.kind === "watch" ? "watch" : "loop"} size={14} />
      <b class="small grow">{ap.title || li?.message}</b>
    </div>
    {li && <div class="row" style={{ gap: 8 }}>
      <span class="tiny faint nowrap grow">{li.run_name || ap.agent}</span>
      <span class="tiny nowrap" style={{ fontVariantNumeric: "tabular-nums" }}>{unit(li.used)} / {unit(li.max)}</span>
    </div>}
    {li && <div class="wflimit-bar"><span style={{ width: pct + "%" }} /></div>}
    {err && <div class="err-item">{err}</div>}
    <div class="row" style={{ gap: 6 }}>
      <span class="grow" />
      <button class="btn sm" disabled={!!busy} onClick={() => answer("stop")}>{busy === "stop" ? <span class="spin" /> : <Icon name="stop" size={12} />}{t("Stop")}</button>
      <button class="btn sm primary" disabled={!!busy} onClick={() => answer("continue")}>{busy === "continue" ? <span class="spin" /> : <Icon name="play" size={12} />}{t("Continue")}</button>
    </div>
  </div>;
}
