package agentcfg

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const base = "http://127.0.0.1:3535"

// sandbox is a machine with an empty home and no agents on PATH: nothing
// here reads or writes the real home.
func sandbox(t *testing.T) Env {
	t.Helper()
	h := t.TempDir()
	return Env{GOOS: "darwin", Home: h, Paddock: filepath.Join(h, ".paddock"),
		Getenv:   func(string) string { return "" },
		LookPath: func(string) (string, error) { return "", errors.New("not found") }}
}

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Every agent can be wired from nothing, reads back as on the gateway with
// the model, and restores to nothing: no file Paddock created is left.
func TestWireEveryAgentFromScratch(t *testing.T) {
	for _, a := range Agents {
		if a.wire == nil {
			continue
		}
		t.Run(a.ID, func(t *testing.T) {
			e := sandbox(t)
			tg := Target{Model: "copilot/claude-sonnet-5.5", Base: base, Key: "paddock", Gateway: true}
			if _, err := Use(e, a, tg, false); err != nil {
				t.Fatal(err)
			}
			st := a.state(e, base)
			if !st.Gateway || st.Model != tg.Model {
				t.Fatalf("state %+v", st)
			}
			if _, err := Restore(e, a, false, false); err != nil {
				t.Fatal(err)
			}
			var left []string
			filepath.Walk(e.Home, func(p string, fi os.FileInfo, err error) error {
				if err == nil && !fi.IsDir() {
					left = append(left, p)
				}
				return nil
			})
			if len(left) > 0 {
				t.Fatalf("left behind: %v", left)
			}
		})
	}
}

// Existing configs keep every byte of the user's through use and restore.
func TestRestoreIsExact(t *testing.T) {
	cases := map[string]struct{ file, src string }{
		"claude": {".claude/settings.json", "{\n  // mine\n  \"model\": \"opus\",\n  \"env\": {\"FOO\": \"1\"},\n  \"theme\": \"dark\"\n}\n"},
		"codex": {".codex/config.toml", "# my codex\nmodel = \"gpt-5.5\"\n\n[model_providers.other]\nname = \"x\"\n\n" +
			"[mcp_servers.docs]\ncommand = \"npx\"\nargs = [\"-y\", \"docs\"]\n"},
		"goose":    {".config/goose/config.yaml", "GOOSE_PROVIDER: openai\nGOOSE_MODEL: gpt-4o\nextensions:\n  developer:\n    enabled: true\n"},
		"opencode": {".config/opencode/opencode.json", "{\n  \"$schema\": \"https://opencode.ai/config.json\",\n  \"provider\": {\"x\": {}},\n  \"model\": \"x/y\"\n}\n"},
		"qwen":     {".qwen/settings.json", "{\"modelProviders\": {\"openai\": [{\"id\": \"mine\", \"envKey\": \"K\"}]}}\n"},
		"droid":    {".factory/settings.json", "{\n  \"customModels\": [{\"id\": \"custom:mine\", \"model\": \"m\"}]\n}\n"},
		"kimi":     {".kimi-code/config.toml", "default_model = \"k2\"\n\n[models.k2]\nprovider = \"kimi\"\nmodel = \"k2\"\n"},
	}
	for id, c := range cases {
		t.Run(id, func(t *testing.T) {
			e := sandbox(t)
			path := filepath.Join(e.Home, c.file)
			write(t, path, c.src)
			a := Find(id)
			if _, err := Use(e, a, Target{Model: "group/coding", Base: base, Key: "paddock", Gateway: true}, false); err != nil {
				t.Fatal(err)
			}
			if readFile(t, path) == c.src {
				t.Fatal("nothing written")
			}
			// a second use (another model) keeps the first original
			if _, err := Use(e, a, Target{Model: "openai/gpt-5.5", Base: base, Key: "paddock", Gateway: true}, false); err != nil {
				t.Fatal(err)
			}
			if st := a.state(e, base); st.Model != "openai/gpt-5.5" || !st.Gateway {
				t.Fatalf("state %+v", st)
			}
			if _, err := Restore(e, a, false, false); err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, path); got != c.src {
				t.Fatalf("restored:\n%s\nwant:\n%s", got, c.src)
			}
			if m, _ := LoadManifest(e, id); m != nil {
				t.Fatal("manifest left")
			}
		})
	}
}

