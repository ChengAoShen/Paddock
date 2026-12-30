// Paddock's Chrome extension — MV3 Background Service Worker
// Invariants:
//   1. Strictly scopes agent visibility & chrome.debugger commands to tabs
//      inside Paddock's tab groups (never touches user tabs outside): one group
//      a conversation, named after it, and "Paddock" for the tabs the person
//      added for any agent. The bridge keeps a conversation to its own.
//   2. Clicking Stop (in-page, in popup, or from Paddock) immediately detaches
//      chrome.debugger on every controlled tab and flips the groups to grey.
//   3. Authenticates to Paddock's loopback bridge using the local pairing token:
//      the one in config.json when Paddock materializes the extension (an
//      unpacked copy), else the one a pairing code got (a copy from the Chrome
//      Web Store: the popup's "Pair with Paddock", kept in storage).
//   4. Lets the service worker sleep. It never pings. While paired it has one
//      alarm, every CHECKIN_MINUTES: it asks the bridge one cheap question
//      (GET /ext/checkin: is there work?) and opens its socket only when the
//      answer is yes (an agent waits for it, agents drove tabs lately, or a
//      Resume waits); otherwise it goes back to sleep. A tab event asks too,
//      at most once a wake. The socket stays only while the Hub sends it
//      traffic (the Hub pings while agents drive tabs). With the Hub down a
//      check-in fails at once and nothing retries before the next alarm; the
//      socket's tries back off to minutes, and start over on a user action.

const SHARED_TITLE = 'Paddock';
const SHARED_TITLE_OLD = 'Paddock (Stopped)'; // before 0.0.31
const NO_GROUP = chrome.tabGroups.TAB_GROUP_ID_NONE;
const CHECKIN_ALARM = 'paddock-bridge-checkin';
const CHECKIN_MINUTES = 1; // extwake.go: extCheckinPeriod
const CHECKIN_TIMEOUT = 5000;
const OLD_KEEPALIVE_ALARM = 'paddock-bridge-keepalive'; // before 0.0.22: every 30 s
const RETRY_FIRST = 5000;
const RETRY_MAX = 5 * 60 * 1000;

let bridgeConfig = { bridgeUrl: 'ws://127.0.0.1:10333/ext/ws', token: '' };
let ws = null;
let connected = false;
let stopped = false;
let plain = false; // no border on the pages: the setting in Paddock
// groups are Paddock's tab groups by the conversation they belong to ('' the
// shared one): {id, title}.
let groups = {};
const attachedTabs = new Set();
const attaching = new Map(); // tab id -> the attach under way
const lanes = new Map(); // tab id -> its last command sent: they go in order
let reconnectTimer = null;
let lastActAt = 0;
let lastActTabId = null;
let checkinAt = 0; // this wake's last check-in

// The pairing token is for this extension's own pages and worker only: if it
// is ever kept in storage, content scripts must not be able to read it.
try {
  chrome.storage.local.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' });
} catch (_) {}

// loadConfig reads the bridge's address and token: what a pairing code
// stored, then config.json over it (an unpacked copy Paddock wrote is
// always its own Paddock's).
async function loadConfig() {
  try {
    const stored = await chrome.storage.local.get(['bridgeUrl', 'token', 'groups', 'paddockGroupId', 'stopped', 'plain']);
    if (stored.bridgeUrl) bridgeConfig.bridgeUrl = stored.bridgeUrl;
    if (stored.token) bridgeConfig.token = stored.token;
    if (stored.groups && !Object.keys(groups).length) groups = stored.groups;
    if (typeof stored.paddockGroupId === 'number' && !groups['']) groups[''] = { id: stored.paddockGroupId, title: SHARED_TITLE };
    if (typeof stored.stopped === 'boolean') stopped = stored.stopped;
    if (typeof stored.plain === 'boolean') plain = stored.plain;
  } catch (_) {}
  try {
    const res = await fetch(chrome.runtime.getURL('config.json'));
    if (res.ok) {
      const cfg = await res.json();
      if (cfg && cfg.bridgeUrl) bridgeConfig = { bridgeUrl: cfg.bridgeUrl, token: cfg.token || '' };
    }
  } catch (_) {}
}

async function keepGroups() {
  try {
    await chrome.storage.local.set({ groups });
    await chrome.storage.local.remove('paddockGroupId');
  } catch (_) {}
}

