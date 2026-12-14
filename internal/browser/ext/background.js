// Paddock Browser Bridge — MV3 Background Service Worker
// Invariants:
//   1. Strictly scopes agent visibility & chrome.debugger commands to tabs
//      inside the dedicated "Paddock" tab group (never touches user tabs outside).
//   2. Clicking Stop (in-page, in popup, or from Paddock) immediately detaches
//      chrome.debugger on every controlled tab and flips the group to grey.
//   3. Authenticates to Paddock's loopback bridge using the local pairing token
//      written to config.json when Paddock materializes the extension.

const GROUP_TITLE_ACTIVE = 'Paddock';
const GROUP_TITLE_STOPPED = 'Paddock (Stopped)';
const KEEPALIVE_ALARM = 'paddock-bridge-keepalive';

let bridgeConfig = { bridgeUrl: 'ws://127.0.0.1:10333/ext/ws', token: '' };
let ws = null;
let connected = false;
let stopped = false;
let paddockGroupId = chrome.tabGroups.TAB_GROUP_ID_NONE;
const attachedTabs = new Set();
let reconnectDelay = 1000;
let reconnectTimer = null;
let keepaliveTimer = null;
let lastActAt = 0;
let lastActTabId = null;

// The pairing token is for this extension's own pages and worker only: if it
// is ever kept in storage, content scripts must not be able to read it.
try {
  chrome.storage.local.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' });
} catch (_) {}

async function loadConfig() {
  try {
    const res = await fetch(chrome.runtime.getURL('config.json'));
    if (res.ok) {
      const cfg = await res.json();
      if (cfg && cfg.bridgeUrl) bridgeConfig = cfg;
    }
  } catch (_) {}
  try {
    const stored = await chrome.storage.local.get(['bridgeUrl', 'token', 'paddockGroupId', 'stopped']);
    if (stored.bridgeUrl) bridgeConfig.bridgeUrl = stored.bridgeUrl;
    if (stored.token) bridgeConfig.token = stored.token;
    if (typeof stored.paddockGroupId === 'number') paddockGroupId = stored.paddockGroupId;
    if (typeof stored.stopped === 'boolean') stopped = stored.stopped;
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

async function listGroupTabs() {
  const gid = await resolveGroupId();
  if (gid === chrome.tabGroups.TAB_GROUP_ID_NONE) return [];
  const tabs = await chrome.tabs.query({ groupId: gid });
  return tabs.map((t) => ({
    id: String(t.id),
    title: t.title || '',
    url: t.url || '',
    active: Boolean(t.active),
  }));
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
    if (t) {
      sendBridge({
        type: 'tab_created',
        tab: { id: String(t.id), title: t.title || '', url: t.url || '', active: Boolean(t.active) },
      });
    }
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
          tab: { id: String(tab.id), title: tab.title || '', url: tab.url || msg.url || 'about:blank', active: true },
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
        const result = await chrome.debugger.sendCommand({ tabId }, msg.method, msg.params || {});
        sendBridge({ type: 'cdp_result', reqId: msg.reqId, result: result || {} });
      } catch (err) {
        sendBridge({ type: 'cdp_result', reqId: msg.reqId, error: err && err.message ? err.message : String(err) });
      }
      return;
    }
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

function scheduleReconnect() {
  if (reconnectTimer) return;
  reconnectTimer = setTimeout(() => {
    reconnectTimer = null;
    connectBridge();
  }, reconnectDelay);
  reconnectDelay = Math.min(reconnectDelay * 2, 10000);
}

async function connectBridge() {
  await loadConfig();
  if (!bridgeConfig.bridgeUrl) return;
  if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) return;
  const sep = bridgeConfig.bridgeUrl.includes('?') ? '&' : '?';
  const url = bridgeConfig.token
    ? `${bridgeConfig.bridgeUrl}${sep}token=${encodeURIComponent(bridgeConfig.token)}`
    : bridgeConfig.bridgeUrl;
  try {
    ws = new WebSocket(url);
  } catch (_) {
    scheduleReconnect();
    return;
  }
  ws.onopen = () => {
    connected = true;
    reconnectDelay = 1000;
    if (keepaliveTimer) clearInterval(keepaliveTimer);
    keepaliveTimer = setInterval(() => sendBridge({ type: 'ping' }), 20000);
    pushTabsSnapshot();
    notifyAllGroupTabs();
  };
  ws.onmessage = (ev) => {
    try {
      handleBridgeMessage(JSON.parse(ev.data));
    } catch (_) {}
  };
  ws.onclose = () => {
    connected = false;
    ws = null;
    if (keepaliveTimer) {
      clearInterval(keepaliveTimer);
      keepaliveTimer = null;
    }
    scheduleReconnect();
  };
  ws.onerror = () => {
    try { ws.close(); } catch (_) {}
  };
}

chrome.debugger.onEvent.addListener((source, method, params) => {
  if (source && typeof source.tabId === 'number') {
    sendBridge({ type: 'cdp_event', tabId: String(source.tabId), method, params: params || {} });
  }
});

chrome.debugger.onDetach.addListener((source) => {
  if (source && typeof source.tabId === 'number') {
    attachedTabs.delete(source.tabId);
  }
});

chrome.tabs.onUpdated.addListener((tabId, changeInfo, tab) => {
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

function ensureKeepaliveAlarm() {
  try {
    chrome.alarms.create(KEEPALIVE_ALARM, { periodInMinutes: 0.5 });
  } catch (_) {}
}

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm && alarm.name === KEEPALIVE_ALARM) {
    if (!connected) {
      connectBridge();
    } else {
      sendBridge({ type: 'ping' });
    }
  }
});

chrome.runtime.onInstalled.addListener(() => {
  ensureKeepaliveAlarm();
  connectBridge();
});

chrome.runtime.onStartup.addListener(() => {
  ensureKeepaliveAlarm();
  connectBridge();
});

function ensureKeepaliveAlarm() {
  try {
    chrome.alarms.create(KEEPALIVE_ALARM, { periodInMinutes: 0.5 });
  } catch (_) {}
}

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm && alarm.name === KEEPALIVE_ALARM) {
    if (!connected) {
      connectBridge();
    } else {
      sendBridge({ type: 'ping' });
    }
  }
});

chrome.runtime.onInstalled.addListener(() => {
  ensureKeepaliveAlarm();
  connectBridge();
});

chrome.runtime.onStartup.addListener(() => {
  ensureKeepaliveAlarm();
  connectBridge();
});

ensureKeepaliveAlarm();
connectBridge();
