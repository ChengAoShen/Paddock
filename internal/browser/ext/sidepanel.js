// Paddock side panel — a small Paddock in Chrome.
//
// Everything goes through Paddock's loopback extension bridge (the same one
// background.js pairs with), under /panel/, with the per-install pairing
// token in X-Paddock-Token. The bridge lets through only a few of the
// Hub's routes (the tree, a conversation's events, prompt, cancel,
// approvals) plus ＋新建 and "who drives this tab".
//
// Invariants:
//   - Text from agents and pages is only ever set with textContent (the
//     light markdown below builds DOM nodes); links open only http(s).
//   - What is sent from here is the person's own input.
//   - The tab-group isolation and Stop are background.js's and the
//     bridge's: this page asks them (stop_control / resume_control), it
//     never drives a tab itself.
(function () {
  'use strict';
  const { t, lang } = window.PaddockI18n;
  const $ = (id) => document.getElementById(id);

  // ── DOM helper ──
  function el(tag, props, ...kids) {
    const n = document.createElement(tag);
    if (props) {
      for (const [k, v] of Object.entries(props)) {
        if (v === undefined || v === null || v === false) continue;
        if (k === 'class') n.className = v;
        else if (k === 'text') n.textContent = v;
        else if (k.startsWith('on')) n.addEventListener(k.slice(2), v);
        else n.setAttribute(k, v === true ? '' : String(v));
      }
    }
    for (const k of kids.flat()) {
      if (k === null || k === undefined || k === false) continue;
      n.append(k instanceof Node ? k : document.createTextNode(String(k)));
    }
    return n;
  }

  for (const n of document.querySelectorAll('[data-i18n]')) n.textContent = t(n.dataset.i18n);
  for (const n of document.querySelectorAll('[data-i18n-title]')) {
    n.title = t(n.dataset.i18nTitle);
    n.setAttribute('aria-label', n.title);
  }
  document.documentElement.lang = lang === 'zh' ? 'zh-CN' : 'en';

  // ── connection ──
  const conn = { base: '', token: '', state: 'unknown' }; // state: unknown | on | off | unauthorized

  async function loadConfig() {
    let cfg = {};
    try {
      const res = await fetch(chrome.runtime.getURL('config.json'));
      if (res.ok) cfg = await res.json();
    } catch (_) {}
    try {
      const stored = await chrome.storage.local.get(['bridgeUrl', 'token']);
      if (stored.bridgeUrl) cfg.bridgeUrl = stored.bridgeUrl;
      if (stored.token) cfg.token = stored.token;
    } catch (_) {}
    const ws = cfg.bridgeUrl || 'ws://127.0.0.1:10333/ext/ws';
    conn.base = ws.replace(/^ws(s?):/, 'http$1:').replace(/\/ext\/ws.*$/, '');
    conn.token = cfg.token || '';
  }

  class HTTPError extends Error {
    constructor(status, msg) { super(msg); this.status = status; }
  }

  function setConn(state) {
    if (conn.state === state) return;
    conn.state = state;
    const c = $('conn');
    c.className = 'conn ' + (state === 'on' ? 'on' : state === 'unknown' ? '' : 'off');
    c.title = state === 'on' ? '' : state === 'unauthorized' ? t('unauthorized') : t('disconnected');
    if (state !== 'on' && view === 'list') renderList();
  }

  async function call(path, opts = {}) {
    // Not paired yet: no Paddock would take the request, so none is sent.
    if (!conn.token) {
      await loadConfig();
      if (!conn.token) {
        setConn('unauthorized');
        throw new HTTPError(401, t('unauthorized'));
      }
    }
    const init = { method: opts.method || 'GET', headers: { 'X-Paddock-Token': conn.token }, signal: opts.signal };
    if (opts.body !== undefined) {
      init.headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(opts.body);
    }
    let res;
    try {
      res = await fetch(conn.base + path, init);
    } catch (err) {
      if (err && err.name === 'AbortError') throw err;
      setConn('off');
      throw new HTTPError(0, t('disconnected'));
    }
    if (res.status === 401 || res.status === 403) {
      // A new pairing may have stored another token: the next call uses it.
      await loadConfig();
      setConn('unauthorized');
      throw new HTTPError(res.status, t('unauthorized'));
    }
    setConn('on');
    if (opts.raw) return res;
    const text = await res.text();
    let data = null;
    try { data = text ? JSON.parse(text) : null; } catch (_) {}
    if (!res.ok) throw new HTTPError(res.status, (data && data.error) || text.trim() || String(res.status));
    return data;
  }

  // ── views ──
  let view = 'list';
  function show(v) {
    view = v;
    for (const name of ['list', 'chat', 'new']) $('view-' + name).classList.toggle('hidden', name !== v);
    $('back').classList.toggle('hidden', v === 'list');
    $('logo').classList.toggle('hidden', v !== 'list');
    $('new').classList.toggle('hidden', v === 'new');
    if (v !== 'chat') closeChat();
    if (v === 'list') {
      $('title').textContent = t('appName');
      refreshTree();
    }
  }
  $('back').addEventListener('click', () => show('list'));
  $('new').addEventListener('click', () => openNew());

  // ── the tree ──
  let snap = null; // {projects, tasks, agents}
  let secretary = null; // {session, state, agent_name}
  let treeErr = null;
  let closedGroups = new Set();
  chrome.storage.local.get(['panelClosedGroups']).then((s) => {
    closedGroups = new Set(s.panelClosedGroups || []);
  }).catch(() => {});

  async function refreshTree() {
    try {
      const [s, sec] = await Promise.all([
        call('/panel/hub/snapshot'),
        call('/panel/hub/secretary').catch(() => null),
      ]);
      snap = s;
      secretary = sec && sec.session ? sec : null;
      treeErr = null;
    } catch (err) {
      treeErr = err;
    }
    if (view === 'list') renderList();
    if (view === 'chat' && chat.id) renderChatHead();
    renderDriver();
  }

  const HIDDEN_ROLES = new Set(['helper', 'side', 'history']);
  const ROLE_ORDER = { lead: 0, worker: 1, reviewer: 2, resident: 3 };

  function agentByID(id) {
    return snap && (snap.agents || []).find((a) => a.ID === id);
  }

  function stateLabel(s) {
    return t(s || 'idle');
  }

  function memberRow(a, extra) {
    const meta = [a.Program, a.Model].filter(Boolean).join(' · ');
    return el('div', { class: 'member', role: 'button', tabindex: '0', title: a.Doing || '',
      onclick: () => openChat(a.ID),
      onkeydown: (e) => { if (e.key === 'Enter') openChat(a.ID); } },
      el('span', { class: 'dot ' + (a.State || 'idle'), title: stateLabel(a.State) }),
      el('span', { class: 'name', text: a.Name || a.Program || a.ID }),
      el('span', null,
        a.Waiting > 0 ? el('span', { class: 'badge', text: String(a.Waiting), title: t('waiting') }) : null,
        extra || null),
      meta ? el('span', { class: 'meta', text: meta }) : null,
      a.Doing ? el('span', { class: 'doing', text: a.Doing }) : null);
  }

  // secretaryMark is the Secretary Bot's avatar, as the app draws it: the
  // Paddock mark in white on a near-black tile (SPEC-界面 §0.5).
  function secretaryMark() {
    const NS = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(NS, 'svg');
    svg.setAttribute('viewBox', '0 -126 600 600');
    svg.setAttribute('width', '16');
    svg.setAttribute('height', '16');
    svg.setAttribute('fill', 'currentColor');
    svg.setAttribute('aria-hidden', 'true');
    const path = document.createElementNS(NS, 'path');
    path.setAttribute('d', 'M68 60L110 10Q122 0 134 10L176 60V327Q176 345 158 345H86Q68 345 68 327ZM246 60L288 10Q300 0 312 10L354 60V327Q354 345 336 345H264Q246 345 246 327ZM423 60L465 10Q477 0 489 10L531 60V327Q531 345 513 345H441Q423 345 423 327Z');
    svg.append(path);
    for (const y of ['118', '240']) {
      const r = document.createElementNS(NS, 'rect');
      for (const [k, v] of Object.entries({ x: '5', y, width: '590', height: '30', rx: '15' })) r.setAttribute(k, v);
      svg.append(r);
    }
    return el('span', { class: 'avatar', title: t('secretary') }, svg);
  }

  function chevron() {
    const NS = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(NS, 'svg');
    svg.setAttribute('class', 'chev');
    svg.setAttribute('viewBox', '0 0 20 20');
    svg.setAttribute('width', '12');
    svg.setAttribute('height', '12');
    const path = document.createElementNS(NS, 'path');
    for (const [k, v] of Object.entries({ d: 'M5 7.5 10 12.5 15 7.5', fill: 'none', stroke: 'currentColor',
      'stroke-width': '2', 'stroke-linecap': 'round', 'stroke-linejoin': 'round' })) path.setAttribute(k, v);
    svg.append(path);
    return svg;
  }

  function group(key, title, count, body) {
    const g = el('div', { class: 'group' + (closedGroups.has(key) ? ' closed' : '') });
    const head = el('div', { class: 'group-head', role: 'button', tabindex: '0' },
      chevron(),
      el('span', { text: title }),
      el('span', { class: 'count', text: String(count) }));
    const toggle = () => {
      g.classList.toggle('closed');
      if (g.classList.contains('closed')) closedGroups.add(key); else closedGroups.delete(key);
      chrome.storage.local.set({ panelClosedGroups: [...closedGroups] }).catch(() => {});
    };
    head.addEventListener('click', toggle);
    head.addEventListener('keydown', (e) => { if (e.key === 'Enter') toggle(); });
    g.append(head, el('div', { class: 'group-body' }, body));
    return g;
  }

  function statusBanner() {
    if (conn.state === 'unauthorized') {
      return el('div', { class: 'card banner' }, el('b', { text: conn.token ? t('unauthorized') : t('notPaired') }), t('unauthorizedHint'));
    }
    return el('div', { class: 'card banner' }, el('b', { text: t('disconnected') }), t('disconnectedHint'),
      el('div', null, el('button', { class: 'btn sm', type: 'button', text: t('retry'), onclick: () => refreshTree() })));
  }

  function renderList() {
    const root = $('view-list');
    const keep = root.scrollTop;
    root.textContent = '';
    if (!snap) {
      root.append(treeErr || conn.state === 'off' || conn.state === 'unauthorized'
        ? statusBanner() : el('div', { class: 'empty', text: t('loading') }));
      return;
    }
    if (treeErr) root.append(statusBanner());
    const agents = (snap.agents || []).filter((a) => !HIDDEN_ROLES.has(a.Role));
    const secID = secretary && secretary.session;

    if (secID) {
      const a = agentByID(secID) || { ID: secID, State: secretary.state, Name: secretary.agent_name };
      const name = !a.Name || /^(Secretary|General) Bot$/.test(a.Name) ? t('secretary') : a.Name;
      root.append(el('div', { class: 'card secretary' },
        memberRow({ ...a, Name: name, Program: '', Model: '', Doing: a.Doing || t('secretaryHint') },
          secretaryMark())));
    }

    const byProject = new Map();
    const projName = new Map((snap.projects || []).map((p) => [p.ID, p.Name || p.Repo || p.ID]));
    const tasks = new Map((snap.tasks || []).map((x) => [x.ID, x]));
    for (const a of agents) {
      if (a.ID === secID || (a.Role === 'resident' && !a.Task && !a.Project)) continue;
      const pid = a.Project || '';
      if (!byProject.has(pid)) byProject.set(pid, new Map());
      const tid = a.Task || '';
      const m = byProject.get(pid);
      if (!m.has(tid)) m.set(tid, []);
      m.get(tid).push(a);
    }
    if (byProject.size === 0 && !secID) {
      root.append(el('div', { class: 'empty', text: t('noConvs') }));
      return;
    }
    const latest = (list) => list.reduce((x, a) => (a.Since > x ? a.Since : x), '');
    const projects = [...byProject.entries()].sort((x, y) => {
      if (!x[0] !== !y[0]) return x[0] ? -1 : 1;
      return latest([...y[1].values()].flat()) < latest([...x[1].values()].flat()) ? -1 : 1;
    });
    for (const [pid, taskMap] of projects) {
      const cards = [];
      let n = 0;
      const entries = [...taskMap.entries()].sort((x, y) => (latest(y[1]) < latest(x[1]) ? -1 : 1));
      for (const [tid, members] of entries) {
        members.sort((x, y) => (ROLE_ORDER[x.Role] ?? 9) - (ROLE_ORDER[y.Role] ?? 9));
        n += members.length;
        const task = tasks.get(tid);
        const rows = members.map((a) => memberRow(a, a.Role && a.Role !== 'lead' && members.length > 1
          ? el('span', { class: 'role', text: a.Role }) : null));
        cards.push(el('div', { class: 'card task' },
          task && members.length > 1
            ? el('div', { class: 'task-title' }, el('span', { class: 'dot ' + (task.State || 'idle') }), el('span', { text: task.Title || '' }))
            : null,
          rows));
      }
      root.append(group('p:' + pid, pid ? projName.get(pid) || pid : t('other'), n, cards));
    }
    root.scrollTop = keep;
  }

  // ── the agent driving this tab ──
  let activeTab = null; // {id, windowId, title, url}
  let driver = null; // {session, method, at, stopped}
  let driverTimer = null;

  async function currentTab() {
    try {
      const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
      return tab || null;
    } catch (_) {
      return null;
    }
  }

  async function refreshDriver() {
    activeTab = await currentTab();
    if (!activeTab || conn.state === 'unauthorized') {
      driver = null;
    } else {
      try {
        const d = await call('/panel/driver?tab=' + encodeURIComponent(String(activeTab.id)));
        driver = d && d.session ? d : null;
        if (driver && !agentByID(driver.session)) refreshTree();
      } catch (_) {
        driver = null;
      }
    }
    renderDriver();
  }

  let driverDraft = '';
  let driverSig = '';
  function renderDriver() {
    const box = $('driver');
    const focused = box.contains(document.activeElement);
    if (!driver) {
      box.classList.add('hidden');
      box.textContent = '';
      driverSig = '';
      return;
    }
    const cur = agentByID(driver.session) || {};
    const sig = JSON.stringify([driver.session, driver.stopped, Date.now() - Date.parse(driver.at || 0) < 20000,
      cur.Name, cur.State, cur.Doing, cur.Program]);
    if (sig === driverSig) return;
    if (focused && box.dataset.session === driver.session) {
      // Do not rebuild under the person's typing: only the line of what it does.
      const a = agentByID(driver.session);
      const d = box.querySelector('.doing');
      if (d && a) d.textContent = a.Doing || '';
      return;
    }
    const a = agentByID(driver.session) || { ID: driver.session, Name: driver.session.slice(0, 8), State: 'running' };
    const paused = Boolean(driver.stopped);
    const recent = Date.now() - Date.parse(driver.at || 0) < 20000;
    driverSig = sig;
    box.dataset.session = driver.session;
    box.className = 'card driver' + (paused ? ' paused' : '');
    box.textContent = '';
    const input = el('input', { type: 'text', placeholder: t('sendTo'), value: driverDraft,
      oninput: (e) => { driverDraft = e.target.value; },
      onkeydown: (e) => { if (e.key === 'Enter' && !e.isComposing) { e.preventDefault(); sendToDriver(input); } } });
    box.append(...[
      el('div', { class: 'label' }, el('span', { class: 'dot ' + (paused ? 'stopped' : a.State || 'running') }),
        paused ? t('browserPaused') : recent ? t('driving') : t('drivingIdle')),
      el('div', { class: 'who' }, el('span', { class: 'name', text: a.Name || a.Program || a.ID }),
        el('span', { class: 'muted', text: [a.Program, stateLabel(a.State)].filter(Boolean).join(' · ') })),
      a.Doing ? el('div', { class: 'doing', text: a.Doing }) : null,
      el('div', { class: 'row' }, input,
        el('button', { class: 'btn primary sm', type: 'button', text: t('send'), onclick: () => sendToDriver(input) }),
        el('button', { class: 'btn danger sm', type: 'button', text: t('stop'), title: t('stopTurn'),
          onclick: (e) => stopDriver(e.currentTarget) })),
      el('div', { class: 'links' },
        el('button', { class: 'btn ghost sm', type: 'button', text: t('openConv'), onclick: () => openChat(driver.session) }),
        el('button', { class: 'btn ghost sm', type: 'button', text: paused ? t('resumeBrowser') : t('pauseBrowser'),
          onclick: async () => {
            await chrome.runtime.sendMessage({ action: paused ? 'resume_control' : 'stop_control' }).catch(() => {});
            setTimeout(refreshDriver, 300);
          } })),
    ].filter(Boolean));
    box.classList.remove('hidden');
  }

  async function sendToDriver(input) {
    const text = input.value.trim();
    if (!text || !driver) return;
    input.disabled = true;
    try {
      await call('/panel/hub/sessions/' + encodeURIComponent(driver.session) + '/prompt', { method: 'POST', body: { text } });
      input.value = '';
      driverDraft = '';
    } catch (err) {
      input.placeholder = t('failed') + err.message;
    } finally {
      input.disabled = false;
      input.focus();
    }
  }

  async function stopDriver(btn) {
    if (!driver) return;
    btn.disabled = true;
    try {
      await call('/panel/hub/sessions/' + encodeURIComponent(driver.session) + '/cancel', { method: 'POST' });
    } catch (_) {}
    btn.disabled = false;
    refreshTree();
  }

  // A tab an agent just opened is active before the bridge has noted who
  // opened it: look again a moment later.
  let recheck = null;
  function driverSoon() {
    refreshDriver();
    clearTimeout(recheck);
    recheck = setTimeout(refreshDriver, 1200);
  }
  chrome.tabs.onActivated.addListener(driverSoon);
  chrome.tabs.onCreated.addListener(driverSoon);
  chrome.tabs.onUpdated.addListener((id, info) => {
    if (activeTab && id === activeTab.id && (info.url || info.title || info.status === 'complete')) refreshDriver();
  });
  if (chrome.windows && chrome.windows.onFocusChanged) chrome.windows.onFocusChanged.addListener(() => refreshDriver());

  // ── a conversation ──
  const chat = {
    id: '', abort: null, since: 0, busy: false, agentEl: null, agentText: '', tools: new Map(),
    approvals: new Map(), stick: true, backlog: -1, typing: null, renderQueued: false,
  };

  function closeChat() {
    if (chat.abort) chat.abort.abort();
    chat.abort = null;
    chat.id = '';
  }

  async function openChat(id) {
    closeChat();
    Object.assign(chat, { id, since: 0, busy: false, agentEl: null, agentText: '', tools: new Map(), approvals: new Map(), stick: true, backlog: -1, typing: null });
    $('messages').textContent = '';
    $('messages').append(el('div', { class: 'note', text: t('loadingHistory') }));
    show('chat');
    renderChatHead();
    const input = $('composer-input');
    input.placeholder = t('composer');
    input.focus();
    try {
      const meta = await call('/panel/hub/sessions/' + encodeURIComponent(id));
      if (chat.id !== id) return;
      chat.meta = meta;
      chat.busy = ['running', 'starting', 'waiting'].includes(meta && meta.status);
      renderChatHead();
      setBusy(chat.busy);
    } catch (_) {}
    stream(id);
  }

  function renderChatHead() {
    const head = $('chat-head');
    head.textContent = '';
    const a = agentByID(chat.id) || {};
    const m = chat.meta || {};
    const name = secretary && secretary.session === chat.id ? t('secretary') : a.Name || m.name || m.title || m.agent_name || chat.id.slice(0, 8);
    const proj = snap && a.Project && (snap.projects || []).find((p) => p.ID === a.Project);
    $('title').textContent = proj ? proj.Name : t('conversations');
    const state = chat.busy ? 'running' : a.State || 'idle';
    head.append(el('span', { class: 'dot ' + state }),
      el('div', { class: 'name' }, el('div', { text: name }),
        el('div', { class: 'sub', text: [m.agent_name || a.Program, m.model || a.Model].filter(Boolean).join(' · ') })));
  }

  function setBusy(on) {
    chat.busy = on;
    $('chat-stop').classList.toggle('hidden', !on);
    const box = $('messages');
    if (on && !chat.typing) {
      chat.typing = el('div', { class: 'typing' }, el('i'), el('i'), el('i'));
      box.append(chat.typing);
      scrollDown();
    } else if (!on && chat.typing) {
      chat.typing.remove();
      chat.typing = null;
    }
    const dot = $('chat-head').querySelector('.dot');
    if (dot) dot.className = 'dot ' + (on ? 'running' : 'idle');
  }

  function scrollDown(force) {
    const box = $('messages');
    if (force || chat.stick) box.scrollTop = box.scrollHeight;
  }
  $('messages').addEventListener('scroll', () => {
    const box = $('messages');
    chat.stick = box.scrollHeight - box.scrollTop - box.clientHeight < 40;
  });

  function add(node) {
    const box = $('messages');
    if (chat.typing) box.insertBefore(node, chat.typing); else box.append(node);
    scrollDown();
    return node;
  }

  async function stream(id) {
    const ac = new AbortController();
    chat.abort = ac;
    let first = true;
    let delay = 1000;
    while (chat.id === id && !ac.signal.aborted) {
      try {
        const res = await call('/panel/hub/sessions/' + encodeURIComponent(id) + '/events?lean=1&since=' + chat.since,
          { raw: true, signal: ac.signal });
        if (!res.ok) throw new HTTPError(res.status, await res.text());
        if (first) {
          $('messages').textContent = '';
          if (chat.busy) { chat.typing = null; setBusy(true); }
          first = false;
        }
        chat.backlog = Number(res.headers.get('X-Paddock-Backlog') || -1);
        delay = 1000;
        const reader = res.body.getReader();
        const dec = new TextDecoder();
        let buf = '';
        for (;;) {
          const { value, done } = await reader.read();
          if (done) break;
          buf += dec.decode(value, { stream: true });
          let i;
          while ((i = buf.indexOf('\n\n')) >= 0) {
            const block = buf.slice(0, i);
            buf = buf.slice(i + 2);
            const data = block.split('\n').filter((l) => l.startsWith('data:')).map((l) => l.slice(5).trimStart()).join('\n');
            if (!data) continue;
            try { onEvent(JSON.parse(data)); } catch (_) {}
          }
        }
      } catch (err) {
        if (ac.signal.aborted) return;
        if (err.status === 404) {
          $('messages').textContent = '';
          add(el('div', { class: 'note err', text: t('failed') + err.message }));
          return;
        }
      }
      if (chat.id !== id || ac.signal.aborted) return;
      await new Promise((r) => setTimeout(r, delay));
      delay = Math.min(delay * 2, 10000);
    }
  }

  function onEvent(e) {
    if (typeof e.seq === 'number') {
      if (e.seq <= chat.since) return;
      chat.since = e.seq;
    }
    const d = e.data || {};
    switch (e.kind) {
      case 'prompt':
        endAgent();
        if (d.text) userMsg(d.text);
        setBusy(true);
        break;
      case 'update': {
        const u = d.update || {};
        switch (u.sessionUpdate) {
          case 'agent_message_chunk':
            if (u.content && u.content.type === 'text') agentChunk(u.content.text || '');
            break;
          case 'tool_call':
          case 'tool_call_update':
            endAgent();
            toolRow(u);
            break;
        }
        break;
      }
      case 'permission':
        endAgent();
        approvalCard(d);
        break;
      case 'resolved': {
        const card = chat.approvals.get(d.id);
        if (card) {
          card.classList.add('done');
          const acts = card.querySelector('.acts') || card.querySelector('.muted:last-child');
          if (acts) acts.replaceWith(el('div', { class: 'muted', text: t('answered') }));
          for (const x of card.querySelectorAll('.why, .offers')) x.remove();
        }
        break;
      }
      case 'turn_end':
        endAgent();
        setBusy(false);
        if (d.error) add(el('div', { class: 'note err', text: t('turnError') + d.error }));
        else if (d.stop_reason === 'cancelled') add(el('div', { class: 'note', text: t('turnCancelled') }));
        refreshTree();
        break;
      case 'status':
        if (d.status) setBusy(['running', 'starting', 'waiting'].includes(d.status));
        break;
      case 'error':
        add(el('div', { class: 'note err', text: d.message || '' }));
        break;
    }
  }

  // The person's message; a long one (a page attached) folds.
  function userMsg(text) {
    const m = el('div', { class: 'msg user', text });
    const wrap = add(el('div', { class: 'user-wrap' }, m));
    if (text.length > 300 || text.split('\n').length > 6) {
      m.classList.add('clipped');
      const more = el('button', { class: 'more', type: 'button', text: t('showMore') });
      more.addEventListener('click', () => {
        more.textContent = m.classList.toggle('clipped') ? t('showMore') : t('showLess');
      });
      wrap.append(more);
    }
  }

  function agentChunk(text) {
    if (!chat.agentEl) {
      chat.agentEl = add(el('div', { class: 'msg agent' }));
      chat.agentText = '';
    }
    chat.agentText += text;
    if (!chat.renderQueued) {
      chat.renderQueued = true;
      requestAnimationFrame(() => {
        chat.renderQueued = false;
        if (chat.agentEl) {
          renderMarkdown(chat.agentEl, chat.agentText);
          scrollDown();
        }
      });
    }
  }

  function endAgent() {
    if (chat.agentEl) renderMarkdown(chat.agentEl, chat.agentText);
    chat.agentEl = null;
    chat.agentText = '';
  }

  function toolRow(u) {
    const id = u.toolCallId || '';
    let row = chat.tools.get(id);
    if (!row) {
      row = add(el('div', { class: 'tool' }, el('span', { class: 'st' }), el('span', { class: 'ttl' })));
      chat.tools.set(id, row);
    }
    if (u.title) row.querySelector('.ttl').textContent = u.title;
    else if (!row.querySelector('.ttl').textContent) row.querySelector('.ttl').textContent = u.kind || t('tool');
    if (u.status) row.querySelector('.st').className = 'st ' + u.status;
  }

  // The approval card says and does what the app's card does
  // (app/nui/kit approval card): who wants what ("wants to run · title"),
  // the command, Dangerous and Read-only, then Deny (with an optional
  // reason for the agent) at the left and Allow once / Always allow at the
  // right; a dangerous request has no Always allow. A mode request asks
  // for a mode (Deny / Allow); a question shows its choices.
  const stdIDs = new Set(['allow', 'always', 'reject', 'allow_once', 'allow_always', 'reject_once', 'reject_always']);
  const stdKinds = new Set(['allow_once', 'allow_always', 'reject_once', 'reject_always']);
  const modeKeys = { ask: 'modeAsk', edit: 'modeEdits', edits: 'modeEdits', auto: 'modeAuto', bypass: 'modeBypass', plan: 'modePlan' };

  function approvalCard(a) {
    if (!a || !a.id) return;
    const tc = a.tool_call || {};
    const card = el('div', { class: 'card approval msg' + ((a.danger || []).length ? ' danger' : '') });
    const answer = async (body, btn) => {
      const btns = card.querySelectorAll('button');
      for (const b of btns) b.disabled = true;
      try {
        await call('/panel/hub/approvals/' + encodeURIComponent(a.id), { method: 'POST', body });
        const acts = card.querySelector('.acts');
        if (acts) acts.replaceWith(el('div', { class: 'muted', text: t('answering') }));
        for (const x of card.querySelectorAll('.why, .offers')) x.remove();
      } catch (err) {
        for (const b of btns) b.disabled = false;
        if (btn) btn.title = t('failed') + err.message;
      }
    };
    const btn = (label, cls, body) => {
      const b = el('button', { class: 'btn sm' + (cls ? ' ' + cls : ''), type: 'button', text: label });
      b.addEventListener('click', () => answer(body, b));
      return b;
    };

    if (a.type === 'mode' && a.mode_request) {
      const mr = a.mode_request;
      const mode = modeKeys[mr.mode] ? t(modeKeys[mr.mode]) : mr.mode;
      const mins = grantMinutes(mr.duration);
      card.append(el('div', { class: 'head' },
        el('span', { class: 'pill gold', text: mode }),
        el('span', { class: 'ttl', text: mins ? t('apModeAskMin', mode, mins) : t('apAsks') })));
      if (mr.reason) card.append(el('div', { class: 'why-text', text: mr.reason }));
      card.append(el('div', { class: 'acts' },
        denyButton(card, answer),
        el('span', { class: 'grow' }),
        btn(mins ? t('apAllowMin', mins) : t('apAllow'), 'primary', { decision: 'allow_once' })));
      chat.approvals.set(a.id, card);
      add(card);
      return;
    }

    if (a.type === 'question') {
      card.append(el('div', { class: 'head' }, el('span', { class: 'ttl', text: (a.question && a.question.message) || tc.title || '' })));
      const acts = el('div', { class: 'acts wrap' });
      for (const o of a.options || []) {
        const reject = /reject|deny/.test(o.kind || '');
        acts.append(btn(o.name || o.optionId, reject ? '' : 'primary', { decision: o.optionId }));
      }
      card.append(acts);
      chat.approvals.set(a.id, card);
      add(card);
      return;
    }

    let verb = t('apAsks');
    if (a.command && a.read_only) verb = t('apRead');
    else if (a.command) verb = t('apRun');
    else if (a.kind === 'edit' || a.kind === 'delete' || a.kind === 'move') verb = t('apEdit');
    const title = a.title || tc.title || a.tool || tc.kind || '';
    const head = el('div', { class: 'head' }, el('span', { class: 'verb', text: verb }));
    if (!a.command && title) head.append(el('span', { class: 'sep', text: '·' }), el('span', { class: 'ttl', text: title, title }));
    const danger = (a.danger || []).length > 0;
    if (danger) head.append(el('span', { class: 'pill err', text: t('apDanger'), title: t('apDangerTip') }));
    if (a.read_only) head.append(el('span', { class: 'pill', text: t('apReadOnly') }));
    card.append(head);
    if (a.command) card.append(el('pre', { class: 'cmd' }, el('code', { text: a.command })));
    if (a.cwd) card.append(el('div', { class: 'muted dir', text: a.cwd }));
    const acts = el('div', { class: 'acts' }, denyButton(card, answer), el('span', { class: 'grow' }),
      btn(t('apOnce'), 'primary', { decision: 'allow_once' }));
    if (!danger) acts.append(btn(t('apAlways'), '', { decision: 'allow_always' }));
    card.append(acts);
    // The agent's own choices, beyond what the buttons answer.
    const perKind = {};
    for (const o of a.options || []) perKind[o.kind] = (perKind[o.kind] || 0) + 1;
    const own = (a.options || []).filter((o) => !stdIDs.has(o.optionId) && !(stdKinds.has(o.kind) && perKind[o.kind] === 1));
    if (own.length) {
      card.append(el('div', { class: 'offers' }, el('span', { class: 'muted', text: t('apOffers') }),
        own.map((o) => btn(o.name || o.optionId, '', { decision: o.optionId }))));
    }
    chat.approvals.set(a.id, card);
    add(card);
  }

  // grantMinutes reads a mode request's duration ("30m", "2h", minutes;
  // "" or "task" none), as the app does (client.grantMinutes).
  function grantMinutes(d) {
    const s = String(d || '').trim().toLowerCase();
    const m = /^(\d+(?:\.\d+)?)\s*(h|m|min|minutes)?$/.exec(s);
    if (!m) return 0;
    return Math.round(parseFloat(m[1]) * (m[2] === 'h' ? 60 : 1));
  }

  // denyButton is Deny: it opens a box for why (sent to the agent with the
  // denial), as the app's card does.
  function denyButton(card, answer) {
    const b = el('button', { class: 'btn sm', type: 'button', text: t('apDeny'), title: t('apWhy') });
    b.addEventListener('click', () => {
      let box = card.querySelector('.why');
      if (box) { box.remove(); return; }
      const ta = el('textarea', { rows: '2', placeholder: t('apWhy') });
      const send = el('button', { class: 'btn sm danger', type: 'button', text: t('apDeny') });
      ta.addEventListener('input', () => { send.textContent = ta.value.trim() ? t('apDenyTell') : t('apDeny'); });
      send.addEventListener('click', () => answer({ decision: 'reject_once', reason: ta.value.trim() }, send));
      const cancel = el('button', { class: 'btn sm ghost', type: 'button', text: t('apCancel') });
      cancel.addEventListener('click', () => box.remove());
      box = el('div', { class: 'why' }, ta, el('div', { class: 'row' }, el('span', { class: 'grow' }), cancel, send));
      card.append(box);
      ta.focus();
    });
    return b;
  }

  // Light markdown: fenced code, `code`, **bold**, # headings, links. DOM
  // nodes only, never innerHTML.
  function renderMarkdown(target, src) {
    target.textContent = '';
    const parts = src.split(/^```[^\n]*\n?/m);
    parts.forEach((part, i) => {
      if (i % 2 === 1) {
        target.append(el('pre', null, el('code', { text: part.replace(/\n$/, '') })));
        return;
      }
      for (const para of part.split(/\n{2,}/)) {
        if (!para.trim()) continue;
        const p = el('p');
        para.split('\n').forEach((line, j) => {
          if (j > 0) p.append('\n');
          const h = /^#{1,6}\s+(.*)$/.exec(line);
          if (h) { p.append(el('span', { class: 'h' }, inline(h[1]))); return; }
          p.append(...inline(line));
        });
        target.append(p);
      }
    });
  }

  function inline(s) {
    const out = [];
    const re = /(`[^`\n]+`)|(\*\*[^*\n]+\*\*)|\[([^\]\n]+)\]\((https?:\/\/[^)\s]+)\)|(https?:\/\/[^\s<>()]+[^\s<>().,;:!?'"，。！？）])/g;
    let last = 0;
    let m;
    while ((m = re.exec(s))) {
      if (m.index > last) out.push(document.createTextNode(s.slice(last, m.index)));
      if (m[1]) out.push(el('code', { text: m[1].slice(1, -1) }));
      else if (m[2]) out.push(el('b', { text: m[2].slice(2, -2) }));
      else if (m[3]) out.push(link(m[4], m[3]));
      else if (m[5]) out.push(link(m[5], m[5]));
      last = re.lastIndex;
    }
    if (last < s.length) out.push(document.createTextNode(s.slice(last)));
    return out;
  }

  function link(href, text) {
    return el('a', { href, text, target: '_blank', rel: 'noopener noreferrer' });
  }

  // composer
  const input = $('composer-input');
  function grow() {
    input.style.height = 'auto';
    input.style.height = Math.min(input.scrollHeight, 160) + 'px';
  }
  input.addEventListener('input', grow);
  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      $('composer').requestSubmit();
    }
  });
  $('composer').addEventListener('submit', async (e) => {
    e.preventDefault();
    const text = input.value.trim();
    if (!text || !chat.id) return;
    const send = $('chat-send');
    send.disabled = true;
    try {
      await call('/panel/hub/sessions/' + encodeURIComponent(chat.id) + '/prompt', { method: 'POST', body: { text } });
      input.value = '';
      grow();
      chat.stick = true;
    } catch (err) {
      add(el('div', { class: 'note err', text: t('failed') + err.message }));
    } finally {
      send.disabled = false;
      input.focus();
    }
  });
  $('chat-stop').addEventListener('click', async () => {
    if (!chat.id) return;
    $('chat-stop').disabled = true;
    try {
      await call('/panel/hub/sessions/' + encodeURIComponent(chat.id) + '/cancel', { method: 'POST' });
    } catch (err) {
      add(el('div', { class: 'note err', text: t('failed') + err.message }));
    }
    $('chat-stop').disabled = false;
  });

  // ── ＋新建 ──
  async function pageOf(tab) {
    if (!tab || !/^https?:/.test(tab.url || '')) return null;
    const page = { url: tab.url, title: tab.title || '', selection: '', favicon: tab.favIconUrl || '' };
    try {
      const [r] = await chrome.scripting.executeScript({ target: { tabId: tab.id }, func: () => String(window.getSelection() || '') });
      page.selection = (r && r.result ? String(r.result) : '').slice(0, 8000);
    } catch (_) {}
    return page;
  }

  async function openNew() {
    show('new');
    $('title').textContent = t('newConv');
    const root = $('view-new');
    root.textContent = '';
    root.append(el('div', { class: 'empty', text: t('loading') }));
    let opts;
    let page;
    let saved = {};
    try {
      [opts, page, saved] = await Promise.all([
        call('/panel/options'),
        currentTab().then(pageOf),
        chrome.storage.local.get(['panelLastProject', 'panelLastProgram', 'panelLastModel']).catch(() => ({})),
      ]);
    } catch (err) {
      root.textContent = '';
      root.append(statusBanner());
      return;
    }
    if (view !== 'new') return;
    root.textContent = '';
    if (!opts.projects.length || !opts.programs.length) {
      root.append(el('div', { class: 'card banner', text: !opts.projects.length ? t('noProjects') : t('noPrograms') }));
      return;
    }
    const proj = el('select', { class: 'field', id: 'np-project' },
      opts.projects.map((p) => el('option', { value: p.path, text: p.name, title: p.path })));
    if (opts.projects.some((p) => p.path === saved.panelLastProject)) proj.value = saved.panelLastProject;
    const prog = el('select', { class: 'field', id: 'np-program' },
      opts.programs.map((p) => el('option', { value: p.id, text: p.name || p.id })));
    prog.value = opts.programs.some((p) => p.id === saved.panelLastProgram) ? saved.panelLastProgram : opts.program;
    const model = el('select', { class: 'field', id: 'np-model' });
    const fillModels = (keep) => {
      const p = opts.programs.find((x) => x.id === prog.value) || { models: [] };
      model.textContent = '';
      model.append(el('option', { value: '', text: p.model ? t('modelDefaultOf', p.model) : t('modelDefault') }));
      for (const m of p.models) model.append(el('option', { value: m.id, text: m.pool ? m.id + ' · ' + t('pool') : m.id }));
      if (keep && p.models.some((m) => m.id === keep)) model.value = keep;
    };
    fillModels(saved.panelLastModel);
    prog.addEventListener('change', () => fillModels(''));
    const prompt = el('textarea', { class: 'field', id: 'np-prompt', placeholder: t('promptPh'), rows: '4' });
    const attach = el('input', { type: 'checkbox', checked: Boolean(page) });
    attach.checked = Boolean(page);
    attach.disabled = !page;
    const err = el('div', { class: 'err' });
    const start = el('button', { class: 'btn primary', type: 'submit', text: t('start') });
    const pageCard = el('label', { class: 'card page' },
      page && page.favicon && /^https?:|^data:image\//.test(page.favicon) ? el('img', { class: 'fav', src: page.favicon, alt: '' }) : null,
      el('div', { class: 'info' },
        el('div', { class: 'ptitle', text: page ? t('attachPage') + (page.title ? ' · ' + page.title : '') : t('noPage') }),
        page ? el('div', { class: 'purl', text: page.url }) : null,
        page && page.selection ? el('div', { class: 'psel', text: t('attachSel', page.selection.length) }) : null),
      el('span', { class: 'switch' }, attach, el('span')));
    const form = el('form', { class: 'form' },
      el('div', null, el('label', { class: 'lbl', for: 'np-project', text: t('project') }), proj),
      el('div', null, el('label', { class: 'lbl', for: 'np-program', text: t('program') }), prog),
      el('div', null, el('label', { class: 'lbl', for: 'np-model', text: t('model') }), model),
      el('div', null, el('label', { class: 'lbl', for: 'np-prompt', text: t('prompt') }), prompt),
      pageCard, err, el('div', { class: 'actions' }, start));
    prompt.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); form.requestSubmit(); }
    });
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      err.textContent = '';
      start.disabled = true;
      start.textContent = t('starting2');
      chrome.storage.local.set({ panelLastProject: proj.value, panelLastProgram: prog.value, panelLastModel: model.value }).catch(() => {});
      try {
        const body = { project: proj.value, program: prog.value, model: model.value, prompt: prompt.value, lang };
        if (attach.checked && page) body.page = { url: page.url, title: page.title, selection: page.selection };
        const r = await call('/panel/new', { method: 'POST', body });
        refreshTree();
        openChat(r.session);
      } catch (ex) {
        err.textContent = t('failed') + ex.message;
        start.disabled = false;
        start.textContent = t('start');
      }
    });
    root.append(form);
    prompt.focus();
  }

  // ── polling: only while the panel is seen ──
  let treeTimer = null;
  function poll() {
    clearInterval(treeTimer);
    clearInterval(driverTimer);
    if (document.visibilityState !== 'visible') return;
    treeTimer = setInterval(() => { if (view === 'list' || driver) refreshTree(); }, 3000);
    driverTimer = setInterval(refreshDriver, 3000);
  }
  document.addEventListener('visibilitychange', () => {
    poll();
    if (document.visibilityState === 'visible') { refreshTree(); refreshDriver(); }
  });

  (async () => {
    await loadConfig();
    renderList();
    await refreshTree();
    refreshDriver();
    poll();
  })();
})();
