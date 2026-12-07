// record-files.js: like record.js, for the files of the deliverables and
// attachments; save its answer with save-files.py <file> <lang>.
(async()=>{ const w=await globalThis.mygo.callWith("Paddock.Workspace",[]); const refs=["att:mock-design",...w.deliverables.map(d=>"dlv:"+d.id)]; const out={};
for (const r of refs){ try{ const res=await fetch("/_files/"+encodeURIComponent(r)); if(!res.ok) continue; const b=new Uint8Array(await res.arrayBuffer()); let s=""; for (let i=0;i<b.length;i+=8192) s+=String.fromCharCode.apply(null,b.subarray(i,i+8192)); out[r]=btoa(s);}catch(e){} }
return Object.keys(out).length+"||"+JSON.stringify(out); })()
