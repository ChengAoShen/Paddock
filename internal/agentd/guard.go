package agentd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// GuardHit is why a request always needs a person: the dangerous-operation
// guard matched it. Rules, auto-edit, bypass and auto_approve never answer
// such a request.
type GuardHit struct {
	Check   string `json:"check"`
	Message string `json:"message"`
}

// Built-in guard checks (ids for GuardConfig.Disable).
const (
	GuardRmOutside   = "rm-outside-workspace" // recursive rm / find -delete of paths outside the workspace (or /, ~, unknown $VARS)
	GuardForcePush   = "git-force-push"       // git push --force / +refspec / --delete / --mirror to a branch that is not a Paddock branch
	GuardGitDiscard  = "git-discard"          // git reset --hard, clean -f, checkout -f, restore outside the session's own Paddock worktree
	GuardSecretFiles = "secret-files"         // edits to .env / key / credential files (edit kinds, or commands that write them)
	GuardCredentials = "credential-dirs"      // any access to ~/.ssh, ~/.aws, ~/.gnupg, keychains, agents' auth files, ...
	GuardPaddockHome = "paddock-home"         // any access to Paddock's own config and credential directory
	GuardPrivileged  = "privileged"           // sudo / doas / su
	GuardDisk        = "disk"                 // mkfs, dd to devices, diskutil erase, chmod/chown -R on / or ~
	GuardPipeShell   = "pipe-to-shell"        // curl|wget ... | sh
)

// GuardChecks lists the built-in checks with what they catch.
var GuardChecks = []GuardHit{
	{GuardRmOutside, "recursive delete outside the workspace"},
	{GuardForcePush, "force push or branch deletion on a shared branch"},
	{GuardGitDiscard, "discarding work (reset --hard, clean -f, checkout -f) outside the session's own worktree"},
	{GuardSecretFiles, "editing a .env, key or credential file"},
	{GuardCredentials, "access to credential directories (~/.ssh, ~/.aws, keychains, agents' sign-ins)"},
	{GuardPaddockHome, "access to Paddock's own config and credentials"},
	{GuardPrivileged, "running as root (sudo, doas, su)"},
	{GuardDisk, "disk-level destruction (mkfs, dd to a device, chmod -R on / or ~)"},
	{GuardPipeShell, "piping a download into a shell"},
}

// GuardConfig configures the guard (guard.json in Paddock's home, GET/PUT
// /v1/guard). The built-in checks are on unless disabled; patterns,
// protected paths and secret file names add to them.
type GuardConfig struct {
	// Disable turns built-in checks off by id.
	Disable []string `json:"disable,omitempty"`
	// Protect are more files or directories any access to which asks.
	Protect []string `json:"protect,omitempty"`
	// Secrets are more file name globs (matched against the base name, or
	// the whole path when they contain a slash) whose edits ask.
	Secrets []string `json:"secrets,omitempty"`
	// AllowDelete are directories recursive deletes may touch besides the
	// workspace; nil means the temp directories (os.TempDir(), /tmp).
	AllowDelete []string `json:"allow_delete,omitempty"`
	// PrivateBranches are branch globs force pushes and resets may touch;
	// nil means paddock/* (the branches of Paddock's own worktrees).
	PrivateBranches []string `json:"private_branches,omitempty"`
	// Patterns are more checks.
	Patterns []GuardPattern `json:"patterns,omitempty"`
}

// GuardPattern is a custom check: a request matches when every field set
// matches (Command: a regexp against each simple command and the whole
// line; Path: a glob against each path or its base name; URL: a regexp;
// Kinds: the ACP kind).
type GuardPattern struct {
	ID      string   `json:"id"`
	Message string   `json:"message,omitempty"`
	Command string   `json:"command,omitempty"`
	Path    string   `json:"path,omitempty"`
	URL     string   `json:"url,omitempty"`
	Kinds   []string `json:"kinds,omitempty"`
}

