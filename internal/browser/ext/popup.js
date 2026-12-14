(function () {
  const ZH = /^zh/i.test(navigator.language || '');
  const S = ZH
    ? {
        connecting: '正在连接', connected: '已连接', acting: '正在操作', stopped: '已停止',
        lineConnecting: '正在连接 Paddock…请确认 Paddock 已打开。',
        lineConnected: 'Agent 只能看到并操作 Paddock 标签组里的标签页。',
        lineActing: 'Agent 正在操作「{0}」',
        lineStopped: 'Agent 已被停止，不会再操作任何标签页。',
        add: '把这个标签页加入 Paddock', remove: '把这个标签页移出 Paddock',
        stop: '停止 Agent', resume: '继续 Agent',
      }
    : {
        connecting: 'Connecting', connected: 'Connected', acting: 'Working', stopped: 'Stopped',
        lineConnecting: 'Connecting to Paddock… make sure Paddock is open.',
        lineConnected: 'Agents can only see and control tabs in the Paddock tab group.',
        lineActing: 'An agent is working in “{0}”',
        lineStopped: 'The agent was stopped and will not touch any tab.',
        add: 'Add this tab to Paddock', remove: 'Remove this tab from Paddock',
        stop: 'Stop agent', resume: 'Resume agent',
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
    setText(toggleTab, st.currentTabInGroup ? S.remove : S.add);
    toggleTab.className = 'btn ' + (st.currentTabInGroup ? 'secondary' : 'primary');
    toggleTab.onclick = () => send(st.currentTabInGroup ? 'remove_current_tab' : 'add_current_tab');
    toggleTab.disabled = !online;
    setText(toggleStop, st.stopped ? S.resume : S.stop);
    toggleStop.onclick = () => send(st.stopped ? 'resume_control' : 'stop_control');
    toggleStop.disabled = !online;
  }

  refresh();
  setInterval(refresh, 1500);
})();
