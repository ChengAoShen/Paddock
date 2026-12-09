package library

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// On Windows a package runner (npx, uvx…) the library names bare is
// written into each program's config through cmd (`cmd /c npx …`), which
// starts it there; everything else, and every other system, as it is.
func TestSyncWindowsLaunchers(t *testing.T) {
	e := sandbox(t)
	e.GOOS = "windows"
	lib := filepath.Join(e.Paddock, "library")
	write(t, filepath.Join(lib, "mcp.json"), `{"servers": {
    "docs": {"command": "npx", "args": ["-y", "docs-mcp"]},
    "fetch": {"command": "uvx", "args": ["mcp-server-fetch"]},
    "own": {"command": "C:\\tools\\srv.exe", "args": ["--x"]},
    "web": {"url": "https://example.com/mcp"}
  }}`)
	l, err := Load(lib)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(e, l, agents("claude", "codex", "opencode"), false); err != nil {
		t.Fatal(err)
	}
	claude := read(t, filepath.Join(e.Home, ".claude.json"))
	for _, want := range []string{`"command": "cmd"`, `"/c",`, `"npx",`, `"uvx",`, `"command": "C:\\tools\\srv.exe"`} {
		if !strings.Contains(claude, want) {
			t.Errorf("Claude Code: no %s in\n%s", want, claude)
		}
	}
	codex := read(t, filepath.Join(e.Home, ".codex", "config.toml"))
	if !strings.Contains(codex, `command = "cmd"`) || !strings.Contains(codex, `args = ["/c", "npx", "-y", "docs-mcp"]`) {
		t.Errorf("Codex:\n%s", codex)
	}
	open := read(t, filepath.Join(e.Home, ".config", "opencode", "opencode.json"))
	if !strings.Contains(strings.Join(strings.Fields(open), ""), `["cmd","/c","npx","-y","docs-mcp"]`) {
		t.Errorf("OpenCode:\n%s", open)
	}
	// the library keeps it bare
	if l2, _ := Load(lib); l2.Servers["docs"].Command != "npx" {
		t.Errorf("library: %+v", l2.Servers["docs"])
	}
	// a second sync changes nothing
	if r, err := Sync(e, l, agents("claude", "codex", "opencode"), true); err != nil || len(r.Changes) != 0 {
		t.Errorf("again: %v %+v", err, r)
	}
}

func TestPortableAndForOS(t *testing.T) {
	for _, tc := range []struct{ in, lib Server }{
		{Server{Command: "cmd", Args: []string{"/c", "npx", "-y", "a"}}, Server{Command: "npx", Args: []string{"-y", "a"}}},
		{Server{Command: "CMD.EXE", Args: []string{"/C", "uvx", "b"}}, Server{Command: "uvx", Args: []string{"b"}}},
		{Server{Command: "npx.cmd", Args: []string{"-y", "a"}}, Server{Command: "npx", Args: []string{"-y", "a"}}},
		{Server{Command: "cmd", Args: []string{"/c", "my.bat"}}, Server{Command: "cmd", Args: []string{"/c", "my.bat"}}},
		{Server{Command: "node", Args: []string{"x.js"}}, Server{Command: "node", Args: []string{"x.js"}}},
	} {
		if got := portable(tc.in); !reflect.DeepEqual(got, tc.lib) {
			t.Errorf("portable(%+v) = %+v", tc.in, got)
		}
	}
	s := Server{Command: "npx", Args: []string{"-y", "a"}}
	if got := forOS("darwin", s); !reflect.DeepEqual(got, s) {
		t.Errorf("darwin: %+v", got)
	}
	if got := forOS("windows", s); got.Command != "cmd" || !reflect.DeepEqual(got.Args, []string{"/c", "npx", "-y", "a"}) || s.Args[0] != "-y" {
		t.Errorf("windows: %+v (library's %+v)", got, s)
	}
	if got := forOS("windows", Server{Command: `C:\node\npx`}); got.Command != `C:\node\npx` {
		t.Errorf("a path: %+v", got)
	}
}