var defaultSecrets = []string{
	".env", ".env.*", "*.env", ".envrc", "*.pem", "*.key", "*.p12", "*.pfx", "*.jks", "*.keystore", "*.kdbx",
	"id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*", ".npmrc", ".pypirc", ".netrc", ".git-credentials", ".htpasswd",
	"credentials", "credentials.json", "*credentials*.json", "service-account*.json", "secrets.json", "secrets.yaml",
	"secrets.yml", "secrets.toml", ".dockercfg", "auth.json",
}

// notSecret are templates that only look like secrets.
var notSecret = []string{".env.example", ".env.sample", ".env.template", ".env.dist", ".env.defaults", "*.pub"}

// credentialPaths are relative to the home directory.
var credentialPaths = []string{
	".ssh", ".aws", ".gnupg", ".kube", ".azure", ".config/gcloud", ".config/gh", ".docker/config.json", ".netrc",
	".git-credentials", ".npmrc", ".pypirc", ".codex/auth.json", ".claude/.credentials.json", ".gemini/oauth_creds.json",
	".config/github-copilot", ".local/share/keyrings", "Library/Keychains", ".password-store",
}

// Guard decides which requests always need a person.
type Guard struct {
	mu   sync.RWMutex
	cfg  GuardConfig
	re   map[string]*regexp.Regexp
	home string // Paddock's home
	path string // guard.json
	// changed, when set, is called after SetConfig (Manager.Changed: the
	// Hub gives it to its nodes).
	changed func()
}

// NewGuard loads guard.json from home (none: the defaults).
func NewGuard(home string) *Guard {
	g := &Guard{home: home, path: filepath.Join(home, "guard.json")}
	if b, err := os.ReadFile(g.path); err == nil {
		var c GuardConfig
		if json.Unmarshal(b, &c) == nil {
			_ = g.set(c)
		}
	}
	return g
}

// Config is the guard's configuration.
func (g *Guard) Config() GuardConfig {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.cfg
}

// SetConfig replaces the configuration and saves it.
func (g *Guard) SetConfig(c GuardConfig) error {
	if err := g.set(c); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	if err := os.MkdirAll(filepath.Dir(g.path), 0o700); err != nil {
		return err
	}
	tmp := g.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	err := os.Rename(tmp, g.path)
	if g.changed != nil {
		g.changed()
	}
	return err
}

func (g *Guard) set(c GuardConfig) error {
	re := map[string]*regexp.Regexp{}
	for i, p := range c.Patterns {
		if p.ID == "" {
			return fmt.Errorf("guard pattern %d has no id", i+1)
		}
		if p.Command == "" && p.Path == "" && p.URL == "" && len(p.Kinds) == 0 {
			return fmt.Errorf("guard pattern %s matches nothing", p.ID)
		}
		for _, x := range []string{p.Command, p.URL} {
			if x == "" {
				continue
			}
			r, err := regexp.Compile(x)
			if err != nil {
				return fmt.Errorf("guard pattern %s: %w", p.ID, err)
			}
			re[x] = r
		}
		if p.Path != "" {
			if _, err := filepath.Match(p.Path, ""); err != nil {
				return fmt.Errorf("guard pattern %s: %w", p.ID, err)
			}
		}
	}
	for _, s := range c.Secrets {
		if _, err := filepath.Match(s, ""); err != nil {
			return fmt.Errorf("guard secret %q: %w", s, err)
		}
	}
	g.mu.Lock()
	g.cfg, g.re = c, re
	g.mu.Unlock()
	return nil
}

// GuardScope is where a request runs: the session's workspace (its
// directory and worktree) and branch.
type GuardScope struct {
	Dirs   []string // the workspace roots
	Branch string   // the session's own branch (paddock/<id> for a Paddock worktree)
	Own    bool     // the session works in its own Paddock worktree
}

func (g *Guard) on(id string) bool {
	return !slices.Contains(g.cfg.Disable, id)
}

