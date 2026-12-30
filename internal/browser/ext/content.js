// Paddock's Chrome extension — in-page overlay (Shadow DOM): a soft glow round the
// window and a ripple where the agent clicks. It covers nothing of the page:
// Stop is Cancel in Chrome's own bar, and in the toolbar popup.
// It holds no secrets: the pairing token never reaches a content script.
(function () {
  if (window.__paddockContentLoaded) return;
  window.__paddockContentLoaded = true;
  const HOST_ID = '__paddock_control_host';
  let isActive = false;
  let isStopped = false;

  const CSS = `
    :host{all:initial}
    .pd-frame,.pd-ripple{--glow:47,109,246}
    .pd-frame{position:fixed;inset:0;pointer-events:none;opacity:0;
      box-shadow:inset 0 0 0 1.5px rgba(var(--glow),.55),inset 0 0 36px 2px rgba(var(--glow),.28);
      transition:opacity .35s ease,box-shadow .35s ease;animation:pd-breathe 3.2s ease-in-out infinite}
    .pd-frame.on{opacity:1}
    .pd-frame.stopped{--glow:142,142,147;box-shadow:inset 0 0 0 1px rgba(var(--glow),.4);animation:none}
    .pd-ripple{position:fixed;width:30px;height:30px;margin:-15px 0 0 -15px;border-radius:50%;pointer-events:none;
      border:2px solid rgba(var(--glow),.85);background:rgba(var(--glow),.18);animation:pd-rip .55s ease-out forwards}
    @keyframes pd-breathe{50%{opacity:.72}}
    @keyframes pd-rip{0%{transform:scale(.35);opacity:.95}100%{transform:scale(2.3);opacity:0}}
    @media (prefers-reduced-motion:reduce){
      .pd-frame{transition:none;animation:none}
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
    root.append(style, frame);
    document.documentElement.appendChild(host);
    updateState(root);
    // fade in on the next frame
    requestAnimationFrame(() => frame.classList.add('on'));
    return root;
  }

  function removeHost() {
    const host = document.getElementById(HOST_ID);
    if (host) host.remove();
  }

  function updateState(root) {
    if (!root) return;
    const frame = root.querySelector('.pd-frame');
    if (frame) frame.classList.toggle('stopped', isStopped);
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
