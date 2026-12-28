(function () {
  const ZH = /^zh/i.test(navigator.language || '');
  const S = ZH
    ? {
        connecting: '正在连接', connected: '已连接', acting: '正在操作', stopped: '已停止',
        lineConnecting: '正在连接 Paddock…请确认 Paddock 已打开。',
        lineConnected: 'Agent 只能操作 Paddock 标签组里的标签页，每个对话一组。',
        lineActing: 'Agent 正在操作「{0}」',
        lineStopped: 'Agent 已被停止，不会再操作任何标签页。',
        add: '把这个标签页加入 Paddock', remove: '把这个标签页移出 Paddock',
        stop: '停止 Agent', resume: '继续 Agent',
        pairLabel: '从 Chrome 应用商店装的？在 Paddock 的「扩展 › 浏览器」里点「配对」，把配对码填在这里。',
        pair: '配对', pairing: '正在配对…', paired: '已配对，正在连接…',
        pairBad: '配对码不对或已过期：请在 Paddock 里重新生成。',
        pairNoPaddock: '连不上 Paddock：请确认 Paddock 已打开，配对码完整。',
      }
    : {
        connecting: 'Connecting', connected: 'Connected', acting: 'Working', stopped: 'Stopped',
        lineConnecting: 'Connecting to Paddock… make sure Paddock is open.',
        lineConnected: 'Agents only work in Paddock tab groups, one for each conversation.',
        lineActing: 'An agent is working in “{0}”',
        lineStopped: 'The agent was stopped and will not touch any tab.',
        add: 'Add this tab to Paddock', remove: 'Remove this tab from Paddock',
        stop: 'Stop agent', resume: 'Resume agent',
        pairLabel: 'Installed from the Chrome Web Store? In Paddock, Extensions › Browser, click Pair, and enter the code here.',
        pair: 'Pair', pairing: 'Pairing…', paired: 'Paired. Connecting…',
        pairBad: 'That code is wrong or expired: make a new one in Paddock.',
        pairNoPaddock: 'Paddock does not answer: make sure it is open and the code is whole.',
      };
  const $ = (id) => document.getElementById(id);
  const card = $('card'), line = $('line'), toggleTab = $('toggleTab'), toggleStop = $('toggleStop');
  let shown = null;

  function setText(el, text) {
    if (el.textContent !== text) el.textContent = text;
  }

  async function send(action) {
    toggleTab.disabled = toggleStop.disabled = true;
    try { await chrome.runtime.sendMessage({ action }); } catch (_) {}
    await refresh();
  }

  async function refresh() {
    let st = null;
    try { st = await chrome.runtime.sendMessage({ action: 'get_status' }); } catch (_) {}
    st = st || {};
    const state = st.stopped ? 'stopped' : !st.connected ? 'connecting' : st.acting ? 'acting' : 'connected';
    const text = state === 'acting' ? S.lineActing.replace('{0}', st.actingTitle || '') : S['line' + state[0].toUpperCase() + state.slice(1)];
    card.dataset.state = state;
    setText($('status'), S[state]);
    if (shown !== text) {
      const first = shown === null;
      shown = text;
      if (first) setText(line, text);
      else {
        line.classList.add('swap');
        setTimeout(() => { setText(line, text); line.classList.remove('swap'); }, 160);
      }
    }
    const online = state !== 'connecting';
    // Not connected: the way to pair a copy from the store (kept while a
    // pairing is under way or says why it failed).
    if (online && !pairCode.value && !pairMsg.classList.contains('err')) pair.classList.add('hidden');
    else if (!online) pair.classList.remove('hidden');
    setText(toggleTab, st.currentTabInGroup ? S.remove : S.add);
    toggleTab.className = 'btn ' + (st.currentTabInGroup ? 'secondary' : 'primary');
    toggleTab.onclick = () => send(st.currentTabInGroup ? 'remove_current_tab' : 'add_current_tab');
    toggleTab.disabled = !online;
    setText(toggleStop, st.stopped ? S.resume : S.stop);
    toggleStop.onclick = () => send(st.stopped ? 'resume_control' : 'stop_control');
    toggleStop.disabled = !online;
  }

  // Pairing (a copy from the Chrome Web Store has no config.json): the code
  // Paddock shows is its bridge's port and eight letters; the bridge on
  // that port gives the address and the token for it, kept in storage
  // (trusted contexts only) for the worker and the side panel.
  const pair = $('pair'), pairCode = $('pairCode'), pairGo = $('pairGo'), pairMsg = $('pairMsg');
  setText($('pairLabel'), S.pairLabel);
  setText(pairGo, S.pair);
  const DEFAULT_PORT = 10333;
  pair.addEventListener('submit', async (e) => {
    e.preventDefault();
    const raw = pairCode.value.trim().toUpperCase().replace(/\s+/g, '');
    const m = raw.match(/^(?:(\d{2,5})-?)?([0-9A-Z]{4})-?([0-9A-Z]{4})$/);
    if (!m) {
      pairMsg.className = 'pair-msg err';
      setText(pairMsg, S.pairBad);
      return;
    }
    const port = m[1] ? Number(m[1]) : DEFAULT_PORT;
    pairGo.disabled = true;
    pairMsg.className = 'pair-msg';
    setText(pairMsg, S.pairing);
    try {
      const res = await fetch(`http://127.0.0.1:${port}/ext/pair`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code: m[2] + m[3] }),
      });
      if (!res.ok) throw new Error(res.status === 403 ? 'bad' : 'down');
      const cfg = await res.json();
      if (!cfg || !cfg.bridgeUrl || !cfg.token) throw new Error('bad');
      await chrome.storage.local.set({ bridgeUrl: cfg.bridgeUrl, token: cfg.token });
      try { await chrome.runtime.sendMessage({ action: 'paired' }); } catch (_) {}
      pairCode.value = '';
      setText(pairMsg, S.paired);
    } catch (err) {
      pairMsg.className = 'pair-msg err';
      setText(pairMsg, err && err.message === 'bad' ? S.pairBad : S.pairNoPaddock);
    } finally {
      pairGo.disabled = false;
      refresh();
    }
  });

  refresh();
  setInterval(refresh, 1500);
})();
