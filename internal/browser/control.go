package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"time"
)

// Controlled-page overlay, emergency Stop/Resume, click ripple effects, and
// optional natural pacing for agent-driven browser sessions.
//
// Invariants:
//   - The overlay runs inside a Shadow DOM host (#__paddock_control_host) so
//     host-page CSS cannot break it and our styles never leak into the page.
//   - The viewport border uses pointer-events:none; only the Stop pill accepts
//     clicks so agent and user interactions are never blocked.
//   - Stop state is stored at <home>/browser/stopped so separate mcp-browser
//     processes and agentd share one source of truth immediately.
//   - Human-like pacing is opt-in (default off), applies only to interactive
//     tools (never read-only snapshots/screenshots), and cancels cleanly on
//     ctx.Done().

const overlayInstallJS = `(function(){
  var HOST_ID = '__paddock_control_host';
  if (window.__paddockStopped === undefined) window.__paddockStopped = false;
  function ensureHost() {
    var host = document.getElementById(HOST_ID);
    if (host && host.shadowRoot) {
      updateState(host.shadowRoot);
      return host.shadowRoot;
    }
    if (!document.documentElement) return null;
    host = document.createElement('div');
    host.id = HOST_ID;
    host.style.cssText = 'position:fixed;inset:0;pointer-events:none;z-index:2147483647;';
    var root = host.attachShadow({mode:'open'});
    root.innerHTML = '' +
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
        '<span class="pd-label">Paddock controlling</span>' +
        '<button class="pd-stop" type="button">Stop</button>' +
      '</div>';
    var btn = root.querySelector('.pd-stop');
    btn.addEventListener('click', function(ev) {
      ev.stopPropagation();
      ev.preventDefault();
      window.__paddockStopped = true;
      updateState(root);
    });
    document.documentElement.appendChild(host);
    updateState(root);
    return root;
  }
  function updateState(root) {
    if (!root) return;
    var stopped = Boolean(window.__paddockStopped);
    var frame = root.querySelector('.pd-frame');
    var bar = root.querySelector('.pd-bar');
    var label = root.querySelector('.pd-label');
    var btn = root.querySelector('.pd-stop');
    if (frame) frame.classList.toggle('stopped', stopped);
    if (bar) bar.classList.toggle('stopped', stopped);
    if (label) label.textContent = stopped ? 'Stopped' : 'Paddock controlling';
    if (btn) btn.disabled = stopped;
  }
  window.__paddockRipple = function(x, y) {
    var root = ensureHost();
    if (!root) return;
    if (!(typeof x === 'number' && typeof y === 'number' && (x > 0 || y > 0))) {
      var el = document.activeElement;
      if (el && el.getBoundingClientRect) {
        var r = el.getBoundingClientRect();
        if (r.width > 0 || r.height > 0) {
          x = r.left + r.width / 2;
          y = r.top + r.height / 2;
        }
      }
    }
    if (!(typeof x === 'number' && typeof y === 'number')) return;
    var ring = document.createElement('div');
    ring.className = 'pd-ripple';
    ring.style.left = x + 'px';
    ring.style.top = y + 'px';
    root.appendChild(ring);
    setTimeout(function(){ ring.remove(); }, 560);
  };
  if (!window.__paddockClickBound) {
    window.__paddockClickBound = true;
    window.addEventListener('pointerdown', function(ev) {
      if (ev && typeof ev.clientX === 'number' && typeof ev.clientY === 'number') {
        var host = document.getElementById(HOST_ID);
        if (host && host.contains(ev.target)) return;
        if (window.__paddockRipple) window.__paddockRipple(ev.clientX, ev.clientY);
      }
    }, true);
  }
  ensureHost();
  return true;
})()`

const overlayRemoveJS = `(function(){
  window.__paddockStopped = false;
  var host = document.getElementById('__paddock_control_host');
  if (host) host.remove();
  return true;
})()`

const overlayCheckStoppedJS = `Boolean(window.__paddockStopped)`

// Stopped reports whether the user has paused/stopped agent browser control.
func (b *Browser) Stopped() bool {
	_, err := os.Stat(b.stopPath())
	return err == nil
}

