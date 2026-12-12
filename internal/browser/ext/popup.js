async function refresh() {
  const st = await chrome.runtime.sendMessage({ action: 'get_status' });
  if (!st) return;
  const dot = document.getElementById('dot');
  const status = document.getElementById('status');
  const meta = document.getElementById('meta');
  const toggleTab = document.getElementById('toggleTab');
  const toggleStop = document.getElementById('toggleStop');

  dot.className = 'dot ' + (st.stopped ? 'stopped' : st.connected ? 'ok' : '');
  status.textContent = st.stopped ? 'Stopped' : st.connected ? 'Connected' : 'Waiting for Paddock';
  meta.textContent = `${st.groupTabCount} tab${st.groupTabCount === 1 ? '' : 's'} in Paddock group`;

  if (st.currentTabInGroup) {
    toggleTab.textContent = 'Remove this tab from Paddock group';
    toggleTab.className = 'btn secondary';
    toggleTab.onclick = async () => {
      await chrome.runtime.sendMessage({ action: 'remove_current_tab' });
      refresh();
    };
  } else {
    toggleTab.textContent = 'Add this tab to Paddock group';
    toggleTab.className = 'btn primary';
    toggleTab.onclick = async () => {
      await chrome.runtime.sendMessage({ action: 'add_current_tab' });
      refresh();
    };
  }

  if (st.stopped) {
    toggleStop.textContent = 'Resume agent control';
    toggleStop.className = 'btn primary';
    toggleStop.onclick = async () => {
      await chrome.runtime.sendMessage({ action: 'resume_control' });
      refresh();
    };
  } else {
    toggleStop.textContent = 'Stop agent control';
    toggleStop.className = 'btn danger';
    toggleStop.onclick = async () => {
      await chrome.runtime.sendMessage({ action: 'stop_control' });
      refresh();
    };
  }
}

refresh();
