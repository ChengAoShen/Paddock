// Start agents in a project (CONCEPTS §1, §2.2): the user sees projects,
// each a forest of agent trees. Starting here plants one tree, or sets up
// a workflow that grows them: pick the project, a workflow (the tree's
// shape), its rules, its agents, then the prompt. Tasks and teams stay the
// backend's notion: one tree is one task.

import { useEffect, useState } from "preact/hooks";
import type { ComponentChildren } from "preact";
import { Paddock, type Member, type Workspace, type WorkflowSpec, type WorkflowInfo } from "../mygo";
import { useWorkspace, useRoute, navigate, back, nativeChrome, isPhone, errText, fileToImage, workspace } from "../lib";
import { Logo, Icon, Seg, Mark, ModelPicker, agentModes, agentEfforts, vendorColor } from "../ui";
import { Loading } from "./board";
import { t as tr, language } from "../i18n";
import { nextRuns, planCron, parseCron, defaultPlan, type CronPlan } from "../cron";
import { triggerSources, watchTargets } from "../workflows";
import { Dropdown } from "../dropdown";

/** A workflow kind, by the page's ids. The team kinds are the client's
 *  template names (the backend maps them to single / lead_workers /
 *  versions); the others are client.Workflow* kinds. */
type Kind = "solo" | "lead-workers" | "variants" | "loop" | "review" | "pipeline" | "schedule" | "trigger" | "watch";
type Team = "solo" | "lead-workers" | "variants";
const isTeam = (k: Kind): k is Team => k === "solo" || k === "lead-workers" || k === "variants";
const backendKind: Record<Kind, string> = { solo: "single", "lead-workers": "lead_workers", variants: "versions", loop: "loop", review: "review", pipeline: "pipeline", schedule: "schedule", trigger: "trigger", watch: "watch" };

interface Stage { name: string; members: Member[] }
interface Workflow { id: string; kind: Kind; name: string; desc: string; preset?: Preset }

/** A saved custom workflow (localStorage: the backend keeps no presets). */
interface Preset { id: string; name: string; shape: Kind; members: Member[]; stages?: Stage[] }

// name and desc are English; shown through tr(). desc is the card's tooltip.
const builtins: Workflow[] = [
  { id: "solo", kind: "solo", name: "Single agent", desc: "One agent; the sub-agents it starts hang under it." },
  { id: "lead-workers", kind: "lead-workers", name: "Lead + workers", desc: "The lead delegates to worker agents of any vendor." },
  { id: "variants", kind: "variants", name: "Best of versions", desc: "Several agents or models each make a version; the lead compares and picks or merges." },
  { id: "loop", kind: "loop", name: "Loop until done", desc: "The same goal round after round until the stop condition holds." },
  { id: "review", kind: "review", name: "Implement + review loop", desc: "One agent writes, another reviews; it goes back and forth until it passes." },
  { id: "pipeline", kind: "pipeline", name: "Pipeline", desc: "Stages in order, each with its own agents, handing over automatically." },
  { id: "schedule", kind: "schedule", name: "Scheduled", desc: "Starts a workflow on a schedule; every run grows a new tree." },
  { id: "trigger", kind: "trigger", name: "Event trigger", desc: "Starts a workflow on a push, a PR, a CI failure, a file change or a webhook." },
  { id: "watch", kind: "watch", name: "Watch", desc: "A long-lived agent watches a PR, CI run or deploy and acts on each change." },
];

const presetKey = "paddock.workflows";
function loadPresets(): Preset[] {
  try { const v = JSON.parse(localStorage.getItem(presetKey) ?? "[]"); return Array.isArray(v) ? v : []; } catch { return []; }
}
function storePresets(list: Preset[]) { localStorage.setItem(presetKey, JSON.stringify(list)); }

const preferred = ["claude", "codex", "antigravity", "opencode", "kimi"];

/** A member as the program's defaults have it (Agent programs page). */
function fromDefaults(w: Workspace, role: string, program: string): Member {
  const d = w.defaults?.[program] ?? {};
  const p = w.programs.find((x) => x.id === program);
  return { role, program, model: d.model ?? p?.model ?? "", device: d.device || p?.device || "", mode: d.mode, effort: d.effort, direct: d.direct };
}

function picker(w: Workspace) {
  const progs = w.programs.filter((p) => p.installed);
  return (i: number) => progs.find((p) => p.id === preferred[i])?.id ?? progs[i % Math.max(1, progs.length)]?.id ?? "";
}

function teamFor(w: Workspace, kind: Team): Member[] {
  const pick = picker(w);
  const lead = fromDefaults(w, "lead", pick(0));
  if (kind === "solo") return [lead];
  if (kind === "lead-workers") return [lead, fromDefaults(w, "worker", pick(1)), fromDefaults(w, "worker", pick(2))];
  return [lead, ...[0, 1, 2].map((i) => fromDefaults(w, "worker", pick(i)))];
}

function membersFor(w: Workspace, wf: Workflow, starts: Team): Member[] {
  const progs = w.programs.filter((p) => p.installed);
  if (wf.preset) return wf.preset.members.map((m, i) => progs.some((p) => p.id === m.program) ? { ...m } : fromDefaults(w, i ? m.role : "lead", progs[0]?.id ?? ""));
  const pick = picker(w);
  switch (wf.kind) {
    case "loop": case "watch": return [fromDefaults(w, "lead", pick(0))];
    case "review": return [fromDefaults(w, "lead", pick(1)), fromDefaults(w, "reviewer", pick(0))];
    case "pipeline": return [];
    case "schedule": case "trigger": return teamFor(w, starts);
    default: return teamFor(w, wf.kind);
  }
}