// A change made after Paddock's write survives restore: only Paddock's
// keys are put back.
func TestRestoreKeepsLaterChanges(t *testing.T) {
	e := sandbox(t)
	path := filepath.Join(e.Home, ".codex", "config.toml")
	write(t, path, "model = \"gpt-5.5\"\n")
	a := Find("codex")
	if _, err := Use(e, a, Target{Model: "group/coding", Base: base, Key: "paddock"}, false); err != nil {
		t.Fatal(err)
	}
	write(t, path, readFile(t, path)+"\n[features]\nweb_search = true\n")
	ch, err := Restore(e, a, false, false)
	if err != nil {
		t.Fatal(err)
	}
	got := readFile(t, path)
	if !strings.Contains(ch[0].Note, "only Paddock's keys") || got != "model = \"gpt-5.5\"\n\n[features]\nweb_search = true\n" {
		t.Fatalf("%q\n%s", ch[0].Note, got)
	}
}

// Claude Code goes through the gateway; --direct (Gateway false) takes it off.
func TestClaudeGatewayAndDirect(t *testing.T) {
	e := sandbox(t)
	a := Find("claude")
	if _, err := Use(e, a, Target{Model: "copilot/gpt-5.5", Base: base, Key: "paddock"}, false); err == nil {
		t.Fatal("a gateway model with --direct was accepted")
	}
	if _, err := Use(e, a, Target{Model: "copilot/gpt-5.5", Base: base, Key: "paddock", Gateway: true}, false); err != nil {
		t.Fatal(err)
	}
	// back to its own sign-in: the gateway keys go, the model stays its own
	if _, err := Use(e, a, Target{Model: "opus", Base: base, Key: "paddock"}, false); err != nil {
		t.Fatal(err)
	}
	st := a.state(e, base)
	got := readFile(t, a.Files(e).Config)
	if st.Gateway || st.Model != "opus" || strings.Contains(got, "ANTHROPIC") {
		t.Fatalf("%+v\n%s", st, got)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	e := sandbox(t)
	ch, err := Use(e, Find("codex"), Target{Model: "m", Base: base, Key: "paddock"}, true)
	if err != nil || len(ch) != 1 {
		t.Fatal(err, ch)
	}
	if _, err := os.Stat(ch[0].Path); err == nil {
		t.Fatal("dry run wrote")
	}
}

func TestDetectAndInstallers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	e := sandbox(t)
	bin := filepath.Join(t.TempDir(), "codex")
	write(t, bin, "#!/bin/sh\necho 'codex-cli 0.174.0'\n")
	os.Chmod(bin, 0o755)
	e.LookPath = func(n string) (string, error) {
		switch n {
		case "codex":
			return bin, nil
		case "npm":
			return "/usr/bin/npm", nil
		}
		return "", errors.New("no")
	}
	d := Detect(e, Find("codex"))
	if !d.Installed || d.Version != "0.174.0" {
		t.Fatalf("%+v", d)
	}
	ins := Installers(e, Find("codex"))
	if ins[0].Via != "npm" || ins[1].Via != "script" || ins[len(ins)-1].Via != "brew" {
		t.Fatalf("%+v", ins)
	}
	e.GOOS = "windows"
	for _, in := range Installers(e, Find("claude")) {
		if in.Via == "brew" || strings.Contains(in.Cmd, "install.sh") {
			t.Fatalf("unix installer on windows: %+v", in)
		}
	}
}

