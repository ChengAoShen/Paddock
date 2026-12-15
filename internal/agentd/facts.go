package agentd

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"paddock/internal/acp"
)

// Facts are what a permission request is about, pulled out of the ACP
// tool call (kind, title, locations, content, rawInput, _meta) so rules
// and the dangerous-operation guard can match it whatever agent sent it:
//
//   - Claude Code (Paddock's driver, as claude-agent-acp sends it): the
//     request carries toolCallId, title
//     and rawInput; kind, locations and _meta.claudeCode.toolName come with
//     the tool_call update sent just before (merged in by the session).
//     Bash: rawInput.command; Edit/Write/Read: file_path; WebFetch: url;
//     ExitPlanMode: plan (kind switch_mode).
//   - Codex (Paddock's driver, as codex-acp sent it): kind execute with rawInput {command (string or
//     argv, shell prefix stripped or not), cwd, url}; file changes as kind
//     edit with locations and diff content (and rawInput.changes).
//   - Others: whatever of the above they send; the title is the last resort
//     for a command.
type Facts struct {
	// Tool is the agent's own tool name when known (Bash, Edit, Write,
	// Read, WebFetch, ExitPlanMode, mcp__server__tool, ...), else empty.
	Tool string `json:"tool,omitempty"`
	// Kind is the ACP tool kind: read, edit, delete, move, search, execute,
	// think, fetch, switch_mode or other.
	Kind  string `json:"kind,omitempty"`
	Title string `json:"title,omitempty"`
	// Command is the full command line of an execute request and Commands
	// the simple commands in it (split at && || ; | and newlines, shell -c
	// wrappers unwrapped, leading env assignments and sudo-like prefixes
	// kept), each as one string.
	Command  string   `json:"command,omitempty"`
	Commands []string `json:"commands,omitempty"`
	// Cwd is where the command runs (rawInput.cwd, else the session dir).
	Cwd string `json:"cwd,omitempty"`
	// Paths are the absolute paths the request touches (locations, diffs,
	// rawInput file paths); URLs the web addresses.
	Paths []string `json:"paths,omitempty"`
	URLs  []string `json:"urls,omitempty"`
	// ReadOnly: the request only reads (kind read/search/think/fetch, or
	// commands that are all known read-only ones).
	ReadOnly bool `json:"read_only"`
}

// mutating kinds change files.
var editKinds = map[string]bool{"edit": true, "delete": true, "move": true}

// readKinds only look.
var readKinds = map[string]bool{"read": true, "search": true, "think": true, "fetch": true}

// toolKinds guesses the ACP kind from an agent tool name when the request
// has none.
var toolKinds = map[string]string{
	"bash": "execute", "powershell": "execute", "shell": "execute", "exec": "execute", "exec_command": "execute",
	"run_shell_command": "execute", "local_shell": "execute",
	"edit": "edit", "multiedit": "edit", "write": "edit", "notebookedit": "edit", "apply_patch": "edit",
	"write_file": "edit", "replace": "edit", "str_replace_editor": "edit",
	"read": "read", "read_file": "read", "notebookread": "read", "view": "read", "ls": "read", "list_directory": "read",
	"glob": "search", "grep": "search", "search": "search", "find": "search",
	"webfetch": "fetch", "web_fetch": "fetch", "websearch": "fetch", "web_search": "fetch", "fetch": "fetch",
	"exitplanmode": "switch_mode", "enterplanmode": "switch_mode",
	"task": "think", "agent": "think", "todowrite": "think",
}

