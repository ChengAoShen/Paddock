// Paddock Browser Bridge — Content Script Overlay (Shadow DOM)
(function () {
  if (window.__paddockContentLoaded) return;
  window.__paddockContentLoaded = true;
  const HOST_ID = '__paddock_control_host';
  let isActive = false;
  let isStopped = false;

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
    root.innerHTML =
      '<style>' +
      '.pd-frame{position:fixed;inset:0;pointer-events:none;box-sizing:border-box;border:3px solid rgba(37,99,235,0.88);box-shadow:inset 0 0 18px rgba(37,99,235,0.22);transition:border-color .18s ease;}' +
      '.pd-frame.stopped{border-color:rgba(107,114,128,0.65);box-shadow:none;}' +
      '.pd-bar{position:fixed;top:12px;right:14px;pointer-events:auto;display:flex;align-items:center;gap:8px;padding:6px 10px 6px 12px;border-radius:999px;background:rgba(17,24,39,0.92);color:#fff;font:500 12px/1.2 -apple-system,BlinkMacSystemFont,Segoe UI,Roboto,sans-serif;box-shadow:0 6px 20px rgba(0,0,0,0.28);backdrop-filter:blur(8px);}' +
      '.pd-dot{width:8px;height:8px;border-radius:50%;background:#3b82f6;box-shadow:0 0 0 0 rgba(59,130,246,0.65);animation:pd-pulse 1.8s infinite;}' +
      '.pd-bar.stopped .pd-dot{background:#9ca3af;animation:none;}' +
      '.pd-stop{pointer-events:auto;border:0;border-radius:999px;padding:4px 10px;background:#ef4444;color:#fff;font:600 11px/1.2 inherit;cursor:pointer;}' +
      '.pd-stop:hover{background:#dc2626;}' +
      '.pd-stop[disabled]{background:#4b5563;cursor:default;}' +
      '.pd-ripple{position:fixed;width:28px;height:28px;margin:-14px 0 0 -14px;border-radius:50%;border:2.5px solid rgba(37,99,235,0.9);background:rgba(59,130,246,0.22);pointer-events:none;animation:pd-rip 520ms ease-out forwards;}' +
      '@keyframes pd-pulse{0%{box-shadow:0 0 0 0 rgba(59,130,246,0.7);}70%{box-shadow:0 0 0 8px rgba(59,130,246,0);}100%{box-shadow:0 0 0 0 rgba(59,130,246,0);}}' +
      '@keyframes pd-rip{0%{transform:scale(0.35);opacity:0.95;}100%{transform:scale(2.4);opacity:0;}}' +
      '</style>' +
      '<div class="pd-frame"></div>' +
      '<div class="pd-bar">' +
      '<span class="pd-dot"></span>' +
      '<span class="pd-label">Paddock</span>' +
      '<button class="pd-stop" type="button">Stop</button>' +
      '</div>';
    const btn = root.querySelector('.pd-stop');
    btn.addEventListener('click', (ev) => {
      ev.stopPropagation();
      ev.preventDefault();
      isStopped = true;
      updateState(root);
      chrome.runtime.sendMessage({ action: 'stop_control' }).catch(() => {});
    });
    document.documentElement.appendChild(host);
    updateState(root);
    return root;
  }

  function removeHost() {
    const host = document.getElementById(HOST_ID);
    if (host) host.remove();
  }

  function updateState(root) {
    if (!root) return;
    const frame = root.querySelector('.pd-frame');
    const bar = root.querySelector('.pd-bar');
    const label = root.querySelector('.pd-label');
    const btn = root.querySelector('.pd-stop');
    if (frame) frame.classList.toggle('stopped', isStopped);
    if (bar) bar.classList.toggle('stopped', isStopped);
    if (label) label.textContent = isStopped ? 'Paddock · Stopped' : 'Paddock controlling';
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
    setTimeout(() => ring.remove(), 560);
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