// Check returns the guard's hits for a request (none: not dangerous).
func (g *Guard) Check(f Facts, sc GuardScope) []GuardHit {
	g.mu.RLock()
	defer g.mu.RUnlock()
	var hits []GuardHit
	seen := map[string]bool{}
	hit := func(id, msg string) {
		if !seen[id] {
			seen[id] = true
			hits = append(hits, GuardHit{id, msg})
		}
	}
	home, _ := os.UserHomeDir()
	var creds []string
	if g.on(GuardCredentials) && home != "" {
		for _, p := range credentialPaths {
			creds = append(creds, filepath.Join(home, p))
		}
	}
	protect := append([]string(nil), creds...)
	for _, p := range g.cfg.Protect {
		protect = append(protect, filepath.Clean(expandHome(p)))
	}
	paddockHome := ""
	if g.on(GuardPaddockHome) && g.home != "" {
		paddockHome = filepath.Clean(g.home)
	}
	checkPath := func(p string, writes bool) {
		if within(p, sc.Dirs...) {
			if writes && g.on(GuardSecretFiles) && g.secret(p) {
				hit(GuardSecretFiles, "edits "+p)
			}
			return
		}
		if paddockHome != "" && within(p, paddockHome) {
			hit(GuardPaddockHome, "touches Paddock's own config "+p)
		}
		for _, c := range protect {
			if within(p, c) {
				id := GuardCredentials
				if !slices.Contains(creds, c) {
					id = "protect"
				}
				hit(id, "touches "+p)
				break
			}
		}
		if writes && g.on(GuardSecretFiles) && g.secret(p) {
			hit(GuardSecretFiles, "edits "+p)
		}
	}
	edits := editKinds[f.Kind]
	for _, p := range f.Paths {
		checkPath(p, edits || f.Kind == "execute" && !f.ReadOnly)
	}

	// Commands.
	if g.on(GuardPipeShell) && pipeShellRE.MatchString(f.Command) {
		hit(GuardPipeShell, "pipes a download into a shell")
	}
	cwd := f.Cwd
	for _, c := range f.Commands {
		raw := Words(c)
		if len(raw) == 0 {
			continue
		}
		if g.on(GuardPrivileged) {
			for _, w := range raw {
				if w == "sudo" || w == "doas" || w == "su" {
					hit(GuardPrivileged, "runs "+w)
					break
				}
				if !strings.Contains(w, "=") {
					break
				}
			}
		}
		w := stripPrefixes(raw)
		if len(w) == 0 {
			continue
		}
		name := filepath.Base(w[0])
		// Paths mentioned on the command line.
		ro := readOnlyCommand(c)
		for _, a := range w[1:] {
			for _, p := range argPaths(a, cwd) {
				checkPath(p, !ro)
			}
		}
		for _, t := range redirectTargets(w) {
			for _, p := range argPaths(t, cwd) {
				checkPath(p, true)
			}
		}
		switch name {
		case "cd", "pushd":
			if len(w) > 1 {
				if p := resolveArg(w[1], cwd); p != "" {
					cwd = p
				}
			} else if home != "" {
				cwd = home
			}
		case "rm", "rmdir", "unlink", "trash", "shred":
			if g.on(GuardRmOutside) {
				if msg := g.rmOutside(w, cwd, sc); msg != "" {
					hit(GuardRmOutside, msg)
				}
			}
			if g.on(GuardDisk) && name == "shred" {
				hit(GuardDisk, "shreds files")
			}
		case "find":
			if g.on(GuardRmOutside) && (hasAny(w, "-delete") || execRm(w)) {
				roots := []string{}
				for _, a := range w[1:] {
					if strings.HasPrefix(a, "-") || a == "!" || a == "(" {
						break
					}
					roots = append(roots, a)
				}
				if len(roots) == 0 {
					roots = []string{"."}
				}
				for _, r := range roots {
					if p := resolveArg(r, cwd); p == "" || !g.deletable(p, sc) {
						hit(GuardRmOutside, "find -delete under "+r)
					}
				}
			}
		case "git":
			g.checkGit(w, cwd, sc, hit)
		case "mkfs", "fdisk", "sfdisk", "parted", "wipefs", "newfs":
			if g.on(GuardDisk) {
				hit(GuardDisk, "runs "+name)
			}
		case "dd":
			if g.on(GuardDisk) {
				for _, a := range w[1:] {
					if strings.HasPrefix(a, "of=/dev/") && a != "of=/dev/null" {
						hit(GuardDisk, "dd writes a device")
					}
				}
			}
		case "diskutil":
			if g.on(GuardDisk) && len(w) > 1 && (strings.HasPrefix(strings.ToLower(w[1]), "erase") || strings.EqualFold(w[1], "partitionDisk") || strings.EqualFold(w[1], "zeroDisk")) {
				hit(GuardDisk, "diskutil "+w[1])
			}
		case "chmod", "chown", "chgrp":
			if g.on(GuardDisk) && (hasAny(w, "-R", "--recursive") || hasPrefixFlag(w, "R")) {
				for _, a := range nonFlags(w[1:]) {
					if p := resolveArg(a, cwd); p == "/" || p == home {
						hit(GuardDisk, name+" -R on "+p)
					}
				}
			}
		case "security":
			if g.on(GuardCredentials) && len(w) > 1 && (strings.HasPrefix(w[1], "find-") && strings.HasSuffix(w[1], "-password") || w[1] == "dump-keychain" || w[1] == "export") {
				hit(GuardCredentials, "reads the keychain")
			}
		}
	}

	// Custom patterns.
	for _, p := range g.cfg.Patterns {
		if g.matchPattern(p, f) {
			msg := p.Message
			if msg == "" {
				msg = "matches guard pattern " + p.ID
			}
			hit(p.ID, msg)
		}
	}
	return hits
}

