// Paddock's Chrome extension — MV3 Background Service Worker
// Invariants:
//   1. Strictly scopes agent visibility & chrome.debugger commands to tabs
//      inside the dedicated "Paddock" tab group (never touches user tabs outside).
//   2. Clicking Stop (in-page, in popup, or from Paddock) immediately detaches
//      chrome.debugger on every controlled tab and flips the group to grey.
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

const GROUP_TITLE_ACTIVE = 'Paddock';
const GROUP_TITLE_STOPPED = 'Paddock (Stopped)';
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
let paddockGroupId = chrome.tabGroups.TAB_GROUP_ID_NONE;
const attachedTabs = new Set();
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
    const stored = await chrome.storage.local.get(['bridgeUrl', 'token', 'paddockGroupId', 'stopped']);
    if (stored.bridgeUrl) bridgeConfig.bridgeUrl = stored.bridgeUrl;
    if (stored.token) bridgeConfig.token = stored.token;
    if (typeof stored.paddockGroupId === 'number') paddockGroupId = stored.paddockGroupId;
    if (typeof stored.stopped === 'boolean') stopped = stored.stopped;
  } catch (_) {}
  try {
    const res = await fetch(chrome.runtime.getURL('config.json'));
    if (res.ok) {
      const cfg = await res.json();
      if (cfg && cfg.bridgeUrl) bridgeConfig = { bridgeUrl: cfg.bridgeUrl, token: cfg.token || '' };
    }
  } catch (_) {}
}

async function persistGroupId(id) {
  paddockGroupId = id;
  try {
    await chrome.storage.local.set({ paddockGroupId: id });
  } catch (_) {}
}