// ExtractFacts reads a tool call. dir is the session's working directory
// (relative paths are resolved against the command's cwd, else dir).
func ExtractFacts(tc acp.ToolCall, dir string) Facts {
	f := Facts{Kind: tc.Kind, Title: tc.Title, Tool: metaToolName(tc.Meta)}
	var in map[string]any
	if len(tc.RawInput) > 0 {
		var v any
		if json.Unmarshal(tc.RawInput, &v) == nil {
			switch x := v.(type) {
			case map[string]any:
				in = x
			case string:
				in = map[string]any{"command": x}
			case []any:
				in = map[string]any{"command": x}
			}
		}
	}
	if f.Tool == "" {
		f.Tool = str(in, "tool_name", "toolName", "tool")
	}
	if f.Kind == "" && f.Tool != "" {
		f.Kind = toolKinds[strings.ToLower(f.Tool)]
	}
	f.Cwd = dir
	if c := str(in, "cwd", "workdir", "working_directory", "directory"); c != "" && filepath.IsAbs(expandHome(c)) {
		f.Cwd = filepath.Clean(expandHome(c))
	}
	// The command line.
	if in != nil {
		for _, k := range []string{"command", "cmd", "commands", "script", "argv"} {
			if v, ok := in[k]; ok {
				if c := commandString(v); c != "" {
					f.Command = c
					break
				}
			}
		}
	}
	if f.Kind == "" && f.Command != "" {
		f.Kind = "execute"
	}
	if f.Command == "" && f.Kind == "execute" {
		f.Command = titleCommand(tc.Title)
	}
	if f.Command != "" {
		f.Commands = SplitCommands(f.Command)
	}
	// Paths.
	paths := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || strings.Contains(p, "\n") {
			return
		}
		if strings.HasPrefix(p, "file://") {
			if u, err := url.Parse(p); err == nil {
				p = u.Path
			}
		}
		p = expandHome(p)
		if !filepath.IsAbs(p) {
			if f.Cwd == "" {
				return
			}
			p = filepath.Join(f.Cwd, p)
		}
		paths[filepath.Clean(p)] = true
	}
	for _, l := range tc.Locations {
		add(l.Path)
	}
	for _, c := range tc.Content {
		if c.Type == "diff" && c.Path != "" {
			add(c.Path)
		}
	}
	for _, k := range []string{"file_path", "filePath", "path", "notebook_path", "absolute_path", "target_file", "source", "destination", "new_path", "old_path", "dir_path"} {
		if s := str(in, k); s != "" && !isURL(s) {
			add(s)
		}
	}
	for _, k := range []string{"paths", "files", "file_paths"} {
		if list, ok := in[k].([]any); ok {
			for _, x := range list {
				if s, ok := x.(string); ok {
					add(s)
				} else if m, ok := x.(map[string]any); ok {
					add(str(m, "path", "file_path"))
				}
			}
		}
	}
	if ch, ok := in["changes"].(map[string]any); ok { // Codex apply_patch
		for p := range ch {
			add(p)
		}
	}
	if p := str(in, "patch", "input"); strings.Contains(p, "*** ") {
		for _, m := range patchFileRE.FindAllStringSubmatch(p, -1) {
			add(m[1])
		}
	}
	for p := range paths {
		f.Paths = append(f.Paths, p)
	}
	sort.Strings(f.Paths)
	// URLs.
	urls := map[string]bool{}
	for _, k := range []string{"url", "uri", "href"} {
		if s := str(in, k); isURL(s) {
			urls[s] = true
		}
	}
	for _, c := range f.Commands {
		for _, u := range urlRE.FindAllString(c, -1) {
			urls[u] = true
		}
	}
	for u := range urls {
		f.URLs = append(f.URLs, u)
	}
	sort.Strings(f.URLs)
	if f.Kind == "" {
		switch {
		case len(f.URLs) > 0:
			f.Kind = "fetch"
		case len(f.Paths) > 0 && str(in, "content", "new_string", "old_string") != "":
			f.Kind = "edit"
		}
	}
	// Read-only?
	switch {
	case readKinds[f.Kind]:
		f.ReadOnly = true
	case f.Kind == "execute" && len(f.Commands) > 0:
		f.ReadOnly = codexReadOnly(in)
		if !f.ReadOnly {
			f.ReadOnly = true
			for _, c := range f.Commands {
				if !readOnlyCommand(c) {
					f.ReadOnly = false
					break
				}
			}
		}
	}
	return f
}

var (
	patchFileRE = regexp.MustCompile(`(?m)^\*\*\* (?:Add|Update|Delete) File: (.+)$`)
	urlRE       = regexp.MustCompile(`https?://[^\s'"<>|;&)]+`)
)

func isURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// metaToolName is _meta.claudeCode.toolName (or a toolName at the top).
func metaToolName(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var m struct {
		ToolName   string `json:"toolName"`
		ClaudeCode struct {
			ToolName string `json:"toolName"`
		} `json:"claudeCode"`
	}
	_ = json.Unmarshal(raw, &m)
	if m.ClaudeCode.ToolName != "" {
		return m.ClaudeCode.ToolName
	}
	return m.ToolName
}