// ownedGroups is whose each of Paddock's groups is: group id -> conversation.
// Chrome gives groups new ids when it restarts; they are known by title then.
let loading = null; // the groups kept, read once a wake
async function ownedGroups() {
  await (loading || (loading = loadConfig()));
  let live = [];
  try {
    live = await chrome.tabGroups.query({});
  } catch (_) {}
  const out = new Map();
  let changed = false;
  for (const [owner, g] of Object.entries(groups)) {
    if (live.some((l) => l.id === g.id)) out.set(g.id, owner);
  }
  const lost = Object.entries(groups).filter(([, g]) => !out.has(g.id));
  if (!groups['']) lost.push(['', { id: NO_GROUP, title: SHARED_TITLE }]);
  for (const [owner, g] of lost) {
    const same = live.find((l) => !out.has(l.id) && (l.title === g.title || (!owner && l.title === SHARED_TITLE_OLD)));
    if (same) {
      groups[owner] = { id: same.id, title: g.title };
      out.set(same.id, owner);
      changed = true;
      continue;
    }
    if (g.id === NO_GROUP) continue;
    try {
      await chrome.tabGroups.get(g.id); // made since the list was read
      out.set(g.id, owner);
    } catch (_) {
      if (groups[owner] === g) delete groups[owner];
      changed = true;
    }
  }
  if (changed) keepGroups();
  return out;
}

function knownGroup(id) {
  return id !== NO_GROUP && Object.values(groups).some((g) => g.id === id);
}

// targetIds maps tab ids to their CDP target ids: Playwright knows a page
// by its target id (the bridge says it for the tab), the extension asks
// Chrome by the tab id. Reading them attaches nothing.
async function targetIds() {
  const ids = new Map();
  try {
    for (const t of await chrome.debugger.getTargets()) {
      if (t.type === 'page' && typeof t.tabId === 'number') ids.set(t.tabId, t.id);
    }
  } catch (_) {}
  return ids;
}

function tabInfo(t, ids, url, owner) {
  const info = { id: String(t.id), title: t.title || '', url: t.url || url || '', active: Boolean(t.active) };
  const target = ids && ids.get(t.id);
  if (target) info.targetId = target;
  if (owner) info.owner = owner;
  return info;
}

async function listGroupTabs() {
  const own = await ownedGroups();
  if (!own.size) return [];
  const [tabs, ids] = await Promise.all([chrome.tabs.query({}), targetIds()]);
  return tabs.filter((t) => own.has(t.groupId)).map((t) => tabInfo(t, ids, '', own.get(t.groupId)));
}

async function isTabInGroup(tabId) {
  try {
    const [own, tab] = await Promise.all([ownedGroups(), chrome.tabs.get(tabId)]);
    return Boolean(tab) && own.has(tab.groupId);
  } catch (_) {
    return false;
  }
}

async function updateGroupVisual() {
  const own = await ownedGroups();
  for (const [id, owner] of own) {
    try {
      await chrome.tabGroups.update(id, { title: groups[owner] ? groups[owner].title : SHARED_TITLE, color: stopped ? 'grey' : 'blue' });
    } catch (_) {}
  }
}

async function ensureContentInjected(tabId) {
  try {
    const tab = await chrome.tabs.get(tabId);
    if (!tab || !tab.url || (!tab.url.startsWith('http://') && !tab.url.startsWith('https://'))) {
      return;
    }
    await chrome.scripting.executeScript({ target: { tabId }, files: ['content.js'] });
  } catch (_) {}
}

// putInGroup puts a tab in the group of a conversation ('' the shared one),
// made or renamed as needed; one at a time, so that two tabs opened at once
// share one group.
let grouping = Promise.resolve();
function putInGroup(tabId, owner, title) {
  const run = async () => {
    await ownedGroups();
    const g = groups[owner];
    if (g) {
      await chrome.tabs.group({ groupId: g.id, tabIds: [tabId] });
      if (title) g.title = title;
    } else {
      const id = await chrome.tabs.group({ tabIds: [tabId] });
      groups[owner] = { id, title: title || SHARED_TITLE };
    }
    await keepGroups();
    await updateGroupVisual();
  };
  const p = grouping.then(run);
  grouping = p.catch(() => {});
  return p;
}

