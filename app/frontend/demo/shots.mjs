// shots.mjs <outdir>: the site's fallback screenshots and the README images, taken
// from the demo (served at 127.0.0.1:8790) by headless Chrome on port 9333.
// shots.mjs <outdir>: the site's fallback screenshots, taken from the demo
import { writeFileSync } from "node:fs";
const out = process.argv[2];
const tabs = await (await fetch("http://127.0.0.1:9333/json")).json();
const ws = new WebSocket(tabs.find(t=>t.type==="page").webSocketDebuggerUrl);
let id=0; const pend={};
ws.onmessage=(m)=>{const j=JSON.parse(m.data); if(pend[j.id]){pend[j.id](j.result); delete pend[j.id];}};
await new Promise(r=>ws.onopen=r);
const cmd=(method,params={})=>new Promise(r=>{const i=++id; pend[i]=r; ws.send(JSON.stringify({id:i,method,params}));});
const ev=async(e)=>(await cmd("Runtime.evaluate",{expression:e,awaitPromise:true,returnByValue:true})).result?.value;
const sleep=(ms)=>new Promise(r=>setTimeout(r,ms));
await cmd("Page.enable");
const shot=async(name, url, w, h, k, mobile, prep, scheme="dark")=>{
  await cmd("Emulation.setDeviceMetricsOverride",{width:w,height:h,deviceScaleFactor:k,mobile});
  await cmd("Emulation.setEmulatedMedia",{features:[{name:"prefers-color-scheme",value:scheme}]});
  await cmd("Page.navigate",{url:"about:blank"}); await sleep(200);
  await cmd("Page.navigate",{url}); await sleep(800);
  await ev("localStorage.setItem('paddock.nav','rail')"); await cmd("Page.reload"); await sleep(2500);
  if (prep) { await ev(prep); await sleep(1200); }
  const r = await cmd("Page.captureScreenshot", name.endsWith(".png") ? {format:"png"} : {format:"jpeg",quality:86});
  writeFileSync(`${out}/${name}`, Buffer.from(r.data,"base64")); console.log(name);
};
const B="http://127.0.0.1:8790/demo/";
// an iPhone status bar above the page, where the site's frame draws the island
const statusBar = `(()=>{const st=document.createElement('style'); st.textContent='#app{padding-top:54px;box-sizing:border-box;height:100vh} .sbar{position:fixed;top:0;left:0;right:0;height:54px;display:flex;align-items:center;justify-content:space-between;padding:6px 34px 0 50px;font:600 17px -apple-system,system-ui;color:#fff;z-index:999} .sbar i{width:27px;height:13px;border:1.5px solid rgba(255,255,255,.55);border-radius:4px;box-shadow:inset 0 0 0 2px #000;background:#fff}'; document.head.appendChild(st); const b=document.createElement('div'); b.className='sbar'; b.innerHTML='<span>9:41</span><i></i>'; document.body.appendChild(b); return 1})()`;
for (const [l,sfx] of [["en","-en"],["zh",""]]) {
  await shot(`board-hd${sfx}.jpg`, `${B}?lang=${l}#/board?view=graph`, 1440, 900, 2, false, "");
  await shot(`timeline-hd${sfx}.jpg`, `${B}?lang=${l}#/board?view=timeline`, 1440, 900, 2, false, "");
  await shot(`columns-hd${sfx}.jpg`, `${B}?lang=${l}#/board?view=columns`, 1440, 900, 2, false, "");
  await shot(`phone-board${sfx}.jpg`, `${B}?lang=${l}&phone#/board`, 402, 874, 3, true, statusBar);
}
await shot("readme-board-dark.png", `${B}?lang=en#/board?view=graph`, 1440, 900, 1.5, false, "", "dark");
await shot("readme-board-light.png", `${B}?lang=en#/board?view=graph`, 1440, 900, 1.5, false, "", "light");
ws.close(); process.exit(0);
