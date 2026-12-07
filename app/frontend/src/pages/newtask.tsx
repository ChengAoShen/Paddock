// New task (CONCEPTS §5.4): what to do, where, which team template, who
// plays which role on which device, and how much they may do unasked.

import { useEffect, useRef, useState } from "preact/hooks";
import { Paddock, type Member, type Workspace } from "../mygo";
import { useWorkspace, navigate, back, nativeChrome, isPhone, errText, fileToImage, workspace } from "../lib";
import { Logo, Icon, Seg, ModelPicker, agentModes, agentEfforts } from "../ui";
import { Loading, templateName } from "./board";

const templates: { id: string; desc: string; roles: string[] }[] = [
  { id: "solo", desc: "One agent, one worktree.", roles: ["lead"] },
  { id: "lead-workers", desc: "A lead plans and delegates; workers build in parallel.", roles: ["lead", "worker", "worker"] },
  { id: "author-reviewer", desc: "One writes, another reviews every change.", roles: ["lead", "reviewer"] },
  { id: "variants", desc: "The same task by several agents; keep the best.", roles: ["worker", "worker", "worker"] },
  { id: "pipeline", desc: "Plan → build → test, handing over in order.", roles: ["lead", "worker", "reviewer"] },
  { id: "council", desc: "Several agents propose; the lead decides.", roles: ["lead", "worker", "worker"] },
];

const defaults = ["claude", "codex", "antigravity", "opencode", "kimi"];

function membersFor(w: Workspace, tmpl: string): Member[] {
  const t = templates.find((x) => x.id === tmpl)!;
  const progs = w.programs.filter((p) => p.installed);
  const pick = (i: number) => progs.find((p) => p.id === defaults[i]) ?? progs[i % Math.max(1, progs.length)];
  return t.roles.map((role, i) => fromDefaults(w, role, pick(i)?.id ?? ""));
}

/** A member as the program's defaults have it (Agent programs page). */
function fromDefaults(w: Workspace, role: string, program: string): Member {
  const d = w.defaults?.[program] ?? {};
  const p = w.programs.find((x) => x.id === program);
  return { role, program, model: d.model ?? p?.model ?? "", device: d.device || p?.device || "", mode: d.mode, effort: d.effort, direct: d.direct };
}