async function addTabToGroup(tabId, owner, title) {
  await putInGroup(tabId, owner || '', title);
  // Not waited for: a page still loading takes the script only once loaded.
  ensureContentInjected(tabId).then(() => notifyContentState(tabId, true, stopped));
  try {
    const t = await chrome.tabs.get(tabId);
    if (t) sendBridge({ type: 'tab_created', tab: tabInfo(t, await targetIds(), '', owner) });
  } catch (_) {}
  pushTabsSnapshot();
}

async function removeTabFromGroup(tabId) {
  await detachTab(tabId);
  try {
    await chrome.tabs.ungroup([tabId]);
  } catch (_) {}
  notifyContentState(tabId, false, false);
  sendBridge({ type: 'tab_removed', tabId: String(tabId) });
  pushTabsSnapshot();
}

// ensureAttached attaches the debugger to a tab, once however many commands
// come together. A worker that slept lost attachedTabs while Chrome kept the
// debugger on: Chrome then says another one is attached. It is ours; it is let
// go and attached afresh, so that what the last client enabled is off.
function ensureAttached(tabId) {
  if (attachedTabs.has(tabId)) return Promise.resolve();
  let p = attaching.get(tabId);
  if (!p) {
    p = (async () => {
      try {
        await chrome.debugger.attach({ tabId }, '1.3');
      } catch (err) {
        try {
          await chrome.debugger.detach({ tabId });
        } catch (_) {
          throw err; // not ours: another extension's
        }
        await chrome.debugger.attach({ tabId }, '1.3');
      }
      attachedTabs.add(tabId);
      ensureContentInjected(tabId).then(() => notifyContentState(tabId, true, stopped));
    })().finally(() => attaching.delete(tabId));
    attaching.set(tabId, p);
  }
  return p;
}

// inLane runs fn after the tab's commands before it were sent.
function inLane(tabId, fn) {
  const p = (lanes.get(tabId) || Promise.resolve()).then(fn);
  lanes.set(tabId, p.catch(() => {}));
  return p;
}

async function detachTab(tabId) {
  if (!attachedTabs.has(tabId)) return;
  attachedTabs.delete(tabId);
  try {
    await chrome.debugger.detach({ tabId });
  } catch (_) {}
}

async function detachAll() {
  const ids = Array.from(attachedTabs);
  attachedTabs.clear();
  for (const tabId of ids) {
    try {
      await chrome.debugger.detach({ tabId });
    } catch (_) {}
  }
}

function notifyContentState(tabId, active, isStopped) {
  chrome.tabs.sendMessage(tabId, { type: 'paddock_overlay', active: active && !plain, stopped: isStopped }).catch(() => {});
}

async function notifyAllGroupTabs() {
  const tabs = await listGroupTabs();
  for (const t of tabs) {
    const id = Number(t.id);
    // Not one after another: a hung page takes no script.
    ensureContentInjected(id).then(() => notifyContentState(id, true, stopped));
  }
}

async function stopControl(notifyBridge) {
  stopped = true;
  if (notifyBridge) sendBridge({ type: 'user_stopped' }); // first: a hung page holds up the rest
  try {
    await chrome.storage.local.set({ stopped: true });
  } catch (_) {}
  await detachAll();
  await updateGroupVisual();
  await notifyAllGroupTabs();
}

async function resumeControl(notifyBridge) {
  stopped = false;
  if (notifyBridge) sendBridge({ type: 'user_resumed' });
  try {
    await chrome.storage.local.set({ stopped: false });
  } catch (_) {}
  await updateGroupVisual();
  await notifyAllGroupTabs();
}

function sendBridge(msg) {
  if (ws && ws.readyState === WebSocket.OPEN) {
    ws.send(JSON.stringify(msg));
  }
}

async function pushTabsSnapshot() {
  if (!connected) return;
  const tabs = await listGroupTabs();
  sendBridge({ type: 'tabs', tabs, stopped });
}

