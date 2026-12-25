package library

import (
	"os"
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The page's states in Chinese, light and dark, on a computer and a phone;
// pictures with NUI_SHOTS=<dir>.
func TestExtensionsShots(t *testing.T) {
	offline := func(m *sample.Mock) { m.SetCatalogState(true, false, 0, 0) }
	fail := func(m *sample.Mock) { m.SetCatalogState(false, true, 0, 0) }
	old := func(m *sample.Mock) { m.SetCatalogTrouble(true, "") }
	refuse := func(m *sample.Mock) { m.SetCatalogTrouble(false, "offline") }
	for _, x := range []struct {
		name, tab string
		w, h      float32
		dark      bool
		prep      func(m *sample.Mock)
		search    string   // typed in the search
		click     []string // then clicked
	}{
		{name: "official", tab: tabOfficial, w: 1440, h: 1000}, {name: "official", tab: tabOfficial, w: 1440, h: 1000, dark: true},
		{name: "official", tab: tabOfficial, w: 402, h: 1100},
		{name: "skills", tab: tabSkills, w: 1440, h: 1400}, {name: "skills", tab: tabSkills, w: 1000, h: 1000, dark: true}, {name: "skills", tab: tabSkills, w: 402, h: 1100},
		{name: "mcp", tab: tabMCP, w: 1440, h: 1000}, {name: "all", tab: tabMCP, w: 1440, h: 1000, click: []string{"See all"}},
		{name: "installed", tab: tabInstalled, w: 1440, h: 1200}, {name: "installed", tab: tabInstalled, w: 402, h: 1400}, {name: "installed", tab: tabInstalled, w: 1000, h: 1000, dark: true},
		{name: "offline", tab: tabSkills, w: 1440, h: 700, prep: offline}, {name: "unavailable", tab: tabSkills, w: 1440, h: 600, prep: fail}, {name: "old-hub", tab: tabSkills, w: 1440, h: 600, prep: old},
		{name: "search", tab: tabSkills, w: 1440, h: 700, search: "figma"}, {name: "search-none", tab: tabSkills, w: 1440, h: 600, search: "zzqx"},
		{name: "collection", tab: tabSkills, w: 1440, h: 1000, search: "superpowers", click: []string{"superpowers"}},
		{name: "risk", tab: tabSkills, w: 1440, h: 1000, search: "impeccable", click: []string{"impeccable"}, dark: true},
		{name: "secret", tab: tabSkills, w: 1440, h: 1000, search: "Framelink Figma", click: []string{"Framelink Figma"}},
		{name: "update", tab: tabInstalled, w: 1440, h: 1000, click: []string{"Update available"}},
		{name: "figures", tab: tabSkills, w: 402, h: 874, search: "scientific-figure-making", click: []string{"scientific-figure-making"}},
		{name: "failed", tab: tabSkills, w: 1440, h: 900, prep: refuse, search: "diagram-design", click: []string{"Install"}},
	} {
		name := x.name
		switch x.w {
		case 402:
			name += "-phone"
		case 1000:
			name += "-1000"
		}
		if x.dark {
			name += "-dark"
		}
		t.Run(name, func(t *testing.T) {
			m := sample.New(false)
			m.SetCatalogState(false, false, 0, 0)
			if x.prep != nil {
				x.prep(m)
			}
			phone, path := x.w == 402, "/library?tab="+x.tab
			a, _ := nuitest.App(t, m, "zh", path, nui.Platform{Sample: true, ShellVersion: "test", Phone: phone, NoSampleChip: true})
			if x.dark {
				a.SaveSettings(func(st *nui.Settings) { st.Theme = "dark" })
			}
			view := a.View
			if phone {
				view = a.PhoneView(path)
			}
			tt := nuitest.Window(t, view, x.w, x.h)
			if x.search != "" {
				nuitest.Click(t, tt, nui.T("Search skills and MCP servers"))
				tt.Type(x.search)
				nuitest.Settle(tt)
			}
			for _, c := range x.click {
				nuitest.Click(t, tt, nui.T(c))
			}
			nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "ext-"+name)
		})
	}
}
