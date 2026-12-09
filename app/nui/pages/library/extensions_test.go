package library

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// extApp opens the Extensions page on the sample, in English, at
// 1440 × 1000; prep sets the sample's catalog up before the page reads it.
func extApp(t *testing.T, start string, prep func(m *client.Mock)) (*client.Mock, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	m := client.NewMock(false)
	m.SetCatalogState(false, false, 0, 0)
	if prep != nil {
		prep(m)
	}
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 1000)
	for range 3 {
		tt.Frame()
	}
	return m, tt
}

// until frames tt until it shows s, for what the page does in the
// background (an install).
func until(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	for range 200 {
		tt.Frame()
		if tt.HasText(s) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no %q in %q", s, tt.Texts())
}

// openItem finds an item by the search and opens its detail.
func openItem(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click("Search skills and MCP servers"); err != nil {
		t.Fatal(err)
	}
	tt.Type(name)
	tt.Frame()
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func has(t *testing.T, tt *ui.Tester, ss ...string) {
	t.Helper()
	for _, s := range ss {
		if !tt.HasText(s) {
			t.Fatalf("no %q in %q", s, tt.Texts())
		}
	}
}

// The page is Extensions; the Skills tab shows Popular, Recently
// updated, then a row per category, each with See all once it has more
// than three; See all opens the category as a grid with a way back.
func TestExtensionsRows(t *testing.T) {
	for _, look := range []string{"a", "b", "c"} {
		Look = look
		_, tt := extApp(t, "/library", nil)
		has(t, tt, "Extensions", "Skills", "MCP", "Installed", "Popular", "Recently updated", "Coding & review", "superpowers", "See all")
		if tt.HasText("Instructions") {
			t.Fatal("the library's list shows on the Skills tab")
		}
		if err := tt.Click("See all"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		has(t, tt, "Back to Skills", "Popular")
		if err := tt.Click("Back to Skills"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		has(t, tt, "Recently updated")
		if err := tt.Click("MCP"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		has(t, tt, "Browsers & the web", "playwright", "Official")
	}
	Look = "a"
}

// A category of three or fewer items has no See all of its own: Cloud &
// ops (one skill) shows its card alone.
func TestExtensionsFewItems(t *testing.T) {
	m := client.NewMock(false)
	cat, err := m.Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ss := sections(cat, "skill")
	i := slices.IndexFunc(ss, func(s section) bool { return s.id == "devops" })
	if i < 0 || len(ss[i].items) != 1 {
		t.Fatalf("devops: %+v", ss)
	}
}

// Installing a skill: the card's Install opens the detail, which says
// what will happen (the SKILL.md, the files, where they are linked, the
// licence in words); its Install installs, and the card then says
// Installed and the library has it.
func TestExtensionsInstallSkill(t *testing.T) {
	Look = "a"
	m, tt := extApp(t, "/library", nil)
	openItem(t, tt, "scientific-figure-making")
	has(t, tt, "ChenLiu-1996/figures4papers", "CC BY-NC 4.0: non-commercial use only", "SKILL.md", "references/api.md",
		"Linked into", "~/.claude/skills/scientific-figure-making", "Goes to", "Claude Code",
		"A skill is instructions the agent reads; an MCP server is a program that runs on your machine. Install only from sources you trust.",
		"daa2833")
	if err := tt.Click("Install"); err != nil {
		t.Fatal(err)
	}
	until(t, tt, "Remove")
	w, _ := m.Workspace(context.Background())
	if !slices.ContainsFunc(w.Library, func(l client.LibraryItem) bool { return l.Kind == "skill" && l.Name == "scientific-figure-making" }) {
		t.Fatal("installed, not in the library")
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Remove") {
		t.Fatal("the detail did not close")
	}
}

// An MCP server with a secret: Install stays off until the secret is
// filled in; the command it runs shows before.
func TestExtensionsSecret(t *testing.T) {
	Look = "a"
	_, tt := extApp(t, "/library", nil)
	openItem(t, tt, "tavily")
	has(t, tt, "Runs on this machine", "npx -y tavily-mcp@latest", "Secrets it asks for", "TAVILY_API_KEY", "Fill in the secrets it needs to install it.")
	if b, ok := tt.AccessByRole(ui.RoleButton, "Install"); !ok || !b.Disabled {
		t.Fatalf("Install with no secret: %+v %v", b, ok)
	}
	if err := tt.Click("From tavily.com"); err != nil {
		t.Fatal(err)
	}
	tt.Type("tvly-sample")
	tt.Frame()
	if b, _ := tt.AccessByRole(ui.RoleButton, "Install"); b.Disabled {
		t.Fatal("Install stays off with the secret filled in")
	}
	if tt.HasText("tvly-sample") {
		t.Fatal("the secret shows in the clear")
	}
}

// An item no program here takes cannot be installed, and says why; one
// installed at an older commit offers the update.
func TestExtensionsUnsupportedAndUpdate(t *testing.T) {
	Look = "a"
	q := "talk-to-figma"
	_, tt := extApp(t, "/library", nil)
	tt.Click("Search skills and MCP servers")
	tt.Type(q)
	tt.Frame()
	has(t, tt, "1 found", q)
	if err := tt.Click(q); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	has(t, tt, "No agent program here takes it.", "It is made for Cursor.")

	_, tt = extApp(t, "/library", nil)
	openItem(t, tt, "humanizer")
	has(t, tt, "Update to a32f244", "Remove")
}

// The search covers skills and servers together; with nothing found it
// says so in a sentence.
func TestExtensionsSearch(t *testing.T) {
	Look = "a"
	_, tt := extApp(t, "/library", nil)
	tt.Click("Search skills and MCP servers")
	tt.Type("figma")
	tt.Frame()
	has(t, tt, "figma-context", "figma", "MCP")
	tt.Type("zzqx")
	tt.Frame()
	has(t, tt, "Nothing in the catalog matches “figmazzqx”")
}

// Offline, the page shows the copy kept and its date; with no copy, one
// sentence and Try again; the Installed tab works either way.
func TestExtensionsOffline(t *testing.T) {
	_, tt := extApp(t, "/library", func(m *client.Mock) { m.SetCatalogState(true, false, 0, 0) })
	has(t, tt, "Offline: showing the catalog kept on", "Popular")
	_, tt = extApp(t, "/library", func(m *client.Mock) { m.SetCatalogState(false, true, 0, 0) })
	has(t, tt, "The catalog cannot be reached", "Try again")
	if err := tt.Click("Installed"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	has(t, tt, "Instructions", "MCP servers", "Import", "Sync now")
}
