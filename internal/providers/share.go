package providers

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"paddock/internal/proc"
)

// Shared history. A direct session runs its program on one account's
// sign-in home (CLAUDE_CONFIG_DIR, CODEX_HOME), and when that account is
// used up the session goes on on another one: the program is started
// again in the next account's home and resumes the same conversation. So
// every account home keeps its conversations in the same place as the
// program's own default home: the folders a program keeps them in are
// links to the default home's (directory junctions on Windows), made when
// the home is set up, never copied when the account changes. The same
// way Orca shares them (docs/audit-0.0.22/orca.md §4).
//
// The user's own tools stay the same on every account too: their skills,
// agents, commands and plugins folders are linked, and their settings and
// instructions are read from the default home, when the account home has
// none of its own.
//
// What an account home held in a history folder before it was shared (a
// home made by 0.0.21 or older, or the gateway's runs in it) is merged
// into the default home's (merge.go): nothing is kept twice, nothing is
// lost, and only what differs from the default home's copy stays aside.
//
// Claude Code's prompt history (history.jsonl) is not shared: Paddock's
// Claude bridge types whole conversations into Claude Code, which would
// fill the user's own prompt history with them, and Claude Code no longer
// keeps a prompt history that is a link (it neither trims nor rewrites
// one). Each home keeps its own, kept short (tidy.go). Codex's is shared:
// a link, or on Windows a hard link (a file link there needs rights a
// user may not have).

// ClaudeHistory are the folders Claude Code keeps a conversation in (its
// transcript, todos, plans, checkpoints, pasted text…).
// Not "sessions": that is each home's own registry of running processes.
var ClaudeHistory = []string{"projects", "todos", "plans", "session-env", "file-history", "shell-snapshots", "tasks", "transcripts", "paste-cache"}

// CodexHistory are Codex's: its rollouts, and the archived ones.
var CodexHistory = []string{"sessions", "archived_sessions"}

// claudeTools and codexTools are the user's own folders of tools,
// linked when the account home has none.
var (
	claudeTools = []string{"skills", "agents", "commands", "plugins", "output-styles", "hooks"}
	codexTools  = []string{"skills", "prompts"}
)

// historyFile is the prompt history both programs keep (shared for
// Codex only: see above).
const historyFile = "history.jsonl"

// asideSuffix names what an account home held in a shared folder's
// place before it was shared: kept, never deleted.
const asideSuffix = ".before-share"