function stagesFor(w: Workspace, wf: Workflow): Stage[] {
  if (wf.preset?.stages) return wf.preset.stages.map((s) => ({ name: s.name, members: s.members.map((m) => ({ ...m })) }));
  const pick = picker(w);
  return [["Plan", 0], ["Build", 1], ["Test", 0], ["Review", 2]].map(([name, i]) => ({ name: tr(name as string), members: [fromDefaults(w, "worker", pick(i as number))] }));
}

// ── Tree shapes ────────────────────────────────────────────

interface Pt { x: number; y: number }
/** Where a team's nodes sit in a box W wide: the root, its children, and
 *  for versions the merged result under them. */
function geom(shape: Team, n: number, W: number, rowH: number, pad: number) {
  const root = { x: W / 2, y: pad };
  const kidsY = pad + rowH;
  const count = shape === "solo" ? 2 : Math.max(n, 1);
  const span = Math.min(W - 2 * pad, count * rowH * 1.25);
  const kids: Pt[] = Array.from({ length: count }, (_, i) => ({ x: count === 1 ? W / 2 : W / 2 - span / 2 + (span * i) / (count - 1), y: kidsY }));
  const merge = shape === "variants" ? { x: W / 2, y: kidsY + rowH * 0.85 } : undefined;
  return { root, kids, merge, H: (merge ? merge.y : kidsY) + pad };
}

const edge = (a: Pt, b: Pt) => `M${a.x} ${a.y} C${a.x} ${(a.y + b.y) / 2} ${b.x} ${(a.y + b.y) / 2} ${b.x} ${b.y}`;

/** A small team tree at (ox, oy), scale s, for the mini diagrams. */
function MiniTeam({ shape, n, colors = [], ox = 0, oy = 0, W = 132, rowH = 26 }: { shape: Team; n: number; colors?: string[]; ox?: number; oy?: number; W?: number; rowH?: number }) {
  const g = geom(shape, Math.min(n, 5), W, rowH, 8);
  const ghost = shape === "solo";
  return <g transform={`translate(${ox} ${oy})`}>
    {g.kids.map((k, i) => <path key={"e" + i} d={edge(g.root, k)} class={ghost ? "ghost" : ""} />)}
    {g.merge && g.kids.map((k, i) => <path key={"m" + i} d={edge(k, g.merge!)} class="ghost" />)}
    {g.kids.map((k, i) => <circle key={i} cx={k.x} cy={k.y} r={ghost ? 3.5 : 5} class={ghost ? "ghost" : "kid"} style={!ghost && colors[i + 1] ? { fill: colors[i + 1], stroke: colors[i + 1] } : undefined} />)}
    {g.merge && <rect x={g.merge.x - 4.5} y={g.merge.y - 4.5} width={9} height={9} rx={2} transform={`rotate(45 ${g.merge.x} ${g.merge.y})`} class="merge" />}
    <circle cx={g.root.x} cy={g.root.y} r={6.5} class="root" style={colors[0] ? { fill: colors[0], stroke: colors[0] } : undefined} />
  </g>;
}

/** A row of nodes joined left to right (loops, review loops, pipelines). */
function MiniChain({ n, y, alt, boxes, ghostLast }: { n: number; y: number; alt?: boolean; boxes?: boolean; ghostLast?: boolean }) {
  const xs = Array.from({ length: n }, (_, i) => 16 + (100 * i) / (n - 1));
  return <g>
    {xs.slice(1).map((x, i) => <path key={"e" + i} d={`M${xs[i] + 7} ${y} L${x - 8} ${y}`} class={ghostLast && i === n - 2 ? "ghost" : ""} />)}
    {xs.map((x, i) => boxes
      ? <rect key={i} x={x - 8} y={y - 6} width={16} height={12} rx={3} class={i === 0 ? "root" : "kid"} />
      : <circle key={i} cx={x} cy={y} r={i === 0 ? 6.5 : 5} class={ghostLast && i === n - 1 ? "ghost" : alt && i % 2 ? "alt" : i === 0 ? "root" : "kid"} />)}
  </g>;
}

/** The small diagram on a workflow card. */
function MiniTree({ kind, colors }: { kind: Kind; colors: string[] }) {
  let body, H = 56;
  switch (kind) {
    case "loop":
      body = <><MiniChain n={4} y={30} ghostLast /><path d="M112 22 C112 6 16 6 16 22" class="ghost" /></>;
      break;
    case "review":
      body = <><MiniChain n={4} y={30} alt /><path d="M16 22 C16 10 49 10 49 22" class="ghost" /></>;
      break;
    case "pipeline":
      body = <MiniChain n={4} y={28} boxes />;
      break;
    case "schedule":
      body = <><path d="M6 50 L126 50" class="ghost" />{[22, 66, 110].map((x, i) => <g key={i}>
        <path d={`M${x} 50 L${x} 40`} /><circle cx={x} cy={14} r={5} class={i === 2 ? "ghost" : "root"} />
        <path d={`M${x} 19 L${x - 9} 33 M${x} 19 L${x + 9} 33`} class={i === 2 ? "ghost" : ""} />
        <circle cx={x - 9} cy={35} r={3} class={i === 2 ? "ghost" : "kid"} /><circle cx={x + 9} cy={35} r={3} class={i === 2 ? "ghost" : "kid"} /></g>)}</>;
      break;
    case "trigger":
      body = <><path d="M22 18 L15 30 L22 30 L17 42" class="bolt" /><path d="M32 30 L48 30" class="ghost" /><MiniTeam shape="lead-workers" n={2} W={80} ox={44} oy={6} rowH={30} /></>;
      break;
    case "watch":
      body = <><circle cx={66} cy={14} r={9} class="ring" /><circle cx={66} cy={14} r={5} class="root" />
        {[34, 66, 98].map((x, i) => <g key={i}><path d={edge({ x: 66, y: 23 }, { x, y: 42 })} class="ghost" /><circle cx={x} cy={44} r={4} class={i === 2 ? "ghost" : "kid"} /></g>)}</>;
      break;
    default: {
      const shape = kind as Team;
      const n = shape === "solo" ? 2 : colors.length ? Math.max(colors.length - 1, 1) : 3;
      H = geom(shape, Math.min(n, 5), 132, 26, 8).H;
      body = <MiniTeam shape={shape} n={n} colors={colors} />;
    }
  }
  return <svg class="nt-mini" viewBox={`0 0 132 ${H}`} width={132} height={H} aria-hidden="true">{body}</svg>;
}

