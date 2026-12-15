package nui

import (
	"os"
	"path/filepath"
	"strings"

	"paddock/app/client"
)

// A teammate's request goes to the agent that delegated its work, not to
// the person (client.Workspace.Routed); the approvals page shows them
// apart (pages/board/approvals AgentHandled). The words for them.

// AgentName is the workspace's name for the agent id, else fallback,
// else the id.
func AgentName(w *client.Workspace, id, fallback string) string {
	if w != nil {
		for _, a := range w.Agents {
			if a.ID == id && a.Name != "" {
				return a.Name
			}
		}
	}
	if fallback != "" {
		return fallback
	}
	return id
}

// RunsIn is 「在哪里运行：<dir>」, the home folder written ~; "" for "".
func RunsIn(dir string) string {
	if dir == "" {
		return ""
	}
	return T("Runs in: {0}", TildeHome(dir))
}

// TildeHome writes a path under this machine's home folder with ~.
func TildeHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == "/" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(filepath.Separator)) {
		return "~" + p[len(home):]
	}
	return p
}