// ShareHistory makes account home of kind ("claude", "codex") keep its
// conversations in own, the program's default home: each history folder
// a link to own's. What the home already held there (the gateway's own
// runs of it, a home older than sharing) is merged into own's; what
// differs from own's copy is set aside under <name>.before-share, and a
// folder set aside earlier is merged the same way. Folders already linked
// are left alone, and so is a link the user made to somewhere else. Safe
// to call again: it changes only what is not shared yet.
func ShareHistory(kind, home, own string) error {
	if home == "" || own == "" || samePath(home, own) {
		return nil
	}
	var dirs, tools []string
	switch kind {
	case "claude":
		dirs, tools = ClaudeHistory, claudeTools
	case "codex":
		dirs, tools = CodexHistory, codexTools
	default:
		if h := ProgramHomeKind(kind); h != nil {
			return h.ShareHistory(home, own) // programhomes.go
		}
		return nil
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(own, 0o700); err != nil {
		return err
	}
	var errs []error
	for _, name := range dirs {
		if err := shareDir(filepath.Join(home, name), filepath.Join(own, name), true); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
		if err := mergeAside(filepath.Join(home, name), filepath.Join(own, name)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	for _, name := range tools {
		target := filepath.Join(own, name)
		if st, err := os.Stat(target); err != nil || !st.IsDir() {
			continue // the user has none
		}
		if err := shareDir(filepath.Join(home, name), target, false); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	switch kind {
	case "codex":
		if err := shareFile(filepath.Join(home, historyFile), filepath.Join(own, historyFile)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", historyFile, err))
		}
	case "claude":
		if err := ownHistory(filepath.Join(home, historyFile)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", historyFile, err))
		}
	}
	switch kind {
	case "claude":
		errs = append(errs, claudeOwnSetup(home, own)...)
	case "codex":
		errs = append(errs, codexOwnSetup(home, own)...)
	}
	return errors.Join(errs...)
}

// HistoryShared reports whether home keeps kind's conversations in own:
// every history folder of it links there (or home is own).
func HistoryShared(kind, home, own string) bool {
	if home == "" || samePath(home, own) {
		return true
	}
	dirs := ClaudeHistory
	if kind == "codex" {
		dirs = CodexHistory
	}
	for _, name := range dirs {
		if !linksTo(filepath.Join(home, name), filepath.Join(own, name)) {
			return false
		}
	}
	return true
}

// shareDir makes link a link to the folder target (made when missing).
// A folder at link is set aside (aside) or, not to be set aside (a tool
// folder the account has of its own), kept.
func shareDir(link, target string, aside bool) error {
	if err := os.MkdirAll(target, 0o700); err != nil {
		return err
	}
	st, err := os.Lstat(link)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return linkDir(target, link)
	case err != nil:
		return err
	case st.Mode()&fs.ModeSymlink != 0 || isJunction(link):
		return nil // linked already: to target, or where the user wants it
	case !st.IsDir():
		return fmt.Errorf("%s is a file, not a folder", link)
	case !aside:
		return nil
	}
	_, merr := mergeDir(link, target) // what it could not move stays aside
	if empty(link) {
		if err := os.Remove(link); err != nil {
			return err
		}
	} else if err := setAside(link); err != nil {
		return err
	}
	if err := linkDir(target, link); err != nil {
		return err
	}
	return merr
}

// mergeAside merges the folders an earlier share set aside for link
// (<link>.before-share, <link>.before-share-<time>) into target, and
// removes those it empties.
func mergeAside(link, target string) error {
	matches, _ := filepath.Glob(link + asideSuffix + "*")
	var errs []error
	for _, m := range matches {
		st, err := os.Lstat(m)
		if err != nil || !st.IsDir() || st.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		if _, err := mergeDir(m, target); err != nil {
			errs = append(errs, err)
		}
		if empty(m) {
			_ = os.Remove(m)
		}
	}
	return errors.Join(errs...)
}

// shareFile makes link a link to the line file target (made empty when
// missing): a symbolic link, or on Windows a hard link. The lines of a
// file at link (and of one set aside earlier) are merged into target
// first (mergeLines: checked before the copy goes).
func shareFile(link, target string) error {
	if _, err := os.Stat(target); errors.Is(err, fs.ErrNotExist) {
		f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		f.Close()
	}
	asides, _ := filepath.Glob(link + asideSuffix + "*")
	for _, a := range asides {
		if st, err := os.Lstat(a); err == nil && st.Mode().IsRegular() {
			if err := mergeLines(a, target); err != nil {
				return err
			}
		}
	}
	st, err := os.Lstat(link)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case st.Mode()&fs.ModeSymlink != 0:
		return nil
	case runtime.GOOS == "windows" && sameFileAs(link, target):
		return nil // hard-linked already
	case st.Size() == 0:
		if err := os.Remove(link); err != nil {
			return err
		}
	default:
		// merged, checked, then the copy goes (mergeLines removes it)
		if err := mergeLines(link, target); err != nil {
			return err
		}
	}
	if runtime.GOOS == "windows" {
		return os.Link(target, link)
	}
	return os.Symlink(target, link)
}

func sameFileAs(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// ownHistory makes path (a Claude Code home's prompt history) a file of
// the home's own: a link an earlier share made becomes an empty file (its
// lines are in the file it led to, the user's own). A history set aside
// by that share goes into the home's history archive (tidy.go).
func ownHistory(path string) error {
	if st, err := os.Lstat(path); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		if err := os.Remove(path); err != nil {
			return err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		f.Close()
	}
	asides, _ := filepath.Glob(path + asideSuffix + "*")
	archive := filepath.Join(filepath.Dir(path), HistoryArchive)
	for _, a := range asides {
		st, err := os.Lstat(a)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		f, err := os.Open(a)
		if err != nil {
			return err
		}
		tmp, err := appendFrame(archive, f)
		f.Close()
		if err != nil {
			return err
		}
		if err := os.Rename(tmp, archive); err != nil {
			os.Remove(tmp)
			return err
		}
		if err := os.Remove(a); err != nil {
			return err
		}
	}
	return nil
}

// claudeOwnSetup has an account home read the user's own settings and
// instructions: settings.json a link to theirs when the home has none (or
// only the theme a sign-in left), CLAUDE.md importing theirs.
func claudeOwnSetup(home, own string) []error {
	var errs []error
	settings := filepath.Join(home, "settings.json")
	if mine := filepath.Join(own, "settings.json"); exists(mine) && replaceableSettings(settings) {
		_ = os.Remove(settings)
		if err := os.Symlink(mine, settings); err != nil {
			errs = append(errs, err)
		}
	}
	md := filepath.Join(home, "CLAUDE.md")
	if mine := filepath.Join(own, "CLAUDE.md"); exists(mine) && !exists(md) {
		if err := os.WriteFile(md, []byte("@"+filepath.ToSlash(mine)+"\n"), 0o600); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// replaceableSettings: the account home's settings.json is missing, or
// holds no more than what a sign-in leaves (the theme).
func replaceableSettings(path string) bool {
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err != nil || st.Mode()&fs.ModeSymlink != 0 || st.Size() > 200 {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	s := strings.Join(strings.Fields(string(b)), "")
	return s == "{}" || (strings.HasPrefix(s, `{"theme":`) && strings.Count(s, ",") == 0)
}

// codexOwnSetup gives an account home the user's own Codex config (a
// copy, made once: Codex writes to it, and those writes stay the
// account's) and instructions (a link).
func codexOwnSetup(home, own string) []error {
	var errs []error
	cfg := filepath.Join(home, "config.toml")
	if mine := filepath.Join(own, "config.toml"); exists(mine) && !exists(cfg) {
		if b, err := os.ReadFile(mine); err != nil {
			errs = append(errs, err)
		} else if err := os.WriteFile(cfg, b, 0o600); err != nil {
			errs = append(errs, err)
		}
	}
	md := filepath.Join(home, "AGENTS.md")
	if mine := filepath.Join(own, "AGENTS.md"); exists(mine) && !exists(md) && runtime.GOOS != "windows" {
		if err := os.Symlink(mine, md); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// setAside renames path to path.before-share (with the time when that
// is taken).
func setAside(path string) error {
	to := path + asideSuffix
	if _, err := os.Lstat(to); err == nil {
		to += "-" + time.Now().Format("20060102-150405")
	}
	return os.Rename(path, to)
}

// linkDir makes link a link to the folder target: a symbolic link, or on
// Windows a directory junction (which needs no rights a user may lack).
var linkDir = func(target, link string) error {
	if runtime.GOOS == "windows" {
		out, err := proc.Hide(exec.Command("cmd", "/c", "mklink", "/J", link, target)).CombinedOutput()
		if err != nil {
			return fmt.Errorf("mklink /J: %v: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	return os.Symlink(target, link)
}

// isJunction: path is a Windows directory junction (a reparse point Go's
// Lstat shows as a folder on older versions, as irregular on newer).
func isJunction(path string) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	st, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if st.Mode()&fs.ModeIrregular != 0 {
		return true
	}
	t, err := os.Readlink(path)
	return err == nil && t != ""
}

// linksTo: link leads to target.
func linksTo(link, target string) bool {
	a, err := filepath.EvalSymlinks(link)
	if err != nil {
		return false
	}
	b, err := filepath.EvalSymlinks(target)
	return err == nil && samePath(a, b)
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func empty(dir string) bool {
	ents, err := os.ReadDir(dir)
	return err == nil && len(ents) == 0
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// DefaultHome is kind's own default sign-in home on this machine, where
// its conversations are kept: CLAUDE_CONFIG_DIR or ~/.claude for Claude
// Code, CODEX_HOME or ~/.codex for Codex ("" for another kind).
func DefaultHome(kind string) string {
	env, dir := "", ""
	switch kind {
	case "claude":
		env, dir = "CLAUDE_CONFIG_DIR", ".claude"
	case "codex":
		env, dir = "CODEX_HOME", ".codex"
	default:
		if h := ProgramHomeKind(kind); h != nil {
			return h.Own() // programhomes.go
		}
		return ""
	}
	if v := os.Getenv(env); v != "" {
		return v
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(h, dir)
}
