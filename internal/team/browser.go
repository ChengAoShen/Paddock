package team

import (
	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
)

// browserState answers the `paddock` server's question whether the
// browser is on for its session (mcpbus.BrowserCall, "on" or "off"), and
// with on turns it on: its agent used it (internal/mcpbus, browser.go).
func (h *Hub) browserState(id string, on bool) mcpbus.Result {
	meta, err := h.m.Session(id)
	if err != nil || meta.Browser == "" {
		return mcpbus.Text("off")
	}
	if on && meta.Browser != agentd.BrowserOn {
		if err := h.m.SetBrowser(id, agentd.BrowserOn); err != nil {
			return mcpbus.Errorf("%v", err)
		}
		meta.Browser = agentd.BrowserOn
	}
	if meta.Browser == agentd.BrowserOn {
		return mcpbus.Text("on")
	}
	return mcpbus.Text("off")
}