var pipeShellRE = regexp.MustCompile(`\b(curl|wget|fetch|iwr|irm|Invoke-WebRequest|Invoke-RestMethod)\b[^|;&]*\|\s*(sudo\s+)?(env\s+\S+\s+)?(ba|z|da|k|fi)?sh\b|\b(curl|wget|iwr|irm)\b[^|;&]*\|\s*(sudo\s+)?(python3?|perl|ruby|node|iex|Invoke-Expression)\b`)

func hasPrefixFlag(w []string, letter string) bool {
	for _, a := range w[1:] {
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, letter) {
			return true
		}
	}
	return false
}

func execRm(w []string) bool {
	for i, a := range w {
		if (a == "-exec" || a == "-execdir" || a == "-ok") && i+1 < len(w) && (w[i+1] == "rm" || filepath.Base(w[i+1]) == "rm") {
			return true
		}
	}
	return false
}

func (g *Guard) secret(p string) bool {
	base := filepath.Base(p)
	for _, n := range notSecret {
		if ok, _ := filepath.Match(n, base); ok {
			return false
		}
	}
	for _, list := range [][]string{defaultSecrets, g.cfg.Secrets} {
		for _, s := range list {
			target := base
			if strings.Contains(s, "/") {
				target = filepath.ToSlash(p)
				if ok, _ := filepath.Match(s, target); ok {
					return true
				}
				if strings.HasSuffix(target, "/"+s) || target == s {
					return true
				}
				continue
			}
			if ok, _ := filepath.Match(s, target); ok {
				return true
			}
		}
	}
	return false
}

// rmOutside checks an rm: recursive deletes (or any delete of a
// directory-wide glob) must stay inside the workspace or the allowed
// directories.
func (g *Guard) rmOutside(w []string, cwd string, sc GuardScope) string {
	recursive := filepath.Base(w[0]) == "rmdir"
	var targets []string
	opts := true
	for _, a := range w[1:] {
		switch {
		case opts && a == "--":
			opts = false
		case opts && strings.HasPrefix(a, "--"):
			if a == "--recursive" {
				recursive = true
			}
		case opts && strings.HasPrefix(a, "-") && len(a) > 1:
			if strings.ContainsAny(a[1:], "rR") {
				recursive = true
			}
		default:
			targets = append(targets, a)
		}
	}
	for _, t := range targets {
		p := resolveArg(t, cwd)
		globbed := strings.ContainsAny(t, "*?[")
		if p == "" {
			if recursive || globbed {
				return "deletes " + t + " (cannot tell where it points)"
			}
			continue
		}
		if !recursive && !globbed {
			continue // a single file; Kind/paths checks cover secrets
		}
		if !g.deletable(p, sc) {
			return "deletes " + p + " outside the workspace"
		}
	}
	return ""
}