// Stop halts agent browser control across all sessions and updates any open
// controlled tabs.
func (b *Browser) Stop(ctx context.Context) error {
	if err := os.MkdirAll(b.Dir(), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(b.stopPath(), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		return err
	}
	b.evalOnTabs(ctx, `(function(){ window.__paddockStopped = true; var h = document.getElementById('__paddock_control_host'); if (h && h.shadowRoot) { var f = h.shadowRoot.querySelector('.pd-frame'); var bar = h.shadowRoot.querySelector('.pd-bar'); var l = h.shadowRoot.querySelector('.pd-label'); var btn = h.shadowRoot.querySelector('.pd-stop'); if (f) f.classList.add('stopped'); if (bar) bar.classList.add('stopped'); if (l) l.textContent = 'Stopped'; if (btn) btn.disabled = true; } })()`)
	return nil
}

// Resume clears the user stop flag and restores agent browser control.
func (b *Browser) Resume(ctx context.Context) error {
	if err := os.Remove(b.stopPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	b.evalOnTabs(ctx, overlayRemoveJS)
	return nil
}

// ApplyControlOverlay injects the Shadow DOM controlled-page border, Stop
// button, and ripple listener into open browser tabs. Best-effort: failures
// never break browser tool execution.
func (b *Browser) ApplyControlOverlay(ctx context.Context) {
	b.evalOnTabs(ctx, overlayInstallJS)
}

// ShowClickRipple draws a short expanding ring on the active tab at (x, y)
// (or on the currently focused element when x==0 && y==0).
func (b *Browser) ShowClickRipple(ctx context.Context, x, y float64) {
	js := fmt.Sprintf(`(function(){ if (window.__paddockRipple) window.__paddockRipple(%g, %g); })()`, x, y)
	b.evalOnTabs(ctx, js)
}

// CheckPageStopped inspects open tabs for an in-page Stop button click
// (window.__paddockStopped). If set on any tab, Stop() is persisted so all
// sessions immediately observe the stop.
func (b *Browser) CheckPageStopped(ctx context.Context) bool {
	if b.Stopped() || b.Settings.EffectiveMode() == ModeExtension {
		return b.Stopped() // the extension reports its Stop to the Hub, which keeps the flag
	}
	tabs, err := b.Tabs(ctx)
	if err != nil || len(tabs) == 0 {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	for _, t := range tabs {
		if t.WebSocket == "" {
			continue
		}
		if evalBool(cctx, t.WebSocket, overlayCheckStoppedJS) {
			_ = b.Stop(ctx)
			return true
		}
	}
	return false
}

// evalOnTabs runs expr in every tab of Paddock's own browser. In the
// extension mode it runs nothing: the extension draws the overlay itself
// (content.js) and owns Stop and Resume, and evaluating here would attach
// its debugger to every tab of the group and redraw its pill.
func (b *Browser) evalOnTabs(ctx context.Context, expr string) {
	if b.Settings.EffectiveMode() == ModeExtension {
		return
	}
	tabs, err := b.Tabs(ctx)
	if err != nil || len(tabs) == 0 {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	for _, t := range tabs {
		if t.WebSocket == "" {
			continue
		}
		_ = evalJS(cctx, t.WebSocket, expr, nil)
	}
}

func evalJS(ctx context.Context, wsURL, expr string, out any) error {
	c, err := dialCDP(ctx, wsURL)
	if err != nil {
		return err
	}
	defer c.close()
	return c.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": out != nil,
	}, out)
}

func evalBool(ctx context.Context, wsURL, expr string) bool {
	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
	}
	if err := evalJS(ctx, wsURL, expr, &res); err != nil {
		return false
	}
	var v bool
	return json.Unmarshal(res.Result.Value, &v) == nil && v
}

// isInteractiveTool reports whether a Playwright MCP tool mutates or interacts
// with the page (eligible for optional human-like pacing and click ripples).
func isInteractiveTool(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	switch n {
	case "browser_click", "browser_type", "browser_fill_form", "browser_press_key",
		"browser_navigate", "browser_navigate_back", "browser_hover",
		"browser_select_option", "browser_drag", "browser_file_upload",
		"browser_handle_dialog":
		return true
	}
	return false
}

func isRippleTool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "browser_click", "browser_hover", "browser_type", "browser_fill_form", "browser_select_option":
		return true
	}
	return false
}

// humanPace applies a gentle, jittered delay (180–480ms) before interactive
// actions when HumanLike pacing is enabled.
func (b *Browser) humanPace(ctx context.Context, toolName string) error {
	if !b.Settings.HumanLikeOn() || !isInteractiveTool(toolName) {
		return nil
	}
	d := time.Duration(180+rand.IntN(301)) * time.Millisecond
	if b.paceSleep != nil {
		return b.paceSleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
