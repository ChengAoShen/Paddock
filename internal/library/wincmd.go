package library

import (
	"path/filepath"
	"strings"
)

// Windows: npx and the other package runners are scripts there (npx.cmd,
// pnpm.cmd…), which a program that starts its MCP servers without a shell
// cannot start ("npx" is not found): Claude Code's own instructions are
// to write `cmd /c npx …`. So a server the library keeps as `npx …` (the
// catalog's, or one imported from elsewhere) is written into each
// program's config on Windows as `cmd /c npx …`; the library itself keeps
// it as it is, the same on every machine. uvx is an executable there, but
// cmd finds it as well.

// winLaunchers are the commands written through cmd on Windows.
var winLaunchers = map[string]bool{
	"npx": true, "npm": true, "pnpm": true, "pnpx": true, "yarn": true, "bunx": true, "uvx": true,
}

// forOS is s as a program on goos starts it.
func forOS(goos string, s Server) Server {
	if goos != "windows" || s.remote() || !winLauncher(s.Command) {
		return s
	}
	s.Args = append([]string{"/c", s.Command}, s.Args...)
	s.Command = "cmd"
	return s
}

// portable is s as the library keeps it: a package runner a Windows
// config starts through cmd (`cmd /c npx …`, `npx.cmd …`) named bare, so
// it is the same server as the catalog's and every other machine's.
func portable(s Server) Server {
	c := strings.ToLower(s.Command)
	switch {
	case (c == "cmd" || c == "cmd.exe") && len(s.Args) >= 2 && strings.EqualFold(s.Args[0], "/c") && winLauncher(s.Args[1]):
		s.Command, s.Args = s.Args[1], append([]string(nil), s.Args[2:]...)
	case strings.HasSuffix(c, ".cmd") && winLauncher(s.Command[:len(s.Command)-4]):
		s.Command = s.Command[:len(s.Command)-4]
	}
	return s
}

// winLauncher: c is a package runner named bare (no folder, no .cmd).
func winLauncher(c string) bool {
	if strings.ContainsAny(c, `/\`) || filepath.Ext(c) != "" {
		return false
	}
	return winLaunchers[strings.ToLower(c)]
}