// codexReadOnly: Codex marks each part of a command it parsed
// (parsed_cmd / commandActions: read, list_files, search, unknown).
func codexReadOnly(in map[string]any) bool {
	for _, k := range []string{"parsed_cmd", "parsedCmd", "commandActions"} {
		list, ok := in[k].([]any)
		if !ok || len(list) == 0 {
			continue
		}
		for _, x := range list {
			m, _ := x.(map[string]any)
			switch str(m, "type") {
			case "read", "list_files", "listFiles", "search":
			default:
				return false
			}
		}
		return true
	}
	return false
}

func str(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// commandString turns a command given as a string or an argv list into
// one command line.
func commandString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case []any:
		var parts []string
		for _, p := range x {
			s, ok := p.(string)
			if !ok {
				continue
			}
			parts = append(parts, s)
		}
		// ["bash", "-lc", "script"]: the script is the command.
		if len(parts) >= 3 && isShell(parts[0]) && isDashC(parts[1]) {
			return strings.TrimSpace(strings.Join(parts[2:], " "))
		}
		var b []string
		for _, p := range parts {
			b = append(b, shellQuote(p))
		}
		return strings.Join(b, " ")
	}
	return ""
}

// titleCommand recovers a command from a title such as "`ls -la`" or
// "Run git status".
func titleCommand(t string) string {
	t = strings.TrimSpace(t)
	if i := strings.Index(t, "`"); i >= 0 {
		if j := strings.LastIndex(t, "`"); j > i {
			return strings.TrimSpace(t[i+1 : j])
		}
	}
	for _, p := range []string{"Run ", "Running ", "Execute ", "run ", "$ "} {
		if strings.HasPrefix(t, p) {
			return strings.TrimSpace(t[len(p):])
		}
	}
	return t
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`&|;<>()*?[]{}~#!") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func isShell(s string) bool {
	switch filepath.Base(s) {
	case "sh", "bash", "zsh", "dash", "ksh", "fish", "pwsh", "powershell", "cmd", "cmd.exe", "powershell.exe":
		return true
	}
	return false
}

func isDashC(s string) bool {
	switch s {
	case "-c", "-lc", "-cl", "-ic", "-ci", "-Command", "-command", "/c", "/C":
		return true
	}
	return false
}

func expandHome(p string) string {
	home, _ := os.UserHomeDir()
	if home == "" {
		return p
	}
	switch {
	case p == "~":
		return home
	case strings.HasPrefix(p, "~/"):
		return filepath.Join(home, p[2:])
	case p == "$HOME" || p == "${HOME}":
		return home
	case strings.HasPrefix(p, "$HOME/"):
		return filepath.Join(home, p[6:])
	case strings.HasPrefix(p, "${HOME}/"):
		return filepath.Join(home, p[8:])
	}
	return p
}

// ---- shell parsing ----

// shellWord is a word of a command with whether any of it was quoted.
type token struct {
	s      string
	op     bool // an operator: && || ; | & newline ( )
	quoted bool
}

// lex splits a shell command line into words and operators. It handles
// single and double quotes, backslash escapes, comments, and keeps $(...)
// and `...` substitutions as part of their word (Subst reads them).
func lex(s string) []token {
	var out []token
	var cur strings.Builder
	inWord, quoted := false, false
	flush := func() {
		if inWord {
			out = append(out, token{s: cur.String(), quoted: quoted})
		}
		cur.Reset()
		inWord, quoted = false, false
	}
	r := []rune(s)
	for i := 0; i < len(r); i++ {
		c := r[i]
		switch {
		case c == '\\' && i+1 < len(r):
			if r[i+1] == '\n' {
				i++
				continue
			}
			cur.WriteRune(r[i+1])
			inWord = true
			i++
		case c == '\'':
			j := i + 1
			for j < len(r) && r[j] != '\'' {
				j++
			}
			cur.WriteString(string(r[i+1 : min(j, len(r))]))
			inWord, quoted = true, true
			i = j
		case c == '"':
			j := i + 1
			for j < len(r) && r[j] != '"' {
				if r[j] == '\\' && j+1 < len(r) {
					j++
				}
				j++
			}
			inner := string(r[i+1 : min(j, len(r))])
			inner = strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\$`, `$`, "\\`", "`").Replace(inner)
			cur.WriteString(inner)
			inWord, quoted = true, true
			i = j
		case c == '$' && i+1 < len(r) && r[i+1] == '(':
			depth, j := 0, i+1
			for ; j < len(r); j++ {
				if r[j] == '(' {
					depth++
				} else if r[j] == ')' {
					depth--
					if depth == 0 {
						break
					}
				}
			}
			cur.WriteString(string(r[i:min(j+1, len(r))]))
			inWord = true
			i = j
		case c == '`':
			j := i + 1
			for j < len(r) && r[j] != '`' {
				j++
			}
			cur.WriteString(string(r[i:min(j+1, len(r))]))
			inWord = true
			i = j
		case c == '#' && !inWord:
			for i < len(r) && r[i] != '\n' {
				i++
			}
			i--
		case c == ' ' || c == '\t' || c == '\r':
			flush()
		case c == '\n' || c == ';' || c == '(' || c == ')':
			flush()
			out = append(out, token{s: string(c), op: true})
		case c == '&' && inWord && strings.HasSuffix(cur.String(), ">"):
			cur.WriteRune(c) // 2>&1, >&2
		case c == '&' || c == '|':
			flush()
			if i+1 < len(r) && r[i+1] == c {
				out = append(out, token{s: string(c) + string(c), op: true})
				i++
			} else if c == '|' && i+1 < len(r) && r[i+1] == '&' {
				out = append(out, token{s: "|", op: true})
				i++
			} else if c == '&' && i+1 < len(r) && r[i+1] == '>' {
				cur.WriteString("&>")
				inWord = true
				i++
			} else {
				out = append(out, token{s: string(c), op: true})
			}
		default:
			cur.WriteRune(c)
			inWord = true
		}
	}
	flush()
	return out
}