async function handleBridgeMessage(msg) {
  switch (msg.type) {
    case 'ping':
      sendBridge({ type: 'pong' });
      return;
    case 'list_tabs': {
      const tabs = await listGroupTabs();
      sendBridge({ type: 'list_tabs_result', reqId: msg.reqId, tabs, stopped });
      return;
    }
    case 'new_tab': {
      if (stopped) {
        sendBridge({ type: 'new_tab_result', reqId: msg.reqId, error: 'Browser control is stopped by the user' });
        return;
      }
      try {
        const tab = await chrome.tabs.create({ url: msg.url || 'about:blank', active: true });
        await addTabToGroup(tab.id, msg.owner || '', msg.group || '');
        sendBridge({
          type: 'new_tab_result',
          reqId: msg.reqId,
          tab: { ...tabInfo(tab, await targetIds(), msg.url || 'about:blank', msg.owner), active: true },
        });
      } catch (err) {
        sendBridge({ type: 'new_tab_result', reqId: msg.reqId, error: String(err) });
      }
      return;
    }
    case 'claim':
      // A conversation works on a shared tab: the tab goes to its group.
      if (await isTabInGroup(Number(msg.tabId))) await putInGroup(Number(msg.tabId), msg.owner || '', msg.group || '');
      return;
    case 'activate_tab': {
      const tabId = Number(msg.tabId);
      if (stopped) {
        sendBridge({ type: 'activate_result', reqId: msg.reqId, error: 'Browser control was stopped by the user' });
        return;
      }
      if (!(await isTabInGroup(tabId))) {
        sendBridge({ type: 'activate_result', reqId: msg.reqId, error: 'Tab is not in a Paddock tab group' });
        return;
      }
      try {
        const tab = await chrome.tabs.update(tabId, { active: true });
        if (tab && tab.windowId) await chrome.windows.update(tab.windowId, { focused: true });
        sendBridge({ type: 'activate_result', reqId: msg.reqId, ok: true });
      } catch (err) {
        sendBridge({ type: 'activate_result', reqId: msg.reqId, error: String(err) });
      }
      return;
    }
    case 'close_tab': {
      const tabId = Number(msg.tabId);
      if (stopped) {
        sendBridge({ type: 'close_result', reqId: msg.reqId, error: 'Browser control was stopped by the user' });
        return;
      }
      if (!(await isTabInGroup(tabId))) {
        sendBridge({ type: 'close_result', reqId: msg.reqId, error: 'Tab is not in a Paddock tab group' });
        return;
      }
      try {
        await detachTab(tabId);
        await chrome.tabs.remove(tabId);
        sendBridge({ type: 'close_result', reqId: msg.reqId, ok: true });
      } catch (err) {
        sendBridge({ type: 'close_result', reqId: msg.reqId, error: String(err) });
      }
      return;
    }
    case 'cdp': {
      const tabId = Number(msg.tabId);
      lastActAt = Date.now();
      lastActTabId = tabId;
      if (stopped) {
        sendBridge({ type: 'cdp_result', reqId: msg.reqId, error: 'Browser control was stopped by the user' });
        return;
      }
      try {
        // Sent in the order they came; one that Chrome is slow to answer (a
        // page showing a dialog) does not hold up the next.
        const sent = await inLane(tabId, async () => {
          if (!(await isTabInGroup(tabId))) throw new Error('Tab is not in a Paddock tab group');
          await ensureAttached(tabId);
          // A child session (an out-of-process iframe) is the tab's
          // debugger's too: Chrome takes it next to the tab id.
          const target = msg.sessionId ? { tabId, sessionId: msg.sessionId } : { tabId };
          return { answer: chrome.debugger.sendCommand(target, msg.method, msg.params || {}) };
        });
        const result = await sent.answer;
        sendBridge({ type: 'cdp_result', reqId: msg.reqId, result: result || {} });
      } catch (err) {
        sendBridge({ type: 'cdp_result', reqId: msg.reqId, error: err && err.message ? err.message : String(err) });
      }
      return;
    }
    case 'detach':
      // The last agent on this tab went: the next one starts it afresh
      // (its Runtime.enable reports the page's contexts again).
      await inLane(Number(msg.tabId), () => detachTab(Number(msg.tabId)));
      return;
    case 'stop':
      await stopControl(false);
      return;
    case 'resume':
      await resumeControl(false);
      return;
    case 'overlay':
      if (plain === Boolean(msg.off)) return;
      plain = Boolean(msg.off);
      chrome.storage.local.set({ plain }).catch(() => {});
      await notifyAllGroupTabs();
      return;
    case 'ripple': {
      const tabId = Number(msg.tabId);
      if (await isTabInGroup(tabId)) {
        chrome.tabs.sendMessage(tabId, { type: 'paddock_ripple', x: msg.x || 0, y: msg.y || 0 }).catch(() => {});
      }
      return;
    }
  }
}

// The retry state outlives the worker (it sleeps between wakes): when the
// next try is due and how long the wait after a failure is.
async function retryState() {
  try {
    const st = await chrome.storage.session.get(['retryAt', 'retryDelay']);
    return { at: st.retryAt || 0, delay: st.retryDelay || 0 };
  } catch (_) {
    return { at: 0, delay: 0 };
  }
}

