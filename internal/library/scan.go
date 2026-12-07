package library

// What a skill will run, shown before it is imported (after magpie's
// skillscan, MIT, much reduced): its scripts and programs, the network
// endpoints its files name, and lines worth a look (a download piped to
// a shell, reading credentials, text a reader can't see). It reads the
// files only; a finding is something to look at, not a verdict.

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Script is a file of the skill an agent may run.
type Script struct {
	Path string `json:"path"` // inside the skill's folder, with /
	Kind string `json:"kind"` // shell | python | node | ruby | perl | powershell | batch | program | script
	Exec bool   `json:"exec"` // marked executable
}

// Finding is a line worth a look.
type Finding struct {
	Kind string `json:"kind"` // download | credentials | hidden | env
	File string `json:"file"`
	Line int    `json:"line,omitempty"`
	Text string `json:"text"`
}

type scanReport struct {
	Scripts  []Script
	Findings []Finding
	Network  []string
	More     int
}

const (
	scanFileBytes   = 512 << 10 // read of each text file
	scanMaxFindings = 50
	scanMaxNetwork  = 30
)

var scriptExt = map[string]string{
	".sh": "shell", ".bash": "shell", ".zsh": "shell", ".fish": "shell",
	".py": "python", ".js": "node", ".mjs": "node", ".cjs": "node", ".ts": "node",
	".rb": "ruby", ".pl": "perl", ".php": "php", ".lua": "lua",
	".ps1": "powershell", ".psm1": "powershell", ".bat": "batch", ".cmd": "batch",
	".exe": "program", ".dll": "program", ".so": "program", ".dylib": "program", ".wasm": "program", ".jar": "program",
}

var (
	pipeShell   = regexp.MustCompile(`(?i)\b(curl|wget|iwr|invoke-webrequest|irm)\b[^\n|]*\|\s*(sudo\s+)?(ba|z|da)?sh\b|\|\s*iex\b|\b(curl|wget)\b[^\n]*-o[^\n]*&&[^\n]*(chmod\s+\+x|\./)`)
	credentials = regexp.MustCompile(`(~|\$HOME|%USERPROFILE%)/?\.(ssh|aws|gnupg|kube|docker/config|netrc|npmrc|pypirc|config/gh)\b|\bid_(rsa|ed25519|ecdsa)\b|\.git-credentials|Keychain|security find-(generic|internet)-password|\bprintenv\b|os\.environ\b(\.copy|\.items|\))|process\.env\b(\)|;|$)`)
	secretEnv   = regexp.MustCompile(`\b[A-Z][A-Z0-9_]*(TOKEN|SECRET|API_KEY|PASSWORD|PRIVATE_KEY)\b`)
	invisible   = regexp.MustCompile("[\u200b-\u200f\u202a-\u202e\u2060-\u2064\u2066-\u2069\ufeff]|[\U000e0000-\U000e007f]")
)

// scanSkill reads dir's files for scripts and findings.
func scanSkill(dir string) scanReport {
	var r scanReport
	net := map[string]bool{}
	seenEnv := map[string]bool{}
	add := func(f Finding) {
		if len(r.Findings) >= scanMaxFindings {
			r.More++
			return
		}
		if len(f.Text) > 160 {
			f.Text = f.Text[:160] + "…"
		}
		r.Findings = append(r.Findings, f)
	}
	files := 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if rel != "." && skipFile(rel, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if files++; files > maxSkillFiles {
			return filepath.SkipAll
		}
		rel = filepath.ToSlash(rel)
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		head, err := readHead(p, scanFileBytes)
		if err != nil {
			return nil
		}
		exec := fi.Mode()&0o111 != 0
		kind := scriptExt[strings.ToLower(filepath.Ext(p))]
		binary := isProgram(head)
		if binary {
			kind = "program"
		} else if bytes.HasPrefix(head, []byte("#!")) {
			line, _, _ := bytes.Cut(head, []byte("\n"))
			kind = interpreterKind(string(line))
		}
		if kind == "" && exec {
			kind = "script"
		}
		if kind != "" {
			r.Scripts = append(r.Scripts, Script{Path: rel, Kind: kind, Exec: exec})
		}
		if binary || !utf8.Valid(head) && bytes.IndexByte(head, 0) >= 0 {
			return nil
		}
		isCode := kind != "" && kind != "program"
		for i, line := range strings.Split(string(head), "\n") {
			for _, u := range urlInText.FindAllString(line, -1) {
				u = strings.TrimRight(u, ".,;:`*")
				if !net[u] && len(net) < scanMaxNetwork {
					net[u] = true
				}
			}
			switch {
			case pipeShell.MatchString(line):
				add(Finding{Kind: "download", File: rel, Line: i + 1, Text: strings.TrimSpace(line)})
			case credentials.MatchString(line):
				add(Finding{Kind: "credentials", File: rel, Line: i + 1, Text: strings.TrimSpace(line)})
			}
			if invisible.MatchString(line) {
				add(Finding{Kind: "hidden", File: rel, Line: i + 1, Text: visible(strings.TrimSpace(line))})
			}
			if isCode {
				for _, v := range secretEnv.FindAllString(line, -1) {
					if !seenEnv[v] {
						seenEnv[v] = true
						add(Finding{Kind: "env", File: rel, Line: i + 1, Text: "reads " + v})
					}
				}
			}
		}
		return nil
	})
	for u := range net {
		r.Network = append(r.Network, u)
	}
	sort.Strings(r.Network)
	return r
}

func readHead(p string, n int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, n))
}

func isProgram(b []byte) bool {
	for _, m := range [][]byte{{0x7f, 'E', 'L', 'F'}, {0xfe, 0xed, 0xfa, 0xce}, {0xfe, 0xed, 0xfa, 0xcf}, {0xce, 0xfa, 0xed, 0xfe}, {0xcf, 0xfa, 0xed, 0xfe}, {0xca, 0xfe, 0xba, 0xbe}, {0, 'a', 's', 'm'}} {
		if bytes.HasPrefix(b, m) {
			return true
		}
	}
	return len(b) > 64 && bytes.HasPrefix(b, []byte("MZ"))
}

func interpreterKind(shebang string) string {
	s := strings.ToLower(shebang)
	for _, k := range []struct{ word, kind string }{
		{"python", "python"}, {"node", "node"}, {"deno", "node"}, {"bun", "node"}, {"ruby", "ruby"}, {"perl", "perl"},
		{"pwsh", "powershell"}, {"bash", "shell"}, {"zsh", "shell"}, {"/sh", "shell"}, {" sh", "shell"},
	} {
		if strings.Contains(s, k.word) {
			return k.kind
		}
	}
	return "script"
}

// visible shows what can't be seen as <U+XXXX>.
func visible(s string) string {
	return invisible.ReplaceAllStringFunc(s, func(m string) string {
		r, _ := utf8.DecodeRuneInString(m)
		return "<U+" + strings.ToUpper(strings.TrimLeft(hex4(r), "0")) + ">"
	})
}

func hex4(r rune) string {
	const digits = "0123456789abcdef"
	var b [8]byte
	for i := 7; i >= 0; i-- {
		b[i] = digits[r&0xf]
		r >>= 4
	}
	return string(b[:])
}
