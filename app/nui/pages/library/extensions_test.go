package library

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) {
	nui.SyncReads = true
	os.Exit(hometest.Run(m))
}

// extApp opens the Extensions page on the sample, in English, at
// 1440 × 1000; prep sets the sample's catalog up before the page reads it.
func extApp(t *testing.T, start string, prep func(m *sample.Mock)) (*sample.Mock, *ui.Tester) {
	t.Helper()
	m := sample.New(false)
	m.SetCatalogState(false, false, 0, 0)
	if prep != nil {
		prep(m)
	}
	a, _ := nuitest.App(t, m, "en", start)
	return m, nuitest.Window(t, a.View, 1440, 1000)
}

// openItem finds an item by the search and opens its detail.
func openItem(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click("Search skills and MCP servers"); err != nil {
		t.Fatal(err)
	}
	tt.Type(name)
	nuitest.Settle(tt)
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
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
	nuitest.Settle(tt)
	has(t, tt, "Back to Skills", "Popular")
	if err := tt.Click("Back to Skills"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
	if err := tt.Click("MCP"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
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
	has(t, tt, "Remove")
	w, _ := m.Workspace(context.Background())
	if !slices.ContainsFunc(w.Library, func(l client.LibraryItem) bool { return l.Kind == "skill" && l.Name == "scientific-figure-making" }) {
		t.Fatal("installed, not in the library")
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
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
	nuitest.Settle(tt)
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
	nuitest.Settle(tt)
	has(t, tt, "Framelink Figma", "Figma", "MCP")
	tt.Type("zzqx")
	nuitest.Settle(tt)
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
	nuitest.Settle(tt)
	has(t, tt, "Instructions", "MCP servers", "Import", "Sync now")
}

// searchFor types q into the search.
func searchFor(t *testing.T, tt *ui.Tester, q string) {
	t.Helper()
	if err := tt.Click("Search skills and MCP servers"); err != nil {
		t.Fatal(err)
	}
	tt.Type(q)
	nuitest.Settle(tt)
}

// A skill's pill installs it at once, and the toast undoes it.
func TestExtensionsOneClick(t *testing.T) {
	m, tt := extApp(t, "/library?tab=skill", nil)
	searchFor(t, tt, "diagram-design")
	if err := tt.Click("Install"); err != nil {
		t.Fatal(err)
	}
	has(t, tt, "Undo")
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
	nuitest.Settle(tt)
	if inLib("diagram-design") {
		t.Fatal("Undo left it installed")
	}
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
		nuitest.Settle(tt)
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
	nuitest.Settle(tt)
	has(t, tt, "Install 0")
	if b, _ := tt.AccessByRole(ui.RoleButton, "Install 0"); !b.Disabled {
		t.Fatal("Install 0 is on")
	}
	if err := tt.Click("brainstorming"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
	if err := tt.Click("Install 1"); err != nil {
		t.Fatal(err)
	}
	has(t, tt, "Remove")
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
	nuitest.Settle(tt)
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
	has(t, tt, "Its repository no longer has the version the catalog pins.")
	has(t, tt, "Linked into")
}

// Installed offers an update when the catalog has moved on; the update
// says what changes. Where an item came from is in its details, not on its
// row.
func TestExtensionsInstalledSources(t *testing.T) {
	_, tt := extApp(t, "/library?tab=installed", nil)
	has(t, tt, "Update available", "Details", "Ready")
	if tt.HasText("From the catalog: blader/humanizer · 5d1e0c9 · Open licence: MIT") {
		t.Error("the source line shows on the row")
	}
	if err := tt.Click("Update available"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
	has(t, tt, "What the update changes", "references/patterns.md", "Update to a32f244", "blader/humanizer")
}

// A collection's skill shows its SKILL.md on demand.
func TestExtensionsCollectionPeek(t *testing.T) {
	_, tt := extApp(t, "/library?tab=skill", nil)
	openItem(t, tt, "superpowers")
	if err := tt.Click("Show brainstorming's SKILL.md"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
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

// A phone's detail folds its long lists to three lines, each opened by its
// own button: superpowers' needs and its skills ran over two screens.
func TestPhoneDetailFoldsLongLists(t *testing.T) {
	m := sample.New(false)
	m.SetCatalogState(false, false, 0, 0)
	a, _ := nuitest.App(t, m, "en", "/library?tab=skill", nui.Platform{Sample: true, ShellVersion: "test", Phone: true, NoSampleChip: true})
	tt := nuitest.Window(t, a.PhoneView("/library?tab=skill"), 390, 2400)
	if err := tt.Click("superpowers"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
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
	if err := tt.Click("Show 5 more"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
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
	m := sample.New(false)
	m.SetCatalogState(false, false, 0, 0)
	a, _ := nuitest.App(t, m, "zh", "/library?tab=installed")
	tt := nuitest.Window(t, a.View, 1440, 1000)
	has(t, tt, "让 Agent 标出文本中 26 类 AI 味写法")
	nuitest.Gone(t, tt, "Rewrites text so it no longer sounds machine-written.")
}

// An archived repository is not among the popular.
func TestPopularLeavesOutArchived(t *testing.T) {
	got := popular([]client.CatalogItem{{ID: "a", Stars: 9, Flags: []string{"archived"}}, {ID: "b", Stars: 5}, {ID: "c", Stars: 7}})
	if len(got) != 2 || got[0].ID != "c" || got[1].ID != "b" {
		t.Fatalf("%+v", got)
	}
}

// Every card of the store is one size, the first too, and an installed one
// says so.
func TestCardsAreOneSize(t *testing.T) {
	_, tt := extApp(t, "/library?tab=mcp", nil)
	var w, h float32
	n := 0
	cat, _ := sample.New(false).Catalog(context.Background())
	for _, it := range cat.Items {
		r, ok := tt.Find(it.Name)
		if it.Kind != "mcp" || !ok || r.H < 60 {
			continue
		}
		if n++; n == 1 {
			w, h = r.W, r.H
		}
		if r.H != h || r.W < w-1 || r.W > w+1 {
			t.Errorf("%s is %v×%v, the first %v×%v", it.Name, r.W, r.H, w, h)
		}
	}
	if n < 8 {
		t.Errorf("%d cards found", n)
	}
	has(t, tt, "Installed", "Install", "microsoft")
}

// Every entry of the catalog has an icon in the app.
func TestCatalogIcons(t *testing.T) {
	cat, err := sample.New(false).Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range cat.Items {
		owner := it.Icon
		if owner == "" {
			owner, _, _ = strings.Cut(it.Repo, "/")
		}
		if ownerIcon(owner) == nil {
			t.Errorf("%s: no icon of %q", it.Name, owner)
		}
	}
	if ownerIcon("nobody-by-this-name") != nil || ownerIcon("") != nil {
		t.Error("an icon of nobody")
	}
}

// A server's switches name the programs; off tells the Hub, all off says
// so and keeps the server.
func TestInstalledSwitches(t *testing.T) {
	m, tt := extApp(t, "/library?tab=installed", nil)
	has(t, tt, "MCP servers", "Skills", "Claude Code", "Codex", "Goose keeps its own by this name",
		"Choose the programs each server goes to. A change reaches open conversations with their next message.")
	server := func() client.LibraryItem {
		w, _ := m.Workspace(context.Background())
		return w.Library[slices.IndexFunc(w.Library, func(l client.LibraryItem) bool { return l.Name == "github" })]
	}
	for _, name := range []string{"Codex", "Claude Code", "OpenCode"} {
		if err := tt.Click("github in " + name); err != nil {
			t.Fatal(err)
		}
		nuitest.Settle(tt)
	}
	if got := server(); len(got.Targets) != 0 {
		t.Fatalf("still goes to %v", got.Targets)
	}
	has(t, tt, "Switched off")
	if err := tt.Click("github in Codex"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
	if got := server().Targets; !slices.Equal(got, []string{"codex"}) {
		t.Fatalf("on again: %v", got)
	}
}

// An item's state says what the Hub knows, never that a server works.
func TestItemState(t *testing.T) {
	nui.SetLang("en")
	on := []string{"claude"}
	off := []client.LibraryMiss{{Agent: "claude", Why: "off"}}
	for _, c := range []struct {
		l    client.LibraryItem
		it   client.CatalogItem
		want string
	}{
		{client.LibraryItem{Kind: "mcp", Targets: on}, client.CatalogItem{}, "Configured"},
		{client.LibraryItem{Kind: "mcp", Targets: on, NeedsKey: []string{"K"}}, client.CatalogItem{}, "Needs a key"},
		{client.LibraryItem{Kind: "mcp", Targets: on}, client.CatalogItem{Auth: "header"}, "Needs a key"},
		{client.LibraryItem{Kind: "mcp", Targets: on}, client.CatalogItem{Auth: "oauth"}, "Signs in on first use"},
		{client.LibraryItem{Kind: "mcp", Missed: off, NeedsKey: []string{"K"}}, client.CatalogItem{}, "Switched off"},
		{client.LibraryItem{Kind: "mcp", Missed: []client.LibraryMiss{{Agent: "claude", Why: "pending"}}}, client.CatalogItem{}, "Not synced yet"},
		{client.LibraryItem{Kind: "skill", Targets: on}, client.CatalogItem{}, "Ready"},
		{client.LibraryItem{Kind: "skill"}, client.CatalogItem{}, "In no program"},
	} {
		if got, _, _ := itemState(c.l, c.it); got != c.want {
			t.Errorf("%+v %q: %q, want %q", c.l, c.it.Auth, got, c.want)
		}
	}
}

// Something not from the catalog has details of its own.
func TestInstalledAbout(t *testing.T) {
	_, tt := extApp(t, "/library?tab=installed", nil)
	r, ok := tt.Find("postgres (read-only)")
	if !ok {
		t.Fatal("no postgres")
	}
	for _, b := range tt.AccessAll() {
		if b.Name == "Details" && b.Bounds.Y > r.Y-20 && b.Bounds.Y < r.Y+30 {
			tt.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
			break
		}
	}
	nuitest.Settle(tt)
	has(t, tt, "Imported or written by hand", "Synced to Claude Code, Codex")
}

// The page is sound, and a read with nothing new makes nothing.
func TestExtensionsKept(t *testing.T) {
	for _, tab := range []string{tabOfficial, tabSkills, tabMCP, tabInstalled} {
		m := sample.New(false)
		m.SetCatalogState(false, false, 0, 0)
		a, _ := nuitest.App(t, m, "en", "/library?tab="+tab)
		tt := nuitest.Window(t, a.View, 1440, 1000)
		if u := tt.Untracked(); len(u) != 0 {
			t.Errorf("%s: read once: %v", tab, u)
		}
		was := tt.Stats().Made
		a.Refresh()
		nuitest.Settle(tt)
		if n := tt.Stats().Made - was; n != 0 {
			t.Errorf("%s: a read with nothing new made %d elements", tab, n)
		}
		has(t, tt, "Import") // on every tab
	}
}
