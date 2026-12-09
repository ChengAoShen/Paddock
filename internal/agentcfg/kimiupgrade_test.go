package agentcfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Upgrading takes out the ask rules Paddock 0.0.7 and 0.0.8 wrote into
// Kimi's config: it puts back what the person had there before (the
// wiring's record), keeps a copy of the file once, leaves everything else,
// and leaves a list changed since alone.
func TestUpgradeTakesOutKimiAsk(t *testing.T) {
	tg := Target{Model: "fake/gemini-2.5-pro", Base: base, Key: "paddock", Gateway: true}
	paddocks := `ask = [{ tool = "Write" }, { tool = "Edit" }]`
	bash := `ask = [{ tool = "Bash" }]`
	for _, c := range []struct {
		name, mine string
		old        func(wired string) string // the file as 0.0.8 left it
		rec        KeyRecord
		want       func(wired string) string // after the upgrade
	}{
		{"none", "theme = \"dark\"\n", func(w string) string { return w + "\n[permission]\n" + paddocks + "\n" },
			KeyRecord{Path: []string{"permission"}}, func(w string) string { return w }},
		{"own rules", "[permission]\n" + bash + "\ndangerous_command_guard = false\n",
			func(w string) string { return strings.Replace(w, bash, paddocks, 1) },
			KeyRecord{Path: []string{"permission", "ask"}, Existed: true, Raw: `[{ tool = "Bash" }]`}, func(w string) string { return w }},
		{"changed since", "theme = \"dark\"\n", func(w string) string {
			return w + "\n[permission]\n" + paddocks[:len(paddocks)-1] + `, { tool = "Bash" }]` + "\n"
		},
			KeyRecord{Path: []string{"permission"}}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := sandbox(t)
			kc := filepath.Join(e.Home, ".kimi-code", "config.toml")
			write(t, kc, c.mine)
			k := Find("kimi")
			if _, err := Use(e, k, tg, false); err != nil {
				t.Fatal(err)
			}
			// The file and its record as 0.0.8 left them.
			wired := readFile(t, kc)
			old := c.old(wired)
			write(t, kc, old)
			man, err := LoadManifest(e, "kimi")
			if err != nil {
				t.Fatal(err)
			}
			f := man.file(kc)
			f.Keys = append(f.Keys, c.rec)
			f.Wrote = sum([]byte(old))
			if err := saveManifest(e, man); err != nil {
				t.Fatal(err)
			}

			if err := Upgrade(e); err != nil {
				t.Fatal(err)
			}
			got := readFile(t, kc)
			want := old
			if c.want != nil {
				want = c.want(wired)
			}
			if strings.TrimSpace(got) != strings.TrimSpace(want) {
				t.Fatalf("upgraded:\n%s\nwant:\n%s", got, want)
			}
			backup := filepath.Join(e.Paddock, "agents", "kimi", "config.toml.before-0.0.9")
			if c.name == "changed since" {
				if _, err := os.Stat(backup); !os.IsNotExist(err) {
					t.Fatalf("a copy kept of a file not changed: %v", err)
				}
				return
			}
			if readFile(t, backup) != old {
				t.Fatal("the copy is not the file as it was")
			}
			if err := Upgrade(e); err != nil || readFile(t, kc) != got || readFile(t, backup) != old {
				t.Fatalf("a second upgrade changed something: %v", err)
			}
			// A restore still gives the person's own file back.
			if _, err := Restore(e, k, false, false); err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, kc); got != c.mine {
				t.Fatalf("restored:\n%s\nwant:\n%s", got, c.mine)
			}
		})
	}
}