// Words splits one simple command into its words (unquoted).
func Words(cmd string) []string {
	var out []string
	for _, t := range lex(cmd) {
		if !t.op {
			out = append(out, t.s)
		}
	}
	return out
}

// SplitCommands splits a command line into simple commands: at && || ;
// | & and newlines, unwrapping sh -c / bash -lc scripts, eval strings and
// $(...) / `...` substitutions (each added as commands of their own).
func SplitCommands(line string) []string {
	var out []string
	splitInto(line, &out, 0)
	return out
}

func splitInto(line string, out *[]string, depth int) {
	if depth > 4 {
		return
	}
	var words []token
	emit := func() {
		if len(words) == 0 {
			return
		}
		var parts []string
		for _, w := range words {
			if w.quoted {
				parts = append(parts, shellQuote(w.s))
			} else {
				parts = append(parts, w.s)
			}
		}
		// Unwrap shell -c 'script' and eval 'script'.
		plain := make([]string, len(words))
		for i, w := range words {
			plain[i] = w.s
		}
		args := stripPrefixes(plain)
		switch {
		case len(args) >= 3 && isShell(args[0]) && isDashC(args[1]):
			splitInto(args[2], out, depth+1)
		case len(args) >= 2 && args[0] == "eval":
			splitInto(strings.Join(args[1:], " "), out, depth+1)
		default:
			*out = append(*out, strings.Join(parts, " "))
		}
		for _, w := range words {
			for _, sub := range substitutions(w.s) {
				splitInto(sub, out, depth+1)
			}
		}
		words = nil
	}
	for _, t := range lex(line) {
		if t.op {
			emit()
			continue
		}
		words = append(words, t)
	}
	emit()
}

// substitutions finds $(...) and `...` in a word.
func substitutions(w string) []string {
	var out []string
	for i := 0; i < len(w); i++ {
		if w[i] == '$' && i+1 < len(w) && w[i+1] == '(' {
			depth := 0
			for j := i + 1; j < len(w); j++ {
				if w[j] == '(' {
					depth++
				} else if w[j] == ')' {
					depth--
					if depth == 0 {
						out = append(out, w[i+2:j])
						i = j
						break
					}
				}
			}
		} else if w[i] == '`' {
			if j := strings.IndexByte(w[i+1:], '`'); j >= 0 {
				out = append(out, w[i+1:i+1+j])
				i += j + 1
			}
		}
	}
	return out
}