/** The team the current choices will plant, with each agent's mark. */
function TeamPreview({ w, shape, members }: { w: Workspace; shape: Team; members: Member[] }) {
  const W = 290;
  const kidsN = shape === "solo" ? 2 : Math.max(members.length - 1, 1);
  const g = geom(shape, kidsN, W, 76, 22);
  const below = (p: Pt) => ({ x: p.x, y: p.y + 26 }), above = (p: Pt, d = 16) => ({ x: p.x, y: p.y - d });
  const label = (m: Member, i: number) => shape === "variants" && i > 0 ? tr("Version {0}", i) : tr(m.role || "worker");
  const ghost = shape === "solo";
  return <div class="nt-tree" style={{ width: W, height: g.H + 14 }} title={ghost ? tr("Sub-agents it starts hang under it") : undefined}>
    <svg width={W} height={g.H} viewBox={`0 0 ${W} ${g.H}`} aria-hidden="true">
      {(ghost || members.length > 1) && g.kids.map((k, i) => <path key={"e" + i} d={edge(below(g.root), above(k, ghost ? 10 : 16))} class={ghost ? "ghost" : ""} />)}
      {g.merge && members.length > 1 && g.kids.map((k, i) => <path key={"m" + i} d={edge(below(k), above(g.merge!, 8))} class="ghost" />)}
    </svg>
    {members[0] && <Node w={w} at={g.root} m={members[0]} label={label(members[0], 0)} big />}
    {ghost ? g.kids.map((k, i) => <div key={i} class="nt-node" style={{ left: k.x, top: k.y }}><span class="nt-ghost" /></div>)
      : members.slice(1).map((m, i) => g.kids[i] && <Node w={w} key={i} at={g.kids[i]} m={m} label={label(m, i + 1)} />)}
    {g.merge && members.length > 1 && <div class="nt-node" style={{ left: g.merge.x, top: g.merge.y }}>
      <span class="nt-merge"><Icon name="check" size={11} /></span><span class="tiny faint nowrap">{tr("Best version")}</span></div>}
  </div>;
}

function Node({ w, at, m, label, big }: { w: Workspace; at: Pt; m: Member; label: string; big?: boolean }) {
  const p = w.programs.find((x) => x.id === m.program);
  return <div class="nt-node" style={{ left: at.x, top: at.y }}>
    <Mark icon={p?.icon} name={p?.name} size={big ? 30 : 24} />
    <span class="tiny nowrap" style={{ fontWeight: big ? 600 : 500 }}>{label}</span>
  </div>;
}

/** A left-to-right chain of agents: a loop's rounds, a review loop's turns,
 *  a pipeline's stages. */
function ChainPreview({ w, nodes, loopBack, more }: { w: Workspace; nodes: { m?: Member; label: string; ghost?: boolean }[]; loopBack?: string; more?: string }) {
  return <div class="nt-chain">
    {nodes.map((n, i) => <div key={i} class="row" style={{ gap: 0 }}>
      {i > 0 && <span class={"nt-arrow" + (n.ghost ? " ghost" : "")}><Icon name="arrow.right" size={11} /></span>}
      <div class={"nt-cnode" + (n.ghost ? " ghost" : "")}>
        {n.m ? <Mark icon={w.programs.find((x) => x.id === n.m!.program)?.icon} name={n.m.program} size={24} /> : <span class="nt-ghost" style={{ margin: 3 }} />}
        <span class="tiny nowrap">{n.label}</span>
      </div>
    </div>)}
    {(loopBack || more) && <div class="nt-loopback tiny faint">{loopBack && <Icon name="loop" size={11} />}{loopBack ?? more}</div>}
  </div>;
}

// ── Member rows ────────────────────────────────────────────

function MemberRow({ w, m, role, onChange, onRemove }: { w: Workspace; m: Member; role: ComponentChildren; onChange: (patch: Partial<Member>) => void; onRemove?: () => void }) {
  const p = w.programs.find((x) => x.id === m.program);
  const progs = w.programs.filter((x) => x.installed);
  const devices = w.devices.filter((d) => d.kind !== "phone");
  return <div class="member">
    {role}
    <div class="row"><Logo icon={p?.icon} name={p?.name} size={16} />
      <Dropdown class="nt-dd" value={m.program} title={tr("Agent program")} onChange={(v) => onChange({ ...fromDefaults(w, m.role, v as string), role: m.role })}
        options={progs.map((x) => ({ value: x.id, label: x.name, icon: <Logo icon={x.icon} name={x.name} size={14} /> }))} /></div>
    <ModelPicker value={m.model} models={w.models ?? []} onChange={(v) => onChange({ model: v })} width={200} />
    {onRemove ? <button class="btn sm ghost" title={tr("Remove")} onClick={onRemove}><Icon name="xmark" size={12} /></button> : <span />}
    <span />
    <div class="row gap4" style={{ gridColumn: "2 / 4" }}>
      {agentModes[m.program] && <Dropdown class="nt-dd" value={m.mode ?? ""} title={tr("Mode")} placeholder={tr("Default mode")} onChange={(v) => onChange({ mode: v as string })}
        options={[{ value: "", label: tr("Default mode") }, ...agentModes[m.program].map(([v, l]) => ({ value: v, label: tr(l) }))]} />}
      {agentEfforts[m.program] && <Dropdown class="nt-dd effort" value={m.effort ?? ""} title={tr("Reasoning effort")} placeholder={tr("Effort")} onChange={(v) => onChange({ effort: v as string })}
        options={[{ value: "", label: tr("Effort") }, ...agentEfforts[m.program].map((v) => ({ value: v, label: tr(v) }))]} />}
      <Dropdown class="nt-dd" value={m.device} title={tr("Device")} placeholder={tr("Device")} onChange={(v) => onChange({ device: v as string })}
        options={devices.map((d) => ({ value: d.name, label: d.name, hint: d.online ? undefined : tr("offline") }))} />
    </div>
  </div>;
}

