// Paddock's Chrome extension — in-page overlay (Shadow DOM): a soft glow round the
// window, a small status pill with Stop, and a ripple where the agent clicks.
// It holds no secrets: the pairing token never reaches a content script.
(function () {
  if (window.__paddockContentLoaded) return;
  window.__paddockContentLoaded = true;
  const HOST_ID = '__paddock_control_host';
  const ZH = /^zh/i.test(navigator.language || '');
  const T = ZH
    ? { working: 'Paddock 正在操作', stopped: 'Paddock 已停止', stop: '停止' }
    : { working: 'Paddock is working', stopped: 'Paddock stopped', stop: 'Stop' };
  let isActive = false;
  let isStopped = false;

  const CSS = `
    :host{all:initial}
    .pd-frame,.pd-pill,.pd-ripple{--glow:47,109,246;--pill-bg:rgba(255,255,255,.86);--pill-fg:#1d1d1f;--pill-line:rgba(0,0,0,.1);--btn:rgba(0,0,0,.07);--btn-h:rgba(0,0,0,.12)}
    @media (prefers-color-scheme:dark){.pd-frame,.pd-pill,.pd-ripple{--pill-bg:rgba(40,40,44,.86);--pill-fg:#f5f5f7;--pill-line:rgba(255,255,255,.14);--btn:rgba(255,255,255,.12);--btn-h:rgba(255,255,255,.2)}}
    .pd-frame{position:fixed;inset:0;pointer-events:none;opacity:0;
      box-shadow:inset 0 0 0 1.5px rgba(var(--glow),.55),inset 0 0 36px 2px rgba(var(--glow),.28);
      transition:opacity .35s ease,box-shadow .35s ease;animation:pd-breathe 3.2s ease-in-out infinite}
    .pd-frame.on{opacity:1}
    .pd-frame.stopped{--glow:142,142,147;box-shadow:inset 0 0 0 1px rgba(var(--glow),.4);animation:none}
    .pd-pill{position:fixed;top:12px;right:14px;pointer-events:auto;display:flex;align-items:center;gap:8px;
      padding:5px 6px 5px 11px;border-radius:999px;background:var(--pill-bg);color:var(--pill-fg);
      border:1px solid var(--pill-line);box-shadow:0 6px 22px rgba(0,0,0,.18);
      -webkit-backdrop-filter:blur(14px) saturate(1.4);backdrop-filter:blur(14px) saturate(1.4);
      font:500 12px/1.2 -apple-system,BlinkMacSystemFont,"PingFang SC","Segoe UI",Roboto,sans-serif;
      opacity:0;transform:translateY(-6px);transition:opacity .25s ease,transform .25s ease}
    .pd-pill.on{opacity:1;transform:none}
    .pd-dot{width:7px;height:7px;border-radius:50%;background:rgb(var(--glow));animation:pd-pulse 1.8s infinite}
    .pd-pill.stopped .pd-dot{background:#8e8e93;animation:none}
    .pd-stop{border:0;border-radius:999px;padding:4px 11px;background:var(--btn);color:inherit;font:inherit;font-weight:600;cursor:pointer;transition:background-color .15s ease}
    .pd-stop:hover{background:var(--btn-h)}
    .pd-stop:focus-visible{outline:2px solid rgb(var(--glow));outline-offset:1px}
    .pd-stop[disabled]{display:none}
    .pd-ripple{position:fixed;width:30px;height:30px;margin:-15px 0 0 -15px;border-radius:50%;pointer-events:none;
      border:2px solid rgba(var(--glow),.85);background:rgba(var(--glow),.18);animation:pd-rip .55s ease-out forwards}
    @keyframes pd-breathe{50%{opacity:.72}}
    @keyframes pd-pulse{0%{box-shadow:0 0 0 0 rgba(var(--glow),.6)}70%{box-shadow:0 0 0 7px rgba(var(--glow),0)}100%{box-shadow:0 0 0 0 rgba(var(--glow),0)}}
    @keyframes pd-rip{0%{transform:scale(.35);opacity:.95}100%{transform:scale(2.3);opacity:0}}
    @media (prefers-reduced-motion:reduce){
      .pd-frame,.pd-pill{transition:none;animation:none}
      .pd-dot{animation:none}
      .pd-ripple{animation:none;opacity:.7;transform:scale(1.4)}
    }`;

  function ensureHost() {
    let host = document.getElementById(HOST_ID);
    if (host && host.shadowRoot) {
      updateState(host.shadowRoot);
      return host.shadowRoot;
    }
    if (!document.documentElement) return null;
    host = document.createElement('div');
    host.id = HOST_ID;
    host.style.cssText = 'position:fixed;inset:0;pointer-events:none;z-index:2147483647;';
    const root = host.attachShadow({ mode: 'open' });
    const style = document.createElement('style');
    style.textContent = CSS;
    const frame = document.createElement('div');
    frame.className = 'pd-frame';
    const pill = document.createElement('div');
    pill.className = 'pd-pill';
    const dot = document.createElement('span');
    dot.className = 'pd-dot';
    const label = document.createElement('span');
    label.className = 'pd-label';
    const btn = document.createElement('button');
    btn.className = 'pd-stop';
    btn.type = 'button';
    btn.textContent = T.stop;
    pill.append(dot, label, btn);
    root.append(style, frame, pill);
    btn.addEventListener('click', (ev) => {
      ev.stopPropagation();
      ev.preventDefault();
      isStopped = true;
      updateState(root);
      chrome.runtime.sendMessage({ action: 'stop_control' }).catch(() => {});
    });
    document.documentElement.appendChild(host);
    updateState(root);
    // fade in on the next frame
    requestAnimationFrame(() => {
      frame.classList.add('on');
      pill.classList.add('on');
    });
    return root;
  }

  function removeHost() {
    const host = document.getElementById(HOST_ID);
    if (host) host.remove();
  }

  function updateState(root) {
    if (!root) return;
    const frame = root.querySelector('.pd-frame');
    const pill = root.querySelector('.pd-pill');
    const label = root.querySelector('.pd-label');
    const btn = root.querySelector('.pd-stop');
    if (frame) frame.classList.toggle('stopped', isStopped);
    if (pill) pill.classList.toggle('stopped', isStopped);
    if (label) label.textContent = isStopped ? T.stopped : T.working;
    if (btn) btn.disabled = isStopped;
  }

  function showRipple(x, y) {
    if (!isActive || isStopped) return;
    const root = ensureHost();
    if (!root) return;
    if (!(typeof x === 'number' && typeof y === 'number' && (x > 0 || y > 0))) {
      const el = document.activeElement;
      if (el && el.getBoundingClientRect) {
        const r = el.getBoundingClientRect();
        if (r.width > 0 || r.height > 0) {
          x = r.left + r.width / 2;
          y = r.top + r.height / 2;
        }
      }
    }
    if (typeof x !== 'number' || typeof y !== 'number') return;
    const ring = document.createElement('div');
    ring.className = 'pd-ripple';
    ring.style.left = x + 'px';
    ring.style.top = y + 'px';
    root.appendChild(ring);
    setTimeout(() => ring.remove(), 600);
  }

  chrome.runtime.onMessage.addListener((msg) => {
    if (!msg) return;
    if (msg.type === 'paddock_overlay') {
      isActive = Boolean(msg.active);
      isStopped = Boolean(msg.stopped);
      if (isActive) {
        ensureHost();
      } else {
        removeHost();
      }
    } else if (msg.type === 'paddock_ripple') {
      showRipple(msg.x, msg.y);
    }
  });
})();