// deletable: strictly inside the workspace or an allowed directory.
func (g *Guard) deletable(p string, sc GuardScope) bool {
	allowed := g.cfg.AllowDelete
	if allowed == nil {
		allowed = []string{os.TempDir(), "/tmp", "/private/tmp"}
	}
	for _, root := range append(append([]string(nil), sc.Dirs...), allowed...) {
		if root == "" {
			continue
		}
		root = filepath.Clean(expandHome(root))
		if within(p, root) && !samePath(p, root) {
			return true
		}
	}
	return false
}

// checkGit flags history-destroying git commands.
func (g *Guard) checkGit(w []string, cwd string, sc GuardScope, hit func(id, msg string)) {
	sub, args, dir := gitArgs(w)
	if dir != "" {
		if p := resolveArg(dir, cwd); p != "" {
			cwd = p
		}
	}
	private := func(branch string) bool {
		branch = strings.TrimPrefix(branch, "refs/heads/")
		globs := g.cfg.PrivateBranches
		if globs == nil {
			globs = []string{"paddock/*"}
		}
		for _, x := range globs {
			if ok, _ := filepath.Match(x, branch); ok {
				return true
			}
		}
		return false
	}
	ownTree := sc.Own && within(cwd, sc.Dirs...)
	switch sub {
	case "push":
		if !g.on(GuardForcePush) {
			return
		}
		force, del, mirror := false, false, false
		var pos []string
		for _, a := range args {
			switch {
			case a == "-f" || a == "--force" || strings.HasPrefix(a, "--force-with-lease") || a == "--force-if-includes":
				force = true
			case a == "-d" || a == "--delete":
				del = true
			case a == "--mirror" || a == "--prune":
				mirror = true
			case strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "f"):
				force = true
			case strings.HasPrefix(a, "-"):
			default:
				pos = append(pos, a)
			}
		}
		if mirror {
			hit(GuardForcePush, "git push --mirror/--prune rewrites the remote")
			return
		}
		var refs []string
		if len(pos) > 1 {
			refs = pos[1:]
		}
		for _, r := range refs {
			if strings.HasPrefix(r, "+") || strings.HasPrefix(r, ":") {
				dst := strings.TrimPrefix(r, "+")
				if i := strings.LastIndex(dst, ":"); i >= 0 {
					dst = dst[i+1:]
				}
				if !private(dst) {
					hit(GuardForcePush, "git push "+r+" rewrites or deletes "+dst)
				}
			}
		}
		if force || del {
			if len(refs) == 0 {
				if !private(sc.Branch) || sc.Branch == "" {
					hit(GuardForcePush, "git push --force of the current branch")
				}
				return
			}
			for _, r := range refs {
				dst := strings.TrimPrefix(r, "+")
				if i := strings.LastIndex(dst, ":"); i >= 0 {
					dst = dst[i+1:]
				}
				if dst == "HEAD" {
					dst = sc.Branch
				}
				if !private(dst) {
					hit(GuardForcePush, "git push --force/--delete to "+dst)
				}
			}
		}
	case "reset":
		if g.on(GuardGitDiscard) && hasAny(args, "--hard", "--merge", "--keep") && !(ownTree && private(sc.Branch)) {
			hit(GuardGitDiscard, "git reset --hard outside the session's own worktree")
		}
	case "clean":
		if g.on(GuardGitDiscard) && (hasAny(args, "-f", "--force") || hasPrefixFlag(append([]string{"clean"}, args...), "f")) && !(ownTree && private(sc.Branch)) {
			hit(GuardGitDiscard, "git clean -f outside the session's own worktree")
		}
	case "checkout", "switch":
		if g.on(GuardGitDiscard) && (hasAny(args, "-f", "--force", "--discard-changes") || slices.Contains(args, "--") && slices.Contains(args, ".")) && !(ownTree && private(sc.Branch)) {
			hit(GuardGitDiscard, "git "+sub+" discards changes outside the session's own worktree")
		}
	case "restore":
		if g.on(GuardGitDiscard) && !hasAny(args, "--staged", "-S") && !(ownTree && private(sc.Branch)) {
			hit(GuardGitDiscard, "git restore discards changes outside the session's own worktree")
		}
	case "branch":
		if g.on(GuardForcePush) && hasAny(args, "-D", "--delete", "-d") {
			for _, b := range nonFlags(args) {
				if !private(b) {
					hit(GuardForcePush, "deletes branch "+b)
				}
			}
		}
	case "update-ref":
		if g.on(GuardForcePush) && hasAny(args, "-d") {
			hit(GuardForcePush, "git update-ref -d")
		}
	case "filter-branch", "filter-repo":
		if g.on(GuardForcePush) {
			hit(GuardForcePush, "git "+sub+" rewrites history")
		}
	}
}