async function resolveGroupId() {
  if (paddockGroupId !== chrome.tabGroups.TAB_GROUP_ID_NONE) {
    try {
      const g = await chrome.tabGroups.get(paddockGroupId);
      if (g) return g.id;
    } catch (_) {
      await persistGroupId(chrome.tabGroups.TAB_GROUP_ID_NONE);
    }
  }
  try {
    const groups = await chrome.tabGroups.query({});
    for (const g of groups) {
      if (g.title === GROUP_TITLE_ACTIVE || g.title === GROUP_TITLE_STOPPED) {
        await persistGroupId(g.id);
        return g.id;
      }
    }
  } catch (_) {}
  return chrome.tabGroups.TAB_GROUP_ID_NONE;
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

function tabInfo(t, ids, url) {
  const info = { id: String(t.id), title: t.title || '', url: t.url || url || '', active: Boolean(t.active) };
  const target = ids && ids.get(t.id);
  if (target) info.targetId = target;
  return info;
}

async function listGroupTabs() {
  const gid = await resolveGroupId();
  if (gid === chrome.tabGroups.TAB_GROUP_ID_NONE) return [];
  const [tabs, ids] = await Promise.all([chrome.tabs.query({ groupId: gid }), targetIds()]);
  return tabs.map((t) => tabInfo(t, ids));
}

async function isTabInGroup(tabId) {
  const gid = await resolveGroupId();
  if (gid === chrome.tabGroups.TAB_GROUP_ID_NONE) return false;
  try {
    const tab = await chrome.tabs.get(tabId);
    return tab && tab.groupId === gid;
  } catch (_) {
    return false;
  }
}

async function updateGroupVisual() {
  const gid = await resolveGroupId();
  if (gid === chrome.tabGroups.TAB_GROUP_ID_NONE) return;
  try {
    await chrome.tabGroups.update(gid, {
      title: stopped ? GROUP_TITLE_STOPPED : GROUP_TITLE_ACTIVE,
      color: stopped ? 'grey' : 'blue',
    });
  } catch (_) {}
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

async function addTabToGroup(tabId) {
  let gid = await resolveGroupId();
  if (gid === chrome.tabGroups.TAB_GROUP_ID_NONE) {
    gid = await chrome.tabs.group({ tabIds: [tabId] });
    await persistGroupId(gid);
  } else {
    await chrome.tabs.group({ groupId: gid, tabIds: [tabId] });
  }
  await updateGroupVisual();
  await ensureContentInjected(tabId);
  notifyContentState(tabId, true, stopped);
  try {
    const t = await chrome.tabs.get(tabId);
    if (t) sendBridge({ type: 'tab_created', tab: tabInfo(t, await targetIds()) });
  } catch (_) {}
  pushTabsSnapshot();
  return gid;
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

async function ensureAttached(tabId) {
  if (attachedTabs.has(tabId)) return;
  await chrome.debugger.attach({ tabId }, '1.3');
  attachedTabs.add(tabId);
  await ensureContentInjected(tabId);
  notifyContentState(tabId, true, stopped);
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
  chrome.tabs.sendMessage(tabId, { type: 'paddock_overlay', active, stopped: isStopped }).catch(() => {});
}

async function notifyAllGroupTabs() {
  const tabs = await listGroupTabs();
  for (const t of tabs) {
    const id = Number(t.id);
    await ensureContentInjected(id);
    notifyContentState(id, true, stopped);
  }
}

async function stopControl(notifyBridge) {
  stopped = true;
  try {
    await chrome.storage.local.set({ stopped: true });
  } catch (_) {}
  await detachAll();
  await updateGroupVisual();
  await notifyAllGroupTabs();
  if (notifyBridge) sendBridge({ type: 'user_stopped' });
}

async function resumeControl(notifyBridge) {
  stopped = false;
  try {
    await chrome.storage.local.set({ stopped: false });
  } catch (_) {}
  await updateGroupVisual();
  await notifyAllGroupTabs();
  if (notifyBridge) sendBridge({ type: 'user_resumed' });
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
        await addTabToGroup(tab.id);
        sendBridge({
          type: 'new_tab_result',
          reqId: msg.reqId,
          tab: { ...tabInfo(tab, await targetIds(), msg.url || 'about:blank'), active: true },
        });
      } catch (err) {
        sendBridge({ type: 'new_tab_result', reqId: msg.reqId, error: String(err) });
      }
      return;
    }
    case 'activate_tab': {
      const tabId = Number(msg.tabId);
      if (stopped) {
        sendBridge({ type: 'activate_result', reqId: msg.reqId, error: 'Browser control was stopped by the user' });
        return;
      }
      if (!(await isTabInGroup(tabId))) {
        sendBridge({ type: 'activate_result', reqId: msg.reqId, error: 'Tab is not in the Paddock tab group' });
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
        sendBridge({ type: 'close_result', reqId: msg.reqId, error: 'Tab is not in the Paddock tab group' });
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
      if (!(await isTabInGroup(tabId))) {
        sendBridge({ type: 'cdp_result', reqId: msg.reqId, error: 'Tab is not in the Paddock tab group' });
        return;
      }
      try {
        await ensureAttached(tabId);
        // A child session (an out-of-process iframe) is the tab's
        // debugger's too: Chrome takes it next to the tab id.
        const target = msg.sessionId ? { tabId, sessionId: msg.sessionId } : { tabId };
        const result = await chrome.debugger.sendCommand(target, msg.method, msg.params || {});
        sendBridge({ type: 'cdp_result', reqId: msg.reqId, result: result || {} });
      } catch (err) {
        sendBridge({ type: 'cdp_result', reqId: msg.reqId, error: err && err.message ? err.message : String(err) });
      }
      return;
    }
    case 'detach':
      // The last agent on this tab went: the next one starts it afresh
      // (its Runtime.enable reports the page's contexts again).
      await detachTab(Number(msg.tabId));
      return;
    case 'stop':
      await stopControl(false);
      return;
    case 'resume':
      await resumeControl(false);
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
    u.search = '?token=' + encodeURIComponent(bridgeConfig.token);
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

chrome.debugger.onDetach.addListener((source) => {
  if (source && typeof source.tabId === 'number') {
    attachedTabs.delete(source.tabId);
  }
});

chrome.tabs.onUpdated.addListener((tabId, changeInfo, tab) => {
  checkin();
  if (paddockGroupId !== chrome.tabGroups.TAB_GROUP_ID_NONE && tab.groupId === paddockGroupId) {
    if (changeInfo.status === 'complete') {
      ensureContentInjected(tabId).then(() => notifyContentState(tabId, true, stopped));
    }
    if (changeInfo.title || changeInfo.url || changeInfo.status === 'complete') {
      pushTabsSnapshot();
    }
  }
});

chrome.tabs.onRemoved.addListener((tabId) => {
  const wasTracked = attachedTabs.delete(tabId);
  if (wasTracked || paddockGroupId !== chrome.tabGroups.TAB_GROUP_ID_NONE) {
    sendBridge({ type: 'tab_removed', tabId: String(tabId) });
  }
  pushTabsSnapshot();
});

chrome.runtime.onMessage.addListener((msg, sender, sendResponse) => {
  (async () => {
    // The popup, side panel or page Stop: a person is here, try now.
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
