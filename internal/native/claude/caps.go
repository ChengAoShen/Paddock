package claude

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/claudetui"
	hideproc "paddock/internal/proc"
)

// caps are the newer parts of Claude Code's print mode the driver uses
// when the installed Claude Code has them.
type caps struct {
	// replay: --replay-user-messages, each user line read from stdin is
	// sent back, with its uuid, once Claude Code takes it into a turn.
	replay bool
	// fork: --fork-session, a resumed conversation copied to a new id.
	fork bool
	// resumeAt: --resume-session-at, a resumed conversation cut after a
	// message. The flag is hidden from --help.
	resumeAt bool
}

// capsChecked is the newest Claude Code checked by hand to have every
// part of caps (its binary and --help were read for each).
const capsChecked = "2.1.347"

// capsCache keeps what --help said, by binary (path, mtime, size) and
// environment.
var capsCache sync.Map

// capsOf says what the Claude Code at bin has. A version from
// capsChecked on has everything, without asking more. An older one, or
// one whose version can't be read, is asked for --help once per build,
// and has what its help names. --resume-session-at is hidden from help;
// it came to the Agent SDK with --fork-session, so it goes with it.
func capsOf(bin string, prefix, env []string) caps {
	if v := claudetui.Version(bin, env); v != "" {
		if c, ok := agentcfg.CompareVersions(v, capsChecked); ok && c >= 0 {
			return caps{replay: true, fork: true, resumeAt: true}
		}
	}
	help := helpOf(bin, prefix, env)
	c := caps{
		replay: strings.Contains(help, "--replay-user-messages"),
		fork:   strings.Contains(help, "--fork-session"),
	}
	c.resumeAt = c.fork
	return c
}

// helpOf is `claude --help`, "" when it can't be had; kept per build.
func helpOf(bin string, prefix, env []string) string {
	path := bin
	if p, err := exec.LookPath(bin); err == nil {
		path = p
	}
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p
	}
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	key := fmt.Sprintf("%s|%d|%d|%q|%q", path, fi.ModTime().UnixNano(), fi.Size(), prefix, env)
	if v, ok := capsCache.Load(key); ok {
		return v.(string)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := hideproc.Hide(exec.CommandContext(ctx, bin, append(append([]string{}, prefix...), "--help")...))
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return "" // not kept: asked again next time
	}
	capsCache.Store(key, string(out))
	return string(out)
}