/** A run's time, short: "周一 03:00" / "Mon 03:00", with the date if asked. */
const when = (d: Date, date: boolean) => d.toLocaleString(language() === "zh" ? "zh-CN" : [], { weekday: "short", ...(date ? { month: "numeric", day: "numeric" } : {}), hour: "2-digit", minute: "2-digit", hourCycle: "h23" });

/** The machine's time zone and the zones a schedule can use. */
const localZone = Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
const zones = (): string[] => {
  const all: string[] = (Intl as unknown as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.("timeZone") ?? [];
  return all.includes(localZone) ? all : [localZone, ...all];
};

const numIn = (v: number | undefined, set: (n: number | undefined) => void, w = 72, step = 1) =>
  <input class="input" type="number" min={0} step={step} style={{ width: w }} value={v ?? ""} placeholder="—"
    onInput={(e) => { const s = (e.target as HTMLInputElement).value; set(s === "" ? undefined : Math.max(0, Number(s))); }} />;

// ── The page ───────────────────────────────────────────────

export function NewTaskPage() {
  const w = useWorkspace();
  const route = useRoute();
  const wantProject = route.query.get("project") ?? "";
  const [title, setTitle] = useState("");
  const [prompt, setPrompt] = useState("");
  const [images, setImages] = useState<{ data: string; mime: string; url: string }[]>([]);
  const [project, setProject] = useState(""); // a project id, or "new"
  const [newPath, setNewPath] = useState("");
  const [branch, setBranch] = useState("");
  const [presets, setPresets] = useState<Preset[]>(loadPresets);
  const [wfId, setWfId] = useState("solo");
  const [members, setMembers] = useState<Member[]>([]);
  const [stages, setStages] = useState<Stage[]>([]);
  const [perm, setPerm] = useState<"ask" | "auto-edit" | "full-auto">("auto-edit");
  // Workflow rules.
  const [until, setUntil] = useState<"tests" | "command" | "judge">("tests");
  const [command, setCommand] = useState("");
  const [maxRounds, setMaxRounds] = useState<number | undefined>(5);
  const [maxMinutes, setMaxMinutes] = useState<number | undefined>(60);
  const [maxCost, setMaxCost] = useState<number | undefined>(5);
  const [starts, setStarts] = useState<Team>("solo");
  const [plan, setPlan] = useState<CronPlan>(defaultPlan);
  const [missed, setMissed] = useState<"skip" | "once" | "all">("skip");
  const [tz, setTz] = useState(localZone);
  const [source, setSource] = useState("ci_failed");
  const [filter, setFilter] = useState("");
  const [target, setTarget] = useState("pr");
  const [ref, setRef] = useState("");
  const [saving, setSaving] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [created, setCreated] = useState<WorkflowInfo | null>(null);

  const workflows: Workflow[] = [...builtins, ...presets.map((p) => ({ id: "preset:" + p.id, kind: p.shape, name: p.name, desc: "", preset: p }))];
  const wf = workflows.find((x) => x.id === wfId) ?? builtins[0];

  useEffect(() => { if (w && !members.length) setMembers(membersFor(w, wf, starts)); }, [!!w]);
  useEffect(() => {
    if (!w) return;
    if (wantProject && w.projects.some((p) => p.id === wantProject)) setProject(wantProject);
    else if (!project) setProject(w.projects[0]?.id ?? "new");
  }, [!!w, wantProject]);
  if (!w) return <Loading />;

  const progs = w.programs.filter((p) => p.installed);
  const proj = w.projects.find((p) => p.id === project);
  const path = project === "new" ? newPath.trim() : proj?.path ?? "";
  const kind: Kind = isTeam(wf.kind) ? (members.length <= 1 ? "solo" : wf.kind === "solo" ? "lead-workers" : wf.kind) : wf.kind;
  // The team each member row edits: the kind's, or what a schedule or trigger starts.
  const team: Team | null = isTeam(kind) ? kind : kind === "schedule" || kind === "trigger" ? (members.length <= 1 ? "solo" : starts === "solo" ? "lead-workers" : starts) : null;
  const cron = planCron(plan);
  const cronErr = kind === "schedule" ? parseCron(cron) : null;
  const runs = kind === "schedule" && typeof cronErr !== "string" ? nextRuns(cron, 5) : [];
  const choose = (x: Workflow) => {
    setWfId(x.id); setSaving(null);
    setMembers(membersFor(w, x, starts));
    if (x.kind === "pipeline") setStages(stagesFor(w, x));
  };
  const setM = (i: number, patch: Partial<Member>) => setMembers(members.map((m, j) => (j === i ? { ...m, ...patch } : m)));
  const colorsOf = (ms: Member[]) => ms.map((m) => vendorColor(w.programs.find((p) => p.id === m.program)?.icon));
  const setStage = (i: number, s: Stage | null) => setStages(s ? stages.map((x, j) => (j === i ? s : x)) : stages.filter((_, j) => j !== i));
  const moveStage = (i: number, d: number) => { const s = [...stages]; [s[i], s[i + d]] = [s[i + d], s[i]]; setStages(s); };

  const savePreset = () => {
    const name = saving?.trim();
    if (!name) return;
    const p: Preset = { id: Date.now().toString(36), name, shape: team ?? kind, members: members.map((m) => ({ ...m })), stages: kind === "pipeline" ? stages : undefined };
    const list = [...presets, p];
    storePresets(list); setPresets(list); setWfId("preset:" + p.id); setSaving(null);
  };
  const dropPreset = (id: string) => {
    const list = presets.filter((p) => p.id !== id);
    storePresets(list); setPresets(list);
    if (wfId === "preset:" + id) setWfId(kind);
  };

  const flat = kind === "pipeline" ? stages.flatMap((s) => s.members) : members;
  const missing = !path ? tr("Choose a project first.")
    : !flat.length ? tr("Add an agent.")
    : kind === "schedule" && typeof cronErr === "string" ? tr(cronErr)
    : kind === "watch" && !ref.trim() ? tr("Say what to watch.")
    : kind === "loop" && until === "command" && !command.trim() ? tr("Give the command to check.")
    : !prompt.trim() && !title.trim() ? tr("Write a prompt to start.") : "";

  const start = async () => {
    if (busy || missing) return;
    setBusy(true); setErr("");
    const imgs = images.map(({ data, mime }) => ({ data, mime }));
    try {
      if (isTeam(kind)) {
        const t = await Paddock.createTask({ title, prompt, images: imgs, project_path: path, branch, template: kind, members, permission: perm });
        await workspace.refresh();
        navigate(t?.lead ? "/session/" + t.lead : "/board");
        return;
      }
      const spec: WorkflowSpec = { kind: backendKind[kind], title, prompt, images: imgs, project_path: path, branch, permission: perm, members: flat };
      if (kind === "loop") { spec.loop = { until, command: until === "judge" ? undefined : command.trim() || undefined, goal: until === "judge" ? prompt : undefined }; spec.limits = { max_rounds: maxRounds, max_minutes: maxMinutes, max_cost_usd: maxCost }; }
      if (kind === "review") spec.limits = { max_rounds: maxRounds };
      if (kind === "pipeline") spec.stages = stages.map((s) => ({ name: s.name, members: s.members }));
      if (kind === "schedule" || kind === "trigger") spec.starts = backendKind[team ?? "solo"];
      if (kind === "schedule") { spec.cron = cron; spec.missed = missed; spec.tz = tz; }
      if (kind === "trigger") spec.trigger = { source, filter: filter.trim() || undefined };
      if (kind === "watch") spec.watch = { target, ref: ref.trim(), on_change: prompt };
      const info = await Paddock.startWorkflow(spec);
      await workspace.refresh();
      if (info?.webhook_url) { setCreated(info); return; }
      const lead = info?.task_id ? workspace.get()?.tasks.find((t) => t.id === info.task_id)?.lead : undefined;
      navigate(lead ? "/session/" + lead : "/board");
    } catch (e) { setErr(errText(e)); } finally { setBusy(false); }
  };

  const roleCell = (m: Member, i: number) => {
    if (kind === "review") return <span class="chip nt-role">{i === 0 ? tr("Implementer") : tr("Reviewer")}</span>;
    if (kind === "loop") return <span class="chip nt-role">{tr("Each round")}</span>;
    if (kind === "watch") return <span class="chip nt-role">{tr("Watcher")}</span>;
    if (i === 0) return <span class="chip nt-role">{tr("lead")}</span>;
    if (team === "variants") return <span class="chip nt-role">{tr("Version {0}", i)}</span>;
    return <Dropdown class="nt-dd" value={m.role} title={tr("Role")} onChange={(v) => setM(i, { role: v as string })}
      options={["worker", "reviewer"].map((r) => ({ value: r, label: tr(r) }))} />;
  };
  const canAdd = team !== null;
  const addMember = () => {
    if (!wf.preset && wf.kind === "solo") setWfId("lead-workers");
    if ((kind === "schedule" || kind === "trigger") && starts === "solo") setStarts("lead-workers");
    setMembers([...members, fromDefaults(w, "worker", progs[members.length % Math.max(1, progs.length)]?.id ?? "")]);
  };

  const hasRules = !isTeam(kind);
  let step = 0;
  const stepLabel = (label: string) => <label class="label nt-step"><span>{++step}</span>{label}</label>;
  const promptLabel = kind === "schedule" || kind === "trigger" ? tr("What each run does") : kind === "watch" ? tr("What to do on a change") : kind === "loop" ? tr("Goal") : tr("Prompt");

  if (created) return <div class="scroll"><div class="page" style={{ maxWidth: 640 }}>
    <div class="pagehead"><div class="grow"><h1>{created.title}</h1></div></div>
    <div class="card pad col">
      <label class="label">{tr("Webhook URL")}</label>
      <div class="row"><code class="input mono grow nowrap" style={{ display: "flex", alignItems: "center", userSelect: "all" }}>{created.webhook_url}</code>
        <button class="btn" onClick={() => navigator.clipboard?.writeText(created.webhook_url!)}><Icon name="link" size={13} />{tr("Copy")}</button></div>
      <div class="row"><span class="grow" /><button class="btn primary" onClick={() => navigate("/board")}>{tr("Done")}</button></div>
    </div>
  </div></div>;

  return <div class="scroll">
    {nativeChrome() && <div class="edge" />}
    <div class="page" style={{ maxWidth: 1080 }}>
      {isPhone() && <div class="backbar" style={{ padding: "0 0 8px" }}><button class="btn ghost" style={{ color: "var(--accent)" }} onClick={() => back()}><Icon name="chevron.left" size={16} />{tr("Back")}</button></div>}
      <div class="pagehead"><div class="grow"><h1>{tr("Start agents in a project")}</h1></div></div>
      <div class="steps">
        <div class="col gap16">
          {/* Project */}
          <div class="card pad col">
            {stepLabel(tr("Project"))}
            <div class="nt-projects">
              {w.projects.map((p) => <button key={p.id} class={"nt-proj" + (p.id === project ? " on" : "")} title={p.path} onClick={() => setProject(p.id)}>
                <Icon name="folder" size={16} />
                <span class="col grow" style={{ gap: 1 }}><b class="small nowrap">{p.name}</b><span class="mono faint tiny nowrap">{p.path}</span></span>
                {p.branch && <span class="chip mono">{p.branch}</span>}
              </button>)}
              <button class={"nt-proj add" + (project === "new" ? " on" : "")} onClick={() => setProject("new")}>
                <Icon name="plus" size={14} /><span class="small">{tr("New project…")}</span>
              </button>
            </div>
            {project === "new" && <input class="input mono" autoFocus placeholder="~/Projects/my-app" title={tr("A folder or a git repository on the Hub")} value={newPath} onInput={(e) => setNewPath((e.target as HTMLInputElement).value)} />}
            {/* on the cards' grid: the field takes one column, edge to edge */}
            <div class="nt-projects">
              <label class="nt-branch"><span class="label">{tr("Branch (optional)")}</span>
                <input class="input mono" placeholder="paddock/…" value={branch} onInput={(e) => setBranch((e.target as HTMLInputElement).value)} /></label>
            </div>
          </div>

          {/* Workflow */}
          <div class="card pad col">
            {stepLabel(tr("Workflow"))}
            <div class="tmpl nt-wf">
              {workflows.map((x) => <div key={x.id} class={"card click" + (x.id === wfId ? " on" : "")} title={x.preset ? x.preset.members.map((m) => w.programs.find((p) => p.id === m.program)?.name ?? m.program).join(", ") : tr(x.desc)} onClick={() => choose(x)}>
                <div class="nt-mini-box"><MiniTree kind={x.preset && x.preset.members.length <= 1 && isTeam(x.kind) ? "solo" : x.kind} colors={x.preset ? colorsOf(x.preset.members) : []} /></div>
                <div class="row" style={{ gap: 4 }}><b class="small grow nowrap">{x.preset ? x.name : tr(x.name)}</b>
                  {x.preset && <button class="btn sm ghost nt-x" title={tr("Delete template")} onClick={(e) => { e.stopPropagation(); dropPreset(x.preset!.id); }}><Icon name="xmark" size={10} /></button>}</div>
              </div>)}
            </div>
          </div>

          {/* Rules */}
          {hasRules && kind !== "pipeline" && <div class="card pad col nt-rules">
            {stepLabel(tr("Rules"))}
            {kind === "loop" && <>
              <div class="nt-field"><span class="label">{tr("Stop when")}</span>
                <Dropdown value={until} onChange={(v) => setUntil(v as typeof until)} options={[{ value: "tests", label: tr("Tests pass") }, { value: "command", label: tr("A command exits 0") }, { value: "judge", label: tr("A judge agent says done") }]} /></div>
              {until !== "judge" && <div class="nt-field"><span class="label">{tr("Command")}</span>
                <input class="input mono grow" placeholder={until === "tests" ? tr("the project's test command") : "make check"} value={command} onInput={(e) => setCommand((e.target as HTMLInputElement).value)} /></div>}
            </>}
            {(kind === "loop" || kind === "review") && <div class="nt-field"><span class="label">{tr("Limits")}</span>
              <div class="row wrap gap12">
                <label class="row" style={{ gap: 6 }}>{numIn(maxRounds, setMaxRounds, 64)}<span class="small">{tr("rounds")}</span></label>
                {kind === "loop" && <label class="row" style={{ gap: 6 }}>{numIn(maxMinutes, setMaxMinutes, 72)}<span class="small">{tr("minutes")}</span></label>}
                {kind === "loop" && <label class="row" style={{ gap: 6 }}><span class="small">$</span>{numIn(maxCost, setMaxCost, 72, 0.5)}</label>}
              </div></div>}
            {kind === "schedule" && <>
              <div class="nt-field"><span class="label">{tr("Repeat")}</span>
                <Seg value={plan.mode} onChange={(mode) => setPlan({ ...plan, mode, raw: mode === "raw" && plan.mode !== "raw" ? cron : plan.raw })}
                  options={[["daily", tr("Every day")], ["weekdays", tr("Weekdays")], ["hours", tr("Every N hours")], ["raw", tr("Cron")]]} /></div>
              <div class="nt-field"><span class="label">{plan.mode === "hours" ? tr("Every") : plan.mode === "raw" ? tr("Expression") : tr("At")}</span>
                <div class="row gap8">
                {(plan.mode === "daily" || plan.mode === "weekdays") && <input class="input" type="time" style={{ width: 120 }} value={plan.time} onInput={(e) => setPlan({ ...plan, time: (e.target as HTMLInputElement).value })} />}
                {plan.mode === "hours" && <label class="row" style={{ gap: 6 }}>{numIn(plan.hours, (n) => setPlan({ ...plan, hours: n ?? 1 }), 64)}<span class="small">{tr("hours")}</span></label>}
                {plan.mode === "raw" && <input class="input mono" style={{ width: 200 }} placeholder="0 3 * * *" value={plan.raw} onInput={(e) => setPlan({ ...plan, raw: (e.target as HTMLInputElement).value })} />}
                {plan.mode !== "raw" && <code class="mono faint tiny">{cron}</code>}
              </div></div>
              <div class="nt-field"><span class="label">{tr("Next runs")}</span>
                {typeof cronErr === "string" ? <span class="small" style={{ color: "var(--red-fg)" }}>{tr(cronErr)}</span>
                  : <div class="row wrap gap4">{runs.map((d, i) => <span key={i} class="chip" title={d.toString()}>{when(d, true)}</span>)}</div>}</div>
              <div class="nt-field"><span class="label">{tr("Missed runs")}</span>
                <Seg value={missed} onChange={setMissed} options={[["skip", tr("Skip")], ["once", tr("Catch up once")], ["all", tr("Catch up all")]]} /></div>
              <div class="nt-field"><span class="label">{tr("Time zone")}</span>
                <Dropdown value={tz} onChange={(v) => setTz(v as string)} options={zones().map((z) => ({ value: z, label: z.replace(/_/g, " ") }))} /></div>
            </>}
            {kind === "trigger" && <>
              <div class="nt-field"><span class="label">{tr("When")}</span>
                <Dropdown value={source} onChange={(v) => setSource(v as string)} options={triggerSources.map(([v, l]) => ({ value: v, label: tr(l) }))} /></div>
              {source !== "webhook" && <div class="nt-field"><span class="label">{tr("Filter")}</span>
                <input class="input mono" style={{ width: 240 }} placeholder={source === "file_change" ? "src/**/*.ts" : "main"} title={source === "file_change" ? tr("A glob of paths") : tr("A branch")}
                  value={filter} onInput={(e) => setFilter((e.target as HTMLInputElement).value)} /></div>}
            </>}
            {(kind === "schedule" || kind === "trigger") && <div class="nt-field"><span class="label">{tr("Each run starts")}</span>
              <Dropdown value={team ?? "solo"} onChange={(v) => { setStarts(v as Team); setMembers(teamFor(w, v as Team)); }}
                options={[{ value: "solo", label: tr("Single agent") }, { value: "lead-workers", label: tr("Lead + workers") }, { value: "variants", label: tr("Best of versions") }]} /></div>}
            {kind === "watch" && <>
              <div class="nt-field"><span class="label">{tr("Watch")}</span>
                <Seg value={target} onChange={setTarget} options={watchTargets.map(([v, l]) => [v, tr(l)] as [string, string])} /></div>
              <div class="nt-field"><span class="label">{tr("URL or id")}</span>
                <input class="input mono grow" placeholder={target === "pr" ? "https://github.com/org/repo/pull/123" : target === "ci" ? "https://github.com/org/repo/actions/runs/…" : "deploy id or URL"}
                  value={ref} onInput={(e) => setRef((e.target as HTMLInputElement).value)} /></div>
            </>}
          </div>}

          {/* Agents, or the pipeline's stages */}
          {kind === "pipeline" ? <div class="card pad col">
            {stepLabel(tr("Stages"))}
            {stages.map((s, i) => <div key={i} class="nt-stage">
              <div class="row" style={{ gap: 6 }}>
                <span class="nt-stage-n">{i + 1}</span>
                <input class="input" style={{ width: 180 }} value={s.name} onInput={(e) => setStage(i, { ...s, name: (e.target as HTMLInputElement).value })} />
                <span class="grow" />
                <button class="btn sm ghost" disabled={i === 0} title={tr("Move up")} onClick={() => moveStage(i, -1)}><Icon name="chevron.up" size={12} /></button>
                <button class="btn sm ghost" disabled={i === stages.length - 1} title={tr("Move down")} onClick={() => moveStage(i, 1)}><Icon name="chevron.down" size={12} /></button>
                <button class="btn sm ghost" disabled={stages.length <= 1} title={tr("Remove stage")} onClick={() => setStage(i, null)}><Icon name="trash" size={12} /></button>
              </div>
              {s.members.map((m, j) => <MemberRow key={j} w={w} m={m} role={<span />}
                onChange={(p) => setStage(i, { ...s, members: s.members.map((x, k) => (k === j ? { ...x, ...p } : x)) })}
                onRemove={s.members.length > 1 ? () => setStage(i, { ...s, members: s.members.filter((_, k) => k !== j) }) : undefined} />)}
              <button class="btn sm ghost" style={{ alignSelf: "flex-start" }} onClick={() => setStage(i, { ...s, members: [...s.members, fromDefaults(w, "worker", progs[s.members.length % Math.max(1, progs.length)]?.id ?? "")] })}>
                <Icon name="plus" size={12} />{tr("Add agent")}</button>
            </div>)}
            <div class="row wrap">
              <button class="btn sm" onClick={() => setStages([...stages, { name: tr("Stage {0}", stages.length + 1), members: [fromDefaults(w, "worker", progs[0]?.id ?? "")] }])}><Icon name="plus" size={12} />{tr("Add stage")}</button>
              <span class="grow" />
              <SaveAs saving={saving} setSaving={setSaving} save={savePreset} disabled={!stages.length} />
            </div>
          </div> : <div class="card pad col">
            {stepLabel(tr("Agents"))}
            <div>
              <div class="member faint tiny" style={{ borderTop: 0, paddingBottom: 0 }}><span>{tr("Role")}</span><span>{tr("Agent program")}</span><span>{tr("Model")}</span><span /></div>
              {members.map((m, i) => <MemberRow key={i} w={w} m={m} role={roleCell(m, i)} onChange={(p) => setM(i, p)}
                onRemove={canAdd && i > 0 ? () => setMembers(members.filter((_, j) => j !== i)) : undefined} />)}
              <div class="row wrap" style={{ marginTop: 8 }}>
                {canAdd && <button class="btn sm" onClick={addMember}>
                  <Icon name="plus" size={12} />{team === "variants" ? tr("Add version") : tr("Add worker")}</button>}
                <span class="grow" />
                <SaveAs saving={saving} setSaving={setSaving} save={savePreset} disabled={!members.length} />
              </div>
            </div>
          </div>}

          {/* Prompt */}
          <div class="card pad col">
            {stepLabel(promptLabel)}
            <input class="input" placeholder={tr("Title (optional)")} value={title} onInput={(e) => setTitle((e.target as HTMLInputElement).value)} />
            <textarea class="input" rows={6} placeholder={kind === "watch" ? tr("e.g. Answer review comments and fix CI until it is merged.") : kind === "loop" && until === "judge" ? tr("What counts as done? The judge checks this every round.") : tr("What should the agents do? Paste screenshots or mockups — every agent sees them.")}
              value={prompt} onInput={(e) => setPrompt((e.target as HTMLTextAreaElement).value)}
              onKeyDown={(e) => { if ((e.metaKey || e.ctrlKey) && e.key === "Enter") start(); }}
              onPaste={async (e) => {
                const files = Array.from(e.clipboardData?.files ?? []).filter((f) => f.type.startsWith("image/"));
                if (files.length) { e.preventDefault(); const imgs = await Promise.all(files.map(fileToImage)); setImages([...images, ...imgs]); }
              }} />
            {images.length > 0 && <div class="row wrap">{images.map((im, i) => <img key={i} src={im.url} title={tr("Remove")} style={{ height: 52, borderRadius: 6, border: "1px solid var(--border)" }} onClick={() => setImages(images.filter((_, j) => j !== i))} />)}</div>}
          </div>
        </div>

        <div class="col gap16 nt-side">
          <div class="card pad col">
            <div class="small"><b>{project === "new" ? (path ? path.split("/").filter(Boolean).pop() : tr("New project")) : proj?.name}</b>
              <span class="faint"> · {wf.preset ? wf.name : tr(builtins.find((b) => b.kind === kind)!.name)}</span></div>
            <div class="nt-tree-box">
              {kind === "loop" ? <ChainPreview w={w} nodes={[1, 2, 3].map((r) => ({ m: members[0], label: tr("Round {0}", r), ghost: r === 3 }))} loopBack={maxRounds ? tr("up to {0} rounds", maxRounds) : tr("until done")} />
                : kind === "review" ? <ChainPreview w={w} nodes={[{ m: members[0], label: tr("Implementer") }, { m: members[1], label: tr("Reviewer") }, { m: members[0], label: tr("Fix"), ghost: true }]} loopBack={maxRounds ? tr("up to {0} rounds", maxRounds) : tr("until it passes")} />
                : kind === "pipeline" ? <ChainPreview w={w} nodes={stages.slice(0, 4).map((s) => ({ m: s.members[0], label: s.name }))} more={stages.length > 4 ? tr("+{0} more", stages.length - 4) : undefined} />
                : kind === "watch" ? <div class="nt-watch"><span class="nt-event"><Icon name="watch" size={13} /><span class="tiny nowrap">{ref.trim() ? ref.replace(/^https?:\/\/(www\.)?/, "") : tr(watchTargets.find(([v]) => v === target)![1])}</span></span>
                  <TeamPreview w={w} shape="solo" members={members.map((m) => ({ ...m, role: "Watcher" }))} /></div>
                : kind === "schedule" || kind === "trigger" ? <div class="nt-watch">
                  <span class="nt-event"><Icon name={kind === "schedule" ? "schedule" : "trigger"} size={13} /><span class="tiny nowrap">
                    {kind === "schedule" ? (runs[0] ? tr("Next {0}", when(runs[0], false)) : cron) : tr(triggerSources.find(([v]) => v === source)![1]) + (filter && source !== "webhook" ? " · " + filter : "")}</span></span>
                  <TeamPreview w={w} shape={team ?? "solo"} members={members} /></div>
                : <TeamPreview w={w} shape={team ?? "solo"} members={members} />}
            </div>
          </div>
          <div class="card pad col">
            <label class="label">{tr("Permissions")}</label>
            <div title={perm === "ask" ? tr("Agents ask before every edit and command.") : perm === "auto-edit" ? tr("Edits inside the worktree are fine; commands, network and anything outside ask you.") : tr("Agents run unattended inside their worktree. Network and destructive commands still ask.")}>
              <Seg value={perm} onChange={setPerm} options={[["ask", tr("Ask")], ["auto-edit", tr("Auto-edit")], ["full-auto", tr("Full auto")]]} /></div>
            {err && <div class="err-item">{err}</div>}
            <button class="btn primary lg" disabled={busy || !!missing} title={missing || tr("⌘⏎ also starts it.")} onClick={start}>
              {busy ? <span class="spin" /> : <Icon name={hasRules && kind !== "loop" && kind !== "review" && kind !== "pipeline" ? "check" : "play"} size={13} />}
              {kind === "schedule" || kind === "trigger" || kind === "watch" ? tr("Create") : tr("Start")}</button>
            {missing && <div class="faint tiny">{missing}</div>}
          </div>
        </div>
      </div>
    </div>
  </div>;
}

function SaveAs({ saving, setSaving, save, disabled }: { saving: string | null; setSaving: (v: string | null) => void; save: () => void; disabled: boolean }) {
  if (saving === null) return <button class="btn sm ghost" disabled={disabled} onClick={() => setSaving("")}><Icon name="plus" size={12} />{tr("Save as template")}</button>;
  return <div class="row gap4">
    <input class="input" autoFocus style={{ width: 200, height: 28 }} placeholder={tr("e.g. Frontend + backend + tests")} value={saving}
      onInput={(e) => setSaving((e.target as HTMLInputElement).value)} onKeyDown={(e) => { if (e.key === "Enter") save(); if (e.key === "Escape") setSaving(null); }} />
    <button class="btn sm primary" disabled={!saving.trim()} onClick={save}>{tr("Save")}</button>
    <button class="btn sm ghost" onClick={() => setSaving(null)}>{tr("Cancel")}</button>
  </div>;
}
