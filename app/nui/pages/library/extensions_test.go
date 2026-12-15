package library

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// extApp opens the Extensions page on the sample, in English, at
// 1440 × 1000; prep sets the sample's catalog up before the page reads it.
func extApp(t *testing.T, start string, prep func(m *sample.Mock)) (*sample.Mock, *ui.Tester) {
	t.Helper()
	t.Setenv("PADDOCK_HOME", t.TempDir()) // the Official tab draws the browser's status, which reads the home
	nui.SetLang("en")
	client.SetLanguage("en", true)
	m := sample.New(false)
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

// The page is Extensions; the Skills tab shows Popular, then a row per
// category, each with See all once it has more than three; See all
// opens the category as a grid with a way back.
func TestExtensionsRows(t *testing.T) {
	_, tt := extApp(t, "/library?tab=skill", nil)
	has(t, tt, "Extensions", "Skills", "MCP", "Installed", "Popular", "Coding & review", "superpowers", "See all")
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
	if err := tt.Click("MCP"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	has(t, tt, "Browsers & the web", "Playwright", "Official")
}

// New this week has the entries added since the refresh before; it is
// left out when there was none before (the first catalog: all are new).
func TestExtensionsNewRow(t *testing.T) {
	day := func(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }
	cat := &client.Catalog{Items: []client.CatalogItem{
		{ID: "a", Kind: "skill", Stars: 5, Added: "2026-11-01"},
		{ID: "b", Kind: "skill", Stars: 3, Added: "2026-12-08"},
		{ID: "c", Kind: "skill", Stars: 9, Added: "2026-12-09"},
	}}
	if ss := sections(cat, "skill"); len(ss) != 1 {
		t.Fatalf("first catalog: %d rows", len(ss))
	}
	cat.Previous = day("2026-12-02")
	ss := sections(cat, "skill")
	if len(ss) != 2 || ss[1].id != "new" || len(ss[1].items) != 2 || ss[1].items[0].ID != "c" {
		t.Fatalf("rows %+v", ss)
	}
}

// An item no program here takes cannot be installed.
func TestExtensionsReach(t *testing.T) {
	w := &client.Workspace{Programs: []client.Program{
		{ID: "claude", Installed: true, Can: &client.ProgramCan{Skills: true, LibraryMCP: true}},
		{ID: "codewhale", Installed: true, NoMCP: true, Can: &client.ProgramCan{Skills: true}},
	}}
	if n := len((client.CatalogItem{Kind: "mcp"}).Reach(w)); n != 1 {
		t.Fatalf("mcp reaches %d", n)
	}
	if n := len((client.CatalogItem{Kind: "skill", Supports: []string{"cursor"}}).Reach(w)); n != 0 {
		t.Fatalf("a Cursor-only skill reaches %d", n)
	}
}

// Installing a skill from its detail: it says what will happen (the
// files, where they are linked, the licence in words); its Install
// installs, and the detail then offers Remove.
func TestExtensionsInstallSkill(t *testing.T) {
	m, tt := extApp(t, "/library?tab=skill", nil)
	openItem(t, tt, "scientific-figure-making")
	has(t, tt, "ChenLiu-1996/figures4papers", "Non-commercial use only (the author's terms): CC-BY-NC-4.0", "SKILL.md", "references/api.md",
		"As it is at daa2833, the commit the catalog pins.", "Needs", "python: matplotlib",
		"Linked into", "~/.claude/skills/scientific-figure-making", "Goes to", "Claude Code", "When used",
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
// filled in; the command it runs shows before. One installed at an older
// commit offers the update.
func TestExtensionsSecretAndUpdate(t *testing.T) {
	_, tt := extApp(t, "/library?tab=skill", nil)
	openItem(t, tt, "Framelink Figma")
	has(t, tt, "Runs on this machine", "npx -y figma-developer-mcp@0.13.2 --stdio", "Secrets it asks for", "FIGMA_API_KEY", "Fill in the values it needs to install it.")
	if b, ok := tt.AccessByRole(ui.RoleButton, "Install"); !ok || !b.Disabled {
		t.Fatalf("Install with no secret: %+v %v", b, ok)
	}
	if err := tt.Click("Figma personal access token (or --figma-api-key=)"); err != nil {
		t.Fatal(err)
	}
	tt.Type("figd-sample")
	tt.Frame()
	if b, _ := tt.AccessByRole(ui.RoleButton, "Install"); b.Disabled {
		t.Fatal("Install stays off with the secret filled in")
	}
	if tt.HasText("figd-sample") {
		t.Fatal("the secret shows in the clear")
	}

	_, tt = extApp(t, "/library?tab=skill", nil)
	openItem(t, tt, "humanizer")
	has(t, tt, "Update to a32f244", "Remove")
}

// The search covers skills and servers together; with nothing found it
// says so in a sentence.
func TestExtensionsSearch(t *testing.T) {
	_, tt := extApp(t, "/library?tab=skill", nil)
	tt.Click("Search skills and MCP servers")
	tt.Type("figma")
	tt.Frame()
	has(t, tt, "Framelink Figma", "Figma", "MCP")
	tt.Type("zzqx")
	tt.Frame()
	has(t, tt, "Nothing in the catalog matches “figmazzqx”")
}

// Offline, the page shows the copy kept and its date; with no copy, one
// sentence and Try again; the Installed tab works either way.
func TestExtensionsOffline(t *testing.T) {
	_, tt := extApp(t, "/library?tab=skill", func(m *sample.Mock) { m.SetCatalogState(true, false, 0, 0) })
	has(t, tt, "Offline: showing the catalog kept on", "Popular")
	_, tt = extApp(t, "/library?tab=skill", func(m *sample.Mock) { m.SetCatalogState(false, true, 0, 0) })
	has(t, tt, "The catalog cannot be reached", "Try again")
	if err := tt.Click("Installed"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	has(t, tt, "Instructions", "MCP servers", "Import", "Sync now")
}

// searchFor types q into the search.
func searchFor(t *testing.T, tt *ui.Tester, q string) {
	t.Helper()
	if err := tt.Click("Search skills and MCP servers"); err != nil {
		t.Fatal(err)
	}
	tt.Type(q)
	tt.Frame()
}

// A skill's pill installs it at once, and the toast undoes it.
func TestExtensionsOneClick(t *testing.T) {
	m, tt := extApp(t, "/library?tab=skill", nil)
	searchFor(t, tt, "diagram-design")
	if err := tt.Click("Install"); err != nil {
		t.Fatal(err)
	}
	until(t, tt, "Undo")
	has(t, tt, "Installed diagram-design", "Installed")
	if tt.HasText("Linked into") {
		t.Fatal("the one-click install opened the detail")
	}
	inLib := func(name string) bool {
		w, _ := m.Workspace(context.Background())
		return slices.ContainsFunc(w.Library, func(l client.LibraryItem) bool { return l.Name == name })
	}
	if !inLib("diagram-design") {
		t.Fatal("not installed")
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		tt.Frame()
		if !inLib("diagram-design") {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("Undo left it installed")
}

// A skill with a risk note, a big collection and an MCP server open the
// detail from the pill; the risk shows above the buttons.
func TestExtensionsPillOpensDetail(t *testing.T) {
	for _, c := range []struct{ q, want string }{
		{"impeccable", "This skill has the agent run Impeccable's launcher, which may download its own binary on first run."},
		{"superpowers", "Skills in this collection"},
		{"playwright", "Runs on this machine"},
	} {
		_, tt := extApp(t, "/library?tab=skill", nil)
		searchFor(t, tt, c.q)
		if err := tt.Click("Install"); err != nil {
			t.Fatal(c.q, err)
		}
		tt.Frame()
		has(t, tt, c.want, "Cancel")
	}
}

// A collection's detail lists its skills, all picked; None and one box
// install just that one.
func TestExtensionsCollection(t *testing.T) {
	m, tt := extApp(t, "/library?tab=skill", nil)
	openItem(t, tt, "superpowers")
	has(t, tt, "Skills in this collection", "8 of 8 picked", "Install 8", "brainstorming")
	if err := tt.Click("Select none"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	has(t, tt, "Install 0")
	if b, _ := tt.AccessByRole(ui.RoleButton, "Install 0"); !b.Disabled {
		t.Fatal("Install 0 is on")
	}
	if err := tt.Click("brainstorming"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Install 1"); err != nil {
		t.Fatal(err)
	}
	until(t, tt, "Remove")
	w, _ := m.Workspace(context.Background())
	var got []string
	for _, l := range w.Library {
		if l.Kind == "skill" {
			got = append(got, l.Name)
		}
	}
	if !slices.Contains(got, "brainstorming") || slices.Contains(got, "writing-plans") {
		t.Fatalf("installed %v", got)
	}
}

// A Hub without the catalog says so on the tabs; Installed still works.
func TestExtensionsOldHub(t *testing.T) {
	_, tt := extApp(t, "/library?tab=skill", func(m *sample.Mock) { m.SetCatalogTrouble(true, "") })
	has(t, tt, "This Hub needs updating to show the catalog")
	if err := tt.Click("Installed"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	has(t, tt, "MCP servers", "Import")
}

// A failed install says why in plain words, in the detail (from a card
// too: the detail opens with it).
func TestExtensionsInstallError(t *testing.T) {
	_, tt := extApp(t, "/library?tab=skill", func(m *sample.Mock) { m.SetCatalogTrouble(false, "commit-gone") })
	searchFor(t, tt, "diagram-design")
	if err := tt.Click("Install"); err != nil {
		t.Fatal(err)
	}
	until(t, tt, "Its repository no longer has the version the catalog pins.")
	has(t, tt, "Linked into")
}

// Installed lists where an item came from in the catalog, and offers an
// update when the catalog has moved on; the update says what changes.
func TestExtensionsInstalledSources(t *testing.T) {
	_, tt := extApp(t, "/library?tab=installed", nil)
	has(t, tt, "From the catalog: blader/humanizer · 5d1e0c9 · Open licence: MIT", "Update available", "Details")
	if err := tt.Click("Update available"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	has(t, tt, "What the update changes", "references/patterns.md", "Update to a32f244")
}

// A collection's skill shows its SKILL.md on demand.
func TestExtensionsCollectionPeek(t *testing.T) {
	_, tt := extApp(t, "/library?tab=skill", nil)
	openItem(t, tt, "superpowers")
	if err := tt.Click("Show brainstorming's SKILL.md"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	has(t, tt, "brainstorming · SKILL.md", "Hide")
}

// While a removal runs the detail says so, not that it downloads.
func TestBusyWords(t *testing.T) {
	nui.SetLang("en")
	skill := client.CatalogItem{Kind: "skill", Repo: "a/b", Installed: "abc1234"}
	if got := busyWords(skill, false); got == "Removing…" {
		t.Errorf("an install says %q", got)
	}
	if got := busyWords(skill, true); got != "Removing…" {
		t.Errorf("a removal says %q", got)
	}
	nui.SetLang("zh")
	defer nui.SetLang("en")
	if got := busyWords(skill, true); got != "正在移除…" {
		t.Errorf("zh: %q", got)
	}
}

// A row of cards that scrolls sideways shows whole columns and a part of
// the next at its edge, at any width: at 1440 its last card was cut
// wherever the window put the edge, at 1280 none peeked at all.
func TestRowShowsWholeColumnsAndAPeek(t *testing.T) {
	for room := float32(340); room <= 1700; room += 5 {
		hero := float32(heroW)
		if room < heroRowMin {
			hero = 0
		}
		tw := rowTileW(room, hero, 12)
		avail := room - 4
		if hero > 0 {
			avail -= hero + 12
		}
		whole := float32(int((avail + 12) / (tw + 12)))
		peek := (avail - whole*(tw+12)) / tw
		if tw < tileMin || whole < 1 || peek < .2 || peek > .45 {
			t.Errorf("room %.0f: cards %.0f wide, %.0f whole columns and %.2f of the next", room, tw, whole, peek)
		}
	}
	// All of them fit: as they are, none cut.
	if got := rowTileW(1400, heroW, 2); got != tileW {
		t.Errorf("two columns in 1400: %.0f wide", got)
	}
}

// A phone's detail folds its long lists to three lines, each opened by its
// own button: superpowers' needs and its skills ran over two screens.
func TestPhoneDetailFoldsLongLists(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	m := sample.New(false)
	m.SetCatalogState(false, false, 0, 0)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test", Phone: true, NoSampleChip: true})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/library?tab=skill", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTesterWith(a.PhoneView("/library?tab=skill"), 390, 844, ui.TesterOptions{})
	for range 3 {
		tt.Frame()
	}
	if err := tt.Click("superpowers"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	boxes := func() int {
		n := 0
		for _, e := range tt.AccessAll() {
			if e.Role == ui.RoleCheckBox {
				n++
			}
		}
		return n
	}
	if n := boxes(); n != 3 {
		t.Errorf("%d skills folded, want 3", n)
	}
	has(t, tt, "Show 5 more", "Show 15 more")
	tt.Scroll(195, 500, 0, 600) // the skills' button, under the fold of the sheet
	for range 3 {
		tt.Frame()
	}
	if err := tt.Click("Show 5 more"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if n := boxes(); n != 8 {
		t.Errorf("%d skills opened, want 8", n)
	}
	has(t, tt, "Show fewer", "Show 15 more")
}

// An item installed from the catalog says what it does in the interface's
// language, from the catalog (a collection's skill by its own line); one
// from elsewhere, or that the catalog has no words for, says its own.
func TestInstalledSummaryInTheLanguage(t *testing.T) {
	defer nui.SetLang("en")
	entries := map[string]client.CatalogItem{
		"skill:a/one": {ID: "skill:a/one", Name: "one", Summary: client.Words{En: "Does one thing.", Zh: "做一件事。"}},
		"skill:a/set": {ID: "skill:a/set", Name: "set", Skills: []client.CatalogSkill{{Name: "two", Summary: client.Words{En: "Does two.", Zh: "做两件。"}}}},
	}
	own := "SKILL.md's words"
	for _, c := range []struct {
		lang, name, from, want string
	}{
		{"zh", "one", "skill:a/one", "做一件事。"},
		{"en", "one", "skill:a/one", "Does one thing."},
		{"zh", "two", "skill:a/set", "做两件。"},
		{"zh", "three", "skill:a/set", own},
		{"zh", "mine", "", own},
		{"zh", "gone", "skill:a/gone", own},
	} {
		nui.SetLang(c.lang)
		l := client.LibraryItem{Name: c.name, Description: own}
		if c.from != "" {
			l.From = &client.LibrarySource{Catalog: c.from}
		}
		if got := itemSummary(l, entries); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.lang, c.name, got, c.want)
		}
	}

	// And on the page: the sample's humanizer, in Chinese.
	_, tt := extApp(t, "/library?tab=installed", nil)
	nui.SetLang("zh")
	client.SetLanguage("zh", true)
	defer client.SetLanguage("en", true)
	for range 3 {
		tt.Frame()
	}
	if tt.HasText("Rewrites text so it no longer sounds machine-written.") || !tt.HasText("让 Agent 标出文本中 26 类 AI 味写法") {
		t.Errorf("humanizer's English description in Chinese: %q", tt.Texts())
	}
}

// An archived repository is not among the popular.
func TestPopularLeavesOutArchived(t *testing.T) {
	got := popular([]client.CatalogItem{{ID: "a", Stars: 9, Flags: []string{"archived"}}, {ID: "b", Stars: 5}, {ID: "c", Stars: 7}})
	if len(got) != 2 || got[0].ID != "c" || got[1].ID != "b" {
		t.Fatalf("%+v", got)
	}
}
