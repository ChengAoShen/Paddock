// record.js: run in the app (sample workspace: PADDOCK_SOURCE=mock, in the
// language wanted) through the debug-script menu; it answers "N keys, B bytes||<json>":
// save the JSON after "||" as data-<lang>.json.
(async()=>{ const m=globalThis.mygo; const out={}; const rec=async(meth,args)=>{ try{ out[meth+" "+JSON.stringify(args)]=await m.callWith(meth,args);}catch(e){} };
for (const [k,a] of [["Shell.Platform",[]],["Shell.Settings",[]],["Shell.PagesStatus",[]],["Shell.Hubs",[]],["Paddock.Workspace",[]],["Paddock.Rules",[]],["Paddock.SearchesMessages",[]],["Paddock.ListConversations",[{},""]],["Paddock.ImportableConversations",[]]]) await rec(k,a);
const w=out['Paddock.Workspace []'];
for (const a of w.agents){ await rec("Paddock.Session",[a.id]); for (const n of [0,1,2,3]) await rec("Paddock.Diff",[a.id,n]); await rec("Paddock.SplitState",[a.id]); }
for (const r of (out['Paddock.ListConversations [{},""]']||[])) if(!out['Paddock.Session '+JSON.stringify([r.id])]) await rec("Paddock.Session",[r.id]);
for (const p of (w.programs||[])) { await rec("Paddock.AgentSetup",[p.id]); }
const s=JSON.stringify(out); return Object.keys(out).length+" keys, "+s.length+" bytes||"+s; })()