export function NewTaskPage() {
  const w = useWorkspace();
  const [title, setTitle] = useState("");
  const [prompt, setPrompt] = useState("");
  const [images, setImages] = useState<{ data: string; mime: string; url: string }[]>([]);
  const [project, setProject] = useState("");
  const [branch, setBranch] = useState("");
  const [tmpl, setTmpl] = useState("lead-workers");
  const [members, setMembers] = useState<Member[]>([]);
  const [perm, setPerm] = useState<"ask" | "auto-edit" | "full-auto">("auto-edit");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const ta = useRef<HTMLTextAreaElement>(null);

  useEffect(() => { if (w && !members.length) setMembers(membersFor(w, tmpl)); if (w && !project) setProject(w.projects[0]?.path ?? ""); }, [!!w]);
  useEffect(() => { ta.current?.focus(); }, []);
  if (!w) return <Loading />;

  const progs = w.programs.filter((p) => p.installed);
  const devices = w.devices.filter((d) => d.kind !== "phone");
  const setM = (i: number, patch: Partial<Member>) => setMembers(members.map((m, j) => (j === i ? { ...m, ...patch } : m)));
  const create = async () => {
    setBusy(true); setErr("");
    try {
      const t = await Paddock.createTask({ title, prompt, images: images.map(({ data, mime }) => ({ data, mime })), project_path: project, branch, template: tmpl, members, permission: perm });
      await workspace.refresh();
      navigate(t?.lead ? "/session/" + t.lead : "/board");
    } catch (e) { setErr(errText(e)); } finally { setBusy(false); }
  };

  return <div class="scroll">
    {nativeChrome() && <div class="edge" />}
    <div class="page" style={{ maxWidth: 1080 }}>
      {isPhone() && <div class="backbar" style={{ padding: "0 0 8px" }}><button class="btn ghost" style={{ color: "var(--accent)" }} onClick={() => back()}><Icon name="chevron.left" size={16} />Back</button></div>}
      <div class="pagehead"><div class="grow"><h1>New task</h1><div class="sub">Each member works in its own git worktree; the lead coordinates through the team bus.</div></div></div>
      <div class="steps">
        <div class="col gap16">
          <div class="card pad col">
            <label class="label">What should the team do?</label>
            <input class="input" placeholder="Title (optional)" value={title} onInput={(e) => setTitle((e.target as HTMLInputElement).value)} />
            <textarea ref={ta} class="input" rows={6} placeholder="Describe the task. Paste screenshots or mockups — every agent sees them."
              value={prompt} onInput={(e) => setPrompt((e.target as HTMLTextAreaElement).value)}
              onKeyDown={(e) => { if ((e.metaKey || e.ctrlKey) && e.key === "Enter") create(); }}
              onPaste={async (e) => {
                const files = Array.from(e.clipboardData?.files ?? []).filter((f) => f.type.startsWith("image/"));
                if (files.length) { e.preventDefault(); const imgs = await Promise.all(files.map(fileToImage)); setImages([...images, ...imgs]); }
              }} />
            {images.length > 0 && <div class="row wrap">{images.map((im, i) => <img key={i} src={im.url} style={{ height: 52, borderRadius: 6, border: "1px solid var(--border)" }} onClick={() => setImages(images.filter((_, j) => j !== i))} />)}</div>}
            <div class="row gap12">
              <div class="col grow gap4"><label class="label">Project</label>
                <select class="input" value={project} onChange={(e) => setProject((e.target as HTMLSelectElement).value)}>
                  {w.projects.map((p) => <option key={p.id} value={p.path}>{p.name} — {p.path}</option>)}
                </select></div>
              <div class="col gap4" style={{ width: 220 }}><label class="label">Branch (optional)</label>
                <input class="input mono" placeholder="paddock/…" value={branch} onInput={(e) => setBranch((e.target as HTMLInputElement).value)} /></div>
            </div>
          </div>

          <div class="card pad col">
            <label class="label">Team</label>
            <div class="tmpl">
              {templates.map((t) => <div key={t.id} class={"card click" + (t.id === tmpl ? " on" : "")} onClick={() => { setTmpl(t.id); setMembers(membersFor(w, t.id)); }}>
                <b class="small">{templateName[t.id]}</b>
                <div class="faint tiny" style={{ marginTop: 3, lineHeight: 1.35 }}>{t.desc}</div>
              </div>)}
            </div>
            <div style={{ marginTop: 6 }}>
              <div class="member faint tiny" style={{ borderTop: 0, paddingBottom: 0 }}><span>Role</span><span>Agent program</span><span>Model</span><span /></div>
              {members.map((m, i) => {
                const p = w.programs.find((x) => x.id === m.program);
                return <div class="member" key={i}>
                  <select class="input" value={m.role} onChange={(e) => setM(i, { role: (e.target as HTMLSelectElement).value })}>
                    {["lead", "worker", "reviewer"].map((r) => <option key={r}>{r}</option>)}
                  </select>
                  <div class="row"><Logo icon={p?.icon} name={p?.name} size={16} />
                    <select class="input" value={m.program} onChange={(e) => setM(i, { ...fromDefaults(w, m.role, (e.target as HTMLSelectElement).value), role: m.role })}>
                      {progs.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
                    </select></div>
                  <ModelPicker value={m.model} models={w.models ?? []} onChange={(v) => setM(i, { model: v })} width={200} />
                  <button class="btn sm ghost" title="Remove" onClick={() => setMembers(members.filter((_, j) => j !== i))}><Icon name="xmark" size={12} /></button>
                  <span />
                  <div class="row gap4" style={{ gridColumn: "2 / 4" }}>
                    {agentModes[m.program] && <select class="input" style={{ minWidth: 0 }} value={m.mode ?? ""} title="Mode" onChange={(e) => setM(i, { mode: (e.target as HTMLSelectElement).value })}>
                      <option value="">Default mode</option>{agentModes[m.program].map(([v, l]) => <option key={v} value={v}>{l}</option>)}</select>}
                    {agentEfforts[m.program] && <select class="input" style={{ flex: "none", width: 100 }} value={m.effort ?? ""} title="Reasoning effort" onChange={(e) => setM(i, { effort: (e.target as HTMLSelectElement).value })}>
                      <option value="">Effort</option>{agentEfforts[m.program].map((v) => <option key={v}>{v}</option>)}</select>}
                    <select class="input" style={{ minWidth: 0 }} value={m.device} title="Device" onChange={(e) => setM(i, { device: (e.target as HTMLSelectElement).value })}>
                      {devices.map((d) => <option key={d.id} value={d.name} disabled={!d.online}>{d.name}{d.online ? "" : " (offline)"}</option>)}
                    </select>
                  </div>
                </div>;
              })}
              <button class="btn sm" style={{ marginTop: 6 }} onClick={() => setMembers([...members, fromDefaults(w, "worker", progs[0]?.id ?? "")])}><Icon name="plus" size={12} />Add member</button>
            </div>
          </div>
        </div>

        <div class="col gap16">
          <div class="card pad col">
            <label class="label">Permissions</label>
            <Seg value={perm} onChange={setPerm} options={[["ask", "Ask"], ["auto-edit", "Auto-edit"], ["full-auto", "Full auto"]]} />
            <div class="faint small">{perm === "ask" ? "Agents ask before every edit and command." : perm === "auto-edit" ? "Edits inside the worktree are fine; commands, network and anything outside ask you." : "Agents run unattended inside their worktree. Network and destructive commands still ask."}</div>
          </div>
          <div class="card pad col">
            <label class="label">Summary</label>
            <div class="small">{members.length} agent{members.length === 1 ? "" : "s"} · {templateName[tmpl]}</div>
            <div class="row wrap gap4">{members.map((m, i) => { const p = w.programs.find((x) => x.id === m.program); return <span key={i} class="chip"><Logo icon={p?.icon} size={12} />{m.role}</span>; })}</div>
            {err && <div class="err-item">{err}</div>}
            <button class="btn primary lg" disabled={busy || (!prompt.trim() && !title.trim()) || !members.length} onClick={create}>
              {busy ? <span class="spin" /> : <Icon name="play" size={13} />}Start task</button>
            <div class="faint tiny">⌘⏎ also starts it.</div>
          </div>
        </div>
      </div>
    </div>
  </div>;
}