// stripPrefixes drops leading VAR=value assignments and wrappers that run
// the rest as the command (sudo, env, command, nohup, time, nice, exec,
// xargs, timeout N, doas), returning the real command's argv.
func stripPrefixes(args []string) []string {
	for len(args) > 0 {
		a := args[0]
		switch {
		case strings.Contains(a, "=") && !strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "="):
			k, _, _ := strings.Cut(a, "=")
			if !validEnvName(k) {
				return args
			}
			args = args[1:]
		case a == "sudo" || a == "doas" || a == "env" || a == "command" || a == "builtin" || a == "nohup" || a == "time" ||
			a == "exec" || a == "nice" || a == "xargs" || a == "stdbuf" || a == "caffeinate":
			args = args[1:]
			for len(args) > 0 && strings.HasPrefix(args[0], "-") { // sudo -u x, env -i, nice -n 5
				opt := args[0]
				args = args[1:]
				if len(args) > 0 && (opt == "-u" || opt == "-n" || opt == "-g" || opt == "-C") {
					args = args[1:]
				}
			}
		case a == "timeout" || a == "gtimeout":
			args = args[1:]
			for len(args) > 0 && strings.HasPrefix(args[0], "-") {
				args = args[1:]
			}
			if len(args) > 0 {
				args = args[1:] // the duration
			}
		default:
			return args
		}
	}
	return args
}