async function setRetry(at, delay) {
  try {
    await chrome.storage.session.set({ retryAt: at, retryDelay: delay });
  } catch (_) {}
}

// failed backs off: 5 s, doubled up to 5 minutes. A retry is timed only
// while the worker would be awake anyway; a longer wait is kept for the
// next wake.
async function failed() {
  const st = await retryState();
  const delay = st.delay ? Math.min(st.delay * 2, RETRY_MAX) : RETRY_FIRST;
  await setRetry(Date.now() + delay, delay);
  if (delay < 25000 && !reconnectTimer) {
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      connectBridge();
    }, delay);
  }
}

// ensureCheckinAlarm keeps the one check-in alarm while paired (a token),
// and none before. Chrome may drop alarms when it restarts: every wake,
// install and start makes sure it is there.
async function ensureCheckinAlarm() {
  await loadConfig();
  try {
    if (!bridgeConfig.token) {
      await chrome.alarms.clear(CHECKIN_ALARM);
      return;
    }
    const a = await chrome.alarms.get(CHECKIN_ALARM);
    if (!a || a.periodInMinutes !== CHECKIN_MINUTES) {
      await chrome.alarms.create(CHECKIN_ALARM, { periodInMinutes: CHECKIN_MINUTES });
    }
  } catch (_) {}
}

// checkinUrl is the bridge's check-in address, from its socket's.
function checkinUrl() {
  try {
    const u = new URL(bridgeConfig.bridgeUrl);
    u.protocol = u.protocol === 'wss:' ? 'https:' : 'http:';
    u.pathname = '/ext/checkin';
    u.search = '?token=' + encodeURIComponent(bridgeConfig.token) + '&v=' + chrome.runtime.getManifest().version;
    return u.toString();
  } catch (_) {
    return '';
  }
}

// checkin asks the Hub whether there is work, and connects only when there
// is. One request, at most once in 20 s of a wake; a Hub that is down fails
// it at once and nothing retries before the next alarm.
async function checkin() {
  if (connected || (ws && ws.readyState === WebSocket.CONNECTING)) return;
  if (Date.now() - checkinAt < 20000) return;
  checkinAt = Date.now();
  await loadConfig();
  if (!bridgeConfig.token) return;
  const url = checkinUrl();
  if (!url) return;
  const ctl = new AbortController();
  const t = setTimeout(() => ctl.abort(), CHECKIN_TIMEOUT);
  try {
    const res = await fetch(url, { cache: 'no-store', signal: ctl.signal });
    if (!res.ok) return;
    const ans = await res.json();
    if (ans && ans.work) connectBridge(true);
  } catch (_) {
    // the Hub is not running: ask again at the next alarm
  } finally {
    clearTimeout(t);
  }
}

// connectBridge connects unless connected; force (a user action, Chrome
// starting, an install) skips the back-off.
async function connectBridge(force) {
  if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) return;
  if (force) {
    await setRetry(0, 0);
  } else if ((await retryState()).at > Date.now()) {
    return;
  }
  await loadConfig();
  // Not paired yet (a copy from the store before its code): the bridge
  // refuses a socket without the token, so there is nothing to try.
  if (!bridgeConfig.bridgeUrl || !bridgeConfig.token) return;
  if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) return;
  const sep = bridgeConfig.bridgeUrl.includes('?') ? '&' : '?';
  const url = `${bridgeConfig.bridgeUrl}${sep}token=${encodeURIComponent(bridgeConfig.token)}`;
  let sock;
  try {
    sock = new WebSocket(url);
  } catch (_) {
    failed();
    return;
  }
  ws = sock;
  let opened = false;
  ws.onopen = () => {
    opened = true;
    connected = true;
    setRetry(0, 0);
    sendBridge({ type: 'hello', ordered: true, version: chrome.runtime.getManifest().version });
    pushTabsSnapshot();
    notifyAllGroupTabs();
  };
  ws.onmessage = (ev) => {
    try {
      handleBridgeMessage(JSON.parse(ev.data));
    } catch (_) {}
  };
  ws.onclose = () => {
    if (ws !== sock) return; // an old connection, closed for a new one (pairing)
    connected = false;
    ws = null;
    detachAll(); // the bridge drops its clients too: each starts afresh
    // A connection that worked and ended (the Hub stopped, or the worker
    // is going to sleep) waits for the next wake; one that never opened
    // backs off.
    if (!opened) failed();
  };
  ws.onerror = () => {
    try { sock.close(); } catch (_) {}
  };
}