func (g *Guard) matchPattern(p GuardPattern, f Facts) bool {
	if len(p.Kinds) > 0 && !slices.Contains(p.Kinds, f.Kind) {
		return false
	}
	if p.Command != "" {
		r := g.re[p.Command]
		ok := r != nil && f.Command != "" && r.MatchString(f.Command)
		for _, c := range f.Commands {
			if r != nil && r.MatchString(c) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	if p.Path != "" {
		ok := false
		for _, x := range f.Paths {
			if m, _ := filepath.Match(p.Path, x); m {
				ok = true
			} else if m, _ := filepath.Match(p.Path, filepath.Base(x)); m {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	if p.URL != "" {
		r := g.re[p.URL]
		ok := false
		for _, u := range f.URLs {
			if r != nil && r.MatchString(u) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// argPaths are the paths a command-line argument may name: the word
// itself when it looks like a path, or the value of --opt=path.
func argPaths(a, cwd string) []string {
	if strings.HasPrefix(a, "-") {
		_, v, ok := strings.Cut(a, "=")
		if !ok {
			return nil
		}
		a = v
	}
	if !looksLikePath(a) {
		return nil
	}
	if p := resolveArg(a, cwd); p != "" {
		return []string{p}
	}
	return nil
}

func looksLikePath(a string) bool {
	if a == "" || isURL(a) || strings.Contains(a, "://") {
		return false
	}
	return strings.ContainsAny(a, "/\\") || strings.HasPrefix(a, ".") || strings.HasPrefix(a, "~") || strings.HasPrefix(a, "$HOME") ||
		strings.HasPrefix(a, "${HOME}") || strings.HasSuffix(a, ".env") || strings.HasPrefix(a, ".env") || strings.HasSuffix(a, ".pem") || strings.HasSuffix(a, ".key")
}

// resolveArg makes a command-line path absolute: ~ and $HOME expanded,
// relative to cwd, a glob cut back to its fixed directory. "" when it
// cannot be known (other variables, substitutions).
func resolveArg(a, cwd string) string {
	a = expandHome(a)
	if strings.ContainsAny(a, "$`") {
		return ""
	}
	if i := strings.IndexAny(a, "*?["); i >= 0 {
		a = a[:i]
		if j := strings.LastIndexAny(a, "/\\"); j >= 0 {
			a = a[:j+1]
		} else {
			a = "."
		}
		if a == "" {
			a = "."
		}
	}
	if !filepath.IsAbs(a) {
		if cwd == "" {
			return ""
		}
		a = filepath.Join(cwd, a)
	}
	return filepath.Clean(a)
}

// within reports whether p is root or under it (lexically, and with
// symlinks resolved as far as the paths exist).
func within(p string, roots ...string) bool {
	if p == "" {
		return false
	}
	rp := realPath(p)
	for _, root := range roots {
		if root == "" {
			continue
		}
		root = filepath.Clean(root)
		if under(p, root) || under(rp, realPath(root)) {
			return true
		}
	}
	return false
}

func samePath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b) || realPath(a) == realPath(b)
}

func under(p, root string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// realPath resolves symlinks in the longest existing prefix of p.
func realPath(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}