func validEnvName(k string) bool {
	if k == "" {
		return false
	}
	for i, c := range k {
		if !(c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// readOnlyCommand reports whether a simple command only reads.
func readOnlyCommand(cmd string) bool {
	w := stripPrefixes(Words(cmd))
	if len(w) == 0 {
		return true
	}
	if len(redirectTargets(w)) > 0 {
		return false // writes a file
	}
	for _, x := range w[1:] {
		// Command substitution, process substitution and variables run or
		// read something the words do not show.
		if strings.ContainsAny(x, "$`") || strings.HasPrefix(x, "<(") || strings.HasPrefix(x, ">(") {
			return false
		}
	}
	if strings.ContainsAny(w[0], "/$`=") {
		return false // a program by path (./cat) is not the tool of that name
	}
	name := w[0]
	switch name {
	case "ls", "cat", "head", "tail", "wc", "pwd", "echo", "printf", "grep", "egrep", "fgrep", "rg", "ag",
		"which", "whereis", "type", "file", "stat", "du", "df", "diff", "cmp", "cut", "tr", "nl",
		"basename", "dirname", "realpath", "readlink", "whoami", "id", "uname",
		"true", "false", "test", "[", "column", "bat", "md5sum", "sha256sum", "shasum", "od", "hexdump",
		"strings", "ps", "uptime", "free", "lsof", "seq", "cd":
		if name == "rg" && hasAnyPrefix(w[1:], "--pre", "--hostname-bin") {
			return false
		}
		return true
	case "hostname", "date":
		return len(w) == 1 || (name == "date" && !hasAnyPrefix(w[1:], "-s", "--set", "-f"))
	case "sort":
		return !hasAnyPrefix(w[1:], "-o", "--output") && !hasAnyShort(w[1:], 'o')
	case "uniq":
		return len(nonFlags(w[1:])) < 2 // uniq in out writes out
	case "tree":
		return !hasAnyPrefix(w[1:], "-o", "--output")
	case "fd":
		return !hasAnyPrefix(w[1:], "-x", "-X", "--exec")
	case "jq", "yq":
		return !hasAnyPrefix(w[1:], "-i", "--inplace", "--in-place")
	case "find":
		for _, x := range w[1:] {
			switch x {
			case "-delete", "-exec", "-execdir", "-ok", "-okdir", "-fprint", "-fprintf", "-fls":
				return false
			}
		}
		return true
	case "sed":
		for _, x := range w[1:] {
			if strings.HasPrefix(x, "-i") || x == "--in-place" || strings.HasPrefix(x, "--in-place") {
				return false
			}
		}
		// The script's w, e and r commands write a file, run a command or
		// read one; a script with such a letter is not judged read-only.
		if f := nonFlags(w[1:]); len(f) > 0 && strings.ContainsAny(f[0], "weWErR") {
			return false
		}
		return true
	case "git":
		for _, x := range w[1:] {
			if x == "-c" || strings.HasPrefix(x, "--output") || strings.HasPrefix(x, "--ext-diff") || x == "-O" ||
				strings.HasPrefix(x, "--open-files-in-pager") || strings.HasPrefix(x, "--exec-path") || strings.HasPrefix(x, "--textconv") {
				return false // runs a program or writes a file
			}
		}
		sub := gitSubcommand(w)
		switch sub {
		case "status", "log", "diff", "show", "blame", "rev-parse", "ls-files", "ls-tree", "describe", "shortlog",
			"cat-file", "grep", "reflog", "remote", "config", "rev-list", "merge-base", "name-rev", "whatchanged", "help", "version":
			if sub == "config" || sub == "remote" {
				for _, x := range w {
					switch x {
					case "--add", "--unset", "--unset-all", "--replace-all", "add", "remove", "rm", "rename", "set-url", "--global", "--system":
						return false
					}
				}
				if sub == "config" && len(nonFlags(w[2:])) >= 2 {
					return false // git config key value
				}
			}
			return true
		case "branch", "tag":
			return len(nonFlags(w[2:])) == 0 && !hasAny(w, "-d", "-D", "-m", "-M", "--delete", "-f", "--force")
		}
		return false
	case "go":
		if len(w) > 1 && w[1] == "env" && (hasAny(w, "-w", "-u")) {
			return false
		}
		return len(w) > 1 && (w[1] == "version" || w[1] == "env" || w[1] == "list" || w[1] == "doc" || w[1] == "vet")
	case "npm", "pnpm", "yarn":
		return len(w) > 1 && (w[1] == "ls" || w[1] == "list" || w[1] == "view" || w[1] == "outdated" || w[1] == "--version" || w[1] == "-v")
	}
	return false
}

var redirectRE = regexp.MustCompile(`^(?:\d*|&)>>?\|?(.*)$`)

// redirectTargets are the files a command's output redirections write
// (not /dev/null or another descriptor).
func redirectTargets(w []string) []string {
	var out []string
	for i, x := range w {
		m := redirectRE.FindStringSubmatch(x)
		if m == nil {
			continue
		}
		t := m[1]
		if t == "" && i+1 < len(w) {
			t = w[i+1]
		}
		if t == "" || strings.HasPrefix(t, "&") || t == "/dev/null" || t == "/dev/stderr" || t == "/dev/stdout" {
			continue
		}
		out = append(out, t)
	}
	return out
}

func nonFlags(w []string) []string {
	var out []string
	for _, x := range w {
		if !strings.HasPrefix(x, "-") {
			out = append(out, x)
		}
	}
	return out
}

func hasAny(w []string, opts ...string) bool {
	for _, x := range w {
		for _, o := range opts {
			if x == o {
				return true
			}
		}
	}
	return false
}

// gitSubcommand is the subcommand of a git argv, skipping global options
// (-C dir, -c k=v, --git-dir=..., --no-pager).
func gitSubcommand(w []string) string {
	for i := 1; i < len(w); i++ {
		x := w[i]
		switch {
		case x == "-C" || x == "-c" || x == "--git-dir" || x == "--work-tree" || x == "--namespace":
			i++
		case strings.HasPrefix(x, "-"):
		default:
			return x
		}
	}
	return ""
}

// gitArgs is the argv after the subcommand, and the -C directory if any.
func gitArgs(w []string) (sub string, args []string, dir string) {
	for i := 1; i < len(w); i++ {
		x := w[i]
		switch {
		case x == "-C" && i+1 < len(w):
			dir = w[i+1]
			i++
		case x == "-c" || x == "--git-dir" || x == "--work-tree" || x == "--namespace":
			i++
		case strings.HasPrefix(x, "-"):
		default:
			return x, w[i+1:], dir
		}
	}
	return "", nil, dir
}

// hasAnyPrefix: some word starts with one of the prefixes.
func hasAnyPrefix(w []string, prefixes ...string) bool {
	for _, x := range w {
		for _, p := range prefixes {
			if strings.HasPrefix(x, p) {
				return true
			}
		}
	}
	return false
}

// hasAnyShort: some short-option group (-abc) holds the letter.
func hasAnyShort(w []string, c rune) bool {
	for _, x := range w {
		if len(x) > 1 && x[0] == '-' && x[1] != '-' && strings.ContainsRune(x, c) {
			return true
		}
	}
	return false
}

// TitleCommand is titleCommand for other packages.
func TitleCommand(t string) string { return titleCommand(t) }