chrome.debugger.onEvent.addListener((source, method, params) => {
  if (source && typeof source.tabId === 'number') {
    const ev = { type: 'cdp_event', tabId: String(source.tabId), method, params: params || {} };
    if (source.sessionId) ev.sessionId = source.sessionId; // from a child session
    sendBridge(ev);
  }
});

// Cancel in Chrome's "started debugging this browser" bar is the person's
// Stop: without it the agent's next step would attach again.
function detached(source, reason) {
  if (source && typeof source.tabId === 'number') {
    const ours = attachedTabs.delete(source.tabId);
    if (ours && reason === 'canceled_by_user' && !stopped) stopControl(true);
  }
}
chrome.debugger.onDetach.addListener(detached);

chrome.tabs.onUpdated.addListener((tabId, changeInfo, tab) => {
  checkin();
  if (knownGroup(tab.groupId)) {
    if (changeInfo.status === 'complete') {
      ensureContentInjected(tabId).then(() => notifyContentState(tabId, true, stopped));
    }
    if (changeInfo.title || changeInfo.url || changeInfo.status === 'complete') {
      pushTabsSnapshot();
    }
  }
});

chrome.tabs.onRemoved.addListener((tabId) => {
  lanes.delete(tabId);
  const wasTracked = attachedTabs.delete(tabId);
  if (wasTracked || Object.keys(groups).length) {
    sendBridge({ type: 'tab_removed', tabId: String(tabId) });
  }
  pushTabsSnapshot();
});

chrome.runtime.onMessage.addListener((msg, sender, sendResponse) => {
  (async () => {
    // The popup or side panel: a person is here, try now.
    if (!connected && msg && msg.action !== 'paired') connectBridge(true);
    switch (msg && msg.action) {
      case 'get_status': {
        const tabs = await listGroupTabs();
        const [activeTab] = await chrome.tabs.query({ active: true, currentWindow: true });
        const inGroup = activeTab ? await isTabInGroup(activeTab.id) : false;
        let acting = false;
        let actingTitle = '';
        if (connected && !stopped && lastActTabId !== null && Date.now() - lastActAt < 6000) {
          try {
            const t = await chrome.tabs.get(lastActTabId);
            actingTitle = (t && t.title) || '';
            acting = true;
          } catch (_) {}
        }
        sendResponse({
          acting,
          actingTitle,
          connected,
          stopped,
          groupTabCount: tabs.length,
          currentTabId: activeTab ? activeTab.id : null,
          currentTabTitle: activeTab ? activeTab.title : '',
          currentTabInGroup: inGroup,
        });
        return;
      }
      case 'add_current_tab': {
        const [activeTab] = await chrome.tabs.query({ active: true, currentWindow: true });
        if (activeTab) await addTabToGroup(activeTab.id);
        sendResponse({ ok: true });
        return;
      }
      case 'remove_current_tab': {
        const [activeTab] = await chrome.tabs.query({ active: true, currentWindow: true });
        if (activeTab) await removeTabFromGroup(activeTab.id);
        sendResponse({ ok: true });
        return;
      }
      case 'paired': {
        // The popup stored a new address and token: connect with them.
        if (ws) {
          try { ws.close(); } catch (_) {}
          ws = null;
        }
        await connectBridge(true);
        ensureCheckinAlarm();
        sendResponse({ ok: true });
        return;
      }
      case 'stop_control':
        await stopControl(true);
        sendResponse({ ok: true });
        return;
      case 'resume_control':
        await resumeControl(true);
        sendResponse({ ok: true });
        return;
      default:
        sendResponse({ ok: false });
    }
  })();
  return true;
});

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm && alarm.name === CHECKIN_ALARM) checkin();
});

chrome.runtime.onInstalled.addListener(() => {
  try { chrome.alarms.clear(OLD_KEEPALIVE_ALARM); } catch (_) {}
  ensureCheckinAlarm();
  connectBridge(true);
});

chrome.runtime.onStartup.addListener(() => {
  ensureCheckinAlarm();
  checkin();
});

// Every wake runs this: keep the alarm, and ask whether there is work.
ensureCheckinAlarm();
checkin();
