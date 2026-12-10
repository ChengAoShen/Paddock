// Package shellenv gives a GUI-launched app the PATH a terminal would have.
//
// An app opened from Finder, the Dock or a desktop launcher inherits a bare
// PATH (/usr/bin:/bin:...), so agents installed into ~/.local/bin,
// /opt/homebrew/bin, npm's global prefix and the like look missing. Fix asks
// the user's login shell for its PATH and merges it in, then adds the usual
// install folders that exist.
package shellenv

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"paddock/internal/proc"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	startMark = "__PADDOCK_PATH_START__"
	endMark   = "__PADDOCK_PATH_END__"
)

// Fix updates this process's PATH. It is a no-op on Windows (GUI apps get
// the user's PATH there) and safe to call more than once.
func Fix() {
	if runtime.GOOS == "windows" {
		return
	}
	os.Setenv("PATH", Merge(os.Getenv("PATH"), loginPath(), extraDirs()))
}

// Merge joins PATH lists: login-shell entries first (they reflect the user's
// own order), then the current ones, then fallbacks, dropping duplicates and
// empty entries.
func Merge(current, login string, extra []string) string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	for _, p := range filepath.SplitList(login) {
		add(p)
	}
	for _, p := range filepath.SplitList(current) {
		add(p)
	}
	for _, p := range extra {
		add(p)
	}
	return strings.Join(out, string(os.PathListSeparator))
}

// loginPath runs the user's shell as an interactive login shell and reads
// its PATH. Shell start-up files may print banners, so the value is fenced
// by markers. Empty on any failure or after a short timeout.
func loginPath() string {
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/zsh"
		if runtime.GOOS == "linux" {
			sh = "/bin/bash"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := proc.Hide(exec.CommandContext(ctx, sh, "-ilc", `printf '`+startMark+`%s`+endMark+`' "$PATH"`))
	cmd.Stdin = nil
	cmd.Env = append(os.Environ(), "PADDOCK_SHELLENV=1")
	out, _ := cmd.Output()
	return parse(out)
}

func parse(out []byte) string {
	i := bytes.LastIndex(out, []byte(startMark))
	if i < 0 {
		return ""
	}
	rest := out[i+len(startMark):]
	j := bytes.Index(rest, []byte(endMark))
	if j < 0 {
		return ""
	}
	return string(rest[:j])
}

// extraDirs are common install folders for CLI agents, kept only if present.
func extraDirs() []string {
	home, _ := os.UserHomeDir()
	cands := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if home != "" {
		for _, d := range []string{
			".local/bin", ".npm-global/bin", ".bun/bin", ".volta/bin",
			".cargo/bin", "go/bin", ".deno/bin", "Library/pnpm", ".local/share/pnpm",
		} {
			cands = append(cands, filepath.Join(home, d))
		}
	}
	var out []string
	for _, d := range cands {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// parentVars are what a running Claude Code sets in the environment of the
// commands it runs: they mark a child of that session (it keeps no
// transcript of its own, takes the session's model and effort) and point
// at the session's own sockets. A Paddock started from inside Claude Code
// inherits them; the agents it starts are sessions of their own.
var parentVars = map[string]bool{
	"CLAUDECODE": true, "CLAUDE_CODE_ENTRYPOINT": true, "CLAUDE_CODE_SSE_PORT": true,
	"CLAUDE_CODE_CHILD_SESSION": true, "CLAUDE_CODE_SESSION_ID": true, "CLAUDE_CODE_SESSION_ATTENDED": true,
	"CLAUDE_CODE_EXECPATH": true, "CLAUDE_PID": true, "CLAUDE_EFFORT": true, "CLAUDE_CODE_CHILD_NOTES_DIR": true,
	"CLAUDE_CODE_STARTER_READS_FOLDER_SETTINGS": true,
}

// ParentSession reports whether k is a variable a Claude Code sets for the
// commands it runs (see parentVars), not one a user sets.
func ParentSession(k string) bool {
	return parentVars[k] || strings.HasPrefix(k, "CLAUDE_CODE_MESSAGING_")
}

// ParentSessionNames are the names among env (KEY=value) that
// ParentSession reports.
func ParentSessionNames(env []string) []string {
	var out []string
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); ParentSession(k) {
			out = append(out, k)
		}
	}
	return out
}
