package edit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func open(t *testing.T, f Format, s string) Doc {
	t.Helper()
	d, err := Open(f, []byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func want(t *testing.T, d Doc, exp string) {
	t.Helper()
	if got := string(d.Bytes()); got != exp {
		t.Fatalf("got:\n%s\nwant:\n%s", got, exp)
	}
}

func TestJSONCKeepsComments(t *testing.T) {
	src := `{
  // the model
  "model": "opus", // inline
  "env": {
    "A": "1",
  },
  /* block */
  "theme": "dark"
}
`
	d := open(t, JSON, src)
	must(t, d.Set("sonnet", "model"))
	must(t, d.Set("http://x", "env", "BASE"))
	must(t, d.Set(map[string]any{"k": true}, "new", "deep"))
	want(t, d, `{
  // the model
  "model": "sonnet", // inline
  "env": {
    "A": "1",
    "BASE": "http://x"
  },
  /* block */
  "theme": "dark",
  "new": {
    "deep": {
      "k": true
    }
  }
}
`)
	if s, _ := d.Str("env", "BASE"); s != "http://x" {
		t.Fatal(s)
	}
	// deleting what was added gives the original back
	must(t, d.Delete("new"))
	must(t, d.Delete("env", "BASE"))
	must(t, d.Set(Raw(`"opus"`), "model"))
	want(t, d, strings.Replace(src, `"A": "1",`, `"A": "1"`, 1))
}

func TestJSONDeleteLastAndEmpty(t *testing.T) {
	d := open(t, JSON, "{\n  \"a\": 1,\n  \"b\": 2\n}\n")
	must(t, d.Delete("b"))
	want(t, d, "{\n  \"a\": 1\n}\n")
	must(t, d.Delete("a"))
	must(t, d.Set("x", "c"))
	want(t, d, "{\n  \"c\": \"x\"\n}\n")
	d = open(t, JSON, "")
	must(t, d.Set(1, "n"))
	want(t, d, "{\n  \"n\": 1\n}\n")
	d = open(t, JSON, `{"a":1,"b":2}`)
	must(t, d.Delete("a"))
	want(t, d, `{"b":2}`)
}

func TestTOML(t *testing.T) {
	src := `# my codex
model = "gpt-5" # pick

[features]
web = true

[mcp_servers.docs]
command = "npx"
args = [
  "-y", # comment
  "docs",
]
`
	d := open(t, TOML, src)
	must(t, d.Set("paddock", "model_provider"))
	must(t, d.Set("group/coding", "model"))
	must(t, d.Set(map[string]any{"name": "Paddock", "base_url": "http://127.0.0.1:3535/v1"}, "model_providers", "paddock"))
	must(t, d.Set("x", "mcp_servers", "docs", "cwd"))
	got := string(d.Bytes())
	for _, s := range []string{
		"model = \"group/coding\" # pick\nmodel_provider = \"paddock\"\n\n[features]",
		"\"docs\",\n]\ncwd = \"x\"\n",
		"[model_providers.paddock]\nbase_url = \"http://127.0.0.1:3535/v1\"\nname = \"Paddock\"\n",
	} {
		if !strings.Contains(got, s) {
			t.Fatalf("missing %q in:\n%s", s, got)
		}
	}
	if s, _ := d.Str("model_providers", "paddock", "name"); s != "Paddock" {
		t.Fatal(s)
	}
	if r, _ := d.Get("mcp_servers", "docs", "args"); !strings.HasPrefix(string(r), "[") || !strings.HasSuffix(string(r), "]") {
		t.Fatal(r)
	}
	must(t, d.Delete("model_providers"))
	must(t, d.Delete("model_provider"))
	must(t, d.Delete("mcp_servers", "docs", "cwd"))
	must(t, d.Set(Raw(`"gpt-5"`), "model"))
	want(t, d, src)
}

func TestTOMLQuotedTables(t *testing.T) {
	d := open(t, TOML, "default_model = \"k2\"\n\n[models.\"k2\"]\nprovider = \"kimi\"\n")
	must(t, d.Set(map[string]any{"provider": "paddock", "model": "a/b"}, "models", "paddock/a/b"))
	must(t, d.Set("paddock/a/b", "default_model"))
	if s, _ := d.Str("models", "paddock/a/b", "model"); s != "a/b" {
		t.Fatalf("%q\n%s", s, d.Bytes())
	}
	if !strings.Contains(string(d.Bytes()), `[models."paddock/a/b"]`) {
		t.Fatal(string(d.Bytes()))
	}
}

func TestYAML(t *testing.T) {
	src := `# goose
GOOSE_PROVIDER: openai
GOOSE_MODEL: gpt-4o # old
extensions:
  developer:
    enabled: true
    args:
    - a
    - b
    type: builtin
`
	d := open(t, YAML, src)
	must(t, d.Set("paddock", "GOOSE_PROVIDER"))
	must(t, d.Set(map[string]any{"enabled": true, "type": "stdio", "cmd": "npx", "args": []string{"-y", "x"}, "envs": map[string]any{"K": "v: 1"}}, "extensions", "docs"))
	must(t, d.Set("http://127.0.0.1:3535", "providers", "paddock", "url"))
	exp := `# goose
GOOSE_PROVIDER: paddock
GOOSE_MODEL: gpt-4o # old
extensions:
  developer:
    enabled: true
    args:
    - a
    - b
    type: builtin
  docs:
    args:
      - "-y"
      - x
    cmd: npx
    enabled: true
    envs:
      K: "v: 1"
    type: stdio
providers:
  paddock:
    url: "http://127.0.0.1:3535"
`
	want(t, d, exp)
	if s, _ := d.Str("extensions", "docs", "envs", "K"); s != "v: 1" {
		t.Fatal(s)
	}
	if !d.Has("extensions", "developer", "type") {
		t.Fatal("type not found under developer")
	}
	r, _ := d.Get("extensions", "developer")
	must(t, d.Delete("providers"))
	must(t, d.Delete("extensions", "docs"))
	must(t, d.Set(Raw("openai"), "GOOSE_PROVIDER"))
	want(t, d, src)
	must(t, d.Set(r, "extensions", "developer"))
	want(t, d, src)
}

func TestYAMLListOfMaps(t *testing.T) {
	d := open(t, YAML, "")
	must(t, d.Set([]any{map[string]any{"name": "a", "x": 1}}, "list"))
	want(t, d, "list:\n  - name: a\n    x: 1\n")
}

func TestEnv(t *testing.T) {
	d := open(t, Env, "# keys\nexport A=1\nB=\"two words\"\n")
	must(t, d.Set("http://x", "A"))
	must(t, d.Set("k", "C"))
	want(t, d, "# keys\nexport A=http://x\nB=\"two words\"\nC=k\n")
	if s, _ := d.Str("B"); s != "two words" {
		t.Fatal(s)
	}
	must(t, d.Delete("C"))
	must(t, d.Set(Raw("1"), "A"))
	want(t, d, "# keys\nexport A=1\nB=\"two words\"\n")
}

func TestWriteAtomicFollowsLinks(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.json")
	must(t, os.WriteFile(real, []byte("{}"), 0o640))
	link := filepath.Join(dir, "link.json")
	must(t, os.Symlink(real, link))
	must(t, WriteAtomic(link, []byte(`{"a":1}`)))
	b, _ := os.ReadFile(real)
	fi, _ := os.Lstat(link)
	st, _ := os.Stat(real)
	if string(b) != `{"a":1}` || fi.Mode()&os.ModeSymlink == 0 || st.Mode().Perm() != 0o640 {
		t.Fatalf("%s %v %v", b, fi.Mode(), st.Mode())
	}
}

// The real configs on this machine, when there are any, parse and survive a
// no-op round trip byte for byte. Read only: nothing is written.
func TestRealConfigsParse(t *testing.T) {
	h, _ := os.UserHomeDir()
	for _, p := range []string{".claude/settings.json", ".claude.json", ".codex/config.toml",
		".gemini/settings.json", ".config/goose/config.yaml", ".config/opencode/opencode.json"} {
		path := filepath.Join(h, p)
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		d, err := Open(FormatOf(path), b)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		if string(d.Bytes()) != string(b) {
			t.Errorf("%s: round trip changed the file", p)
		}
	}
}