func TestPathsPerOS(t *testing.T) {
	e := sandbox(t)
	e.GOOS = "windows"
	e.Getenv = func(k string) string {
		return map[string]string{"APPDATA": `C:\Users\u\AppData\Roaming`, "LOCALAPPDATA": `C:\Users\u\AppData\Local`}[k]
	}
	if p := Find("goose").Files(e).Config; !strings.Contains(p, filepath.Join("Block", "goose", "config")) {
		t.Fatal(p)
	}
	// Crush's config is under .config on Windows too; Local holds its data file
	if p := Find("crush").Files(e).Config; p != filepath.Join(e.Home, ".config", "crush", "crush.json") {
		t.Fatal(p)
	}
	if p := crushData(e); p != filepath.Join(`C:\Users\u\AppData\Local`, "crush", "crush.json") {
		t.Fatal(p)
	}
	e.Getenv = func(k string) string { return map[string]string{"CODEX_HOME": "/x/codex"}[k] }
	if p := Find("codex").Files(e).Config; p != filepath.Join("/x/codex", "config.toml") {
		t.Fatal(p)
	}
}

// Re-wiring Kimi to another model takes the earlier model's table out:
// only the model in use stays in Kimi's list; the user's own stay.
func TestKimiRewireDropsOldModel(t *testing.T) {
	e := sandbox(t)
	path := filepath.Join(e.Home, ".kimi-code", "config.toml")
	write(t, path, "default_model = \"k2\"\n\n[models.k2]\nprovider = \"kimi\"\nmodel = \"k2\"\n")
	a := Find("kimi")
	for _, m := range []string{"fake/gemini-2.5-pro", "fake/gpt-oss-120b"} {
		if _, err := Use(e, a, Target{Model: m, Base: base, Key: "paddock", Gateway: true}, false); err != nil {
			t.Fatal(err)
		}
	}
	got := readFile(t, path)
	if strings.Contains(got, "gemini-2.5-pro") || !strings.Contains(got, `[models."paddock/fake/gpt-oss-120b"]`) || !strings.Contains(got, "[models.k2]") {
		t.Fatalf("%s", got)
	}
	if _, err := Restore(e, a, false, false); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != "default_model = \"k2\"\n\n[models.k2]\nprovider = \"kimi\"\nmodel = \"k2\"\n" {
		t.Fatalf("restored:\n%s", got)
	}
}

// Paddock puts a wiring back by itself only when that is safe (0.0.23,
// A5): a complete record and every file as Paddock left it. A file
// changed since, or a record without its copy, is left alone and its
// state reported.
func TestRestoreOnlyWhenSafe(t *testing.T) {
	e := sandbox(t)
	a := Find("opencode")
	path := a.Files(e).Config
	orig := `{"model":"anthropic/claude-x"}` + "\n"
	use := func() {
		t.Helper()
		write(t, path, orig)
		if _, err := Use(e, a, Target{Model: "group/coding", Gateway: true, Base: base, Key: "paddock"}, false); err != nil {
			t.Fatal(err)
		}
	}
	if st := UndoStateOf(e, a); st != "" {
		t.Fatalf("not wired: %q", st)
	}
	use()
	if st := UndoStateOf(e, a); st != UndoSafe {
		t.Fatalf("as Paddock left it: %q", st)
	}
	if _, st, err := RestoreIfSafe(e, a, false); err != nil || st != UndoSafe || readFile(t, path) != orig {
		t.Fatalf("safe: %q %v\n%s", st, err, readFile(t, path))
	}
	if m, _ := LoadManifest(e, a.ID); m != nil {
		t.Fatal("record left")
	}

	use()
	changed := readFile(t, path) + "\n"
	write(t, path, changed)
	if ch, st, err := RestoreIfSafe(e, a, false); err != nil || st != UndoChanged || ch != nil || readFile(t, path) != changed {
		t.Fatalf("changed: %q %v %v", st, ch, err)
	}
	if m, _ := LoadManifest(e, a.ID); m == nil {
		t.Fatal("record dropped")
	}
	if _, err := Restore(e, a, false, false); err != nil { // the person's 恢复
		t.Fatal(err)
	}

	use()
	m, _ := LoadManifest(e, a.ID)
	wired := readFile(t, path)
	if err := os.Remove(filepath.Join(e.dir(a.ID), "backup", m.Files[0].Backup)); err != nil {
		t.Fatal(err)
	}
	if _, st, err := RestoreIfSafe(e, a, false); err != nil || st != UndoIncomplete || readFile(t, path) != wired {
		t.Fatalf("incomplete: %q %v", st, err)
	}
}
