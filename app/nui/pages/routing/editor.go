package routing

import (
	"regexp"
	"slices"
	"strings"

	"paddock/app/client"
	"paddock/app/nui"
)

// strategies are the strategies in order, with what each really does
// (pool.OrderFor), English.
var strategies = [][3]string{
	{"smart", "Smart quota savings", "Uses the quota that renews soonest first, so none expires unused"},
	{"order", "Strict order", "The first that works, in your order"},
	{"rotate", "Round robin", "Takes turns, one request each"},
	{"pace", "Steady quota usage", "Spreads use so no quota runs out before it renews"},
	{"cheap", "Cheapest", "Subscriptions first, then the lowest list price"},
}

// defaultRoles are who a group can be the default for (Group.DefaultFor),
// with their words, English. (Functions, not vars: the pages keep few
// package-level variables.)
func defaultRoles() [][2]string {
	return [][2]string{{"lead", "Team leads"}, {"teammates", "Teammates"}, {"titles", "Titles and summaries"}}
}

// switchBelowOpts and switchAfterOpts are the thresholds offered.
func switchBelowOpts() []int { return []int{0, 5, 10, 15, 20, 30, 50} }
func switchAfterOpts() []int { return []int{0, 1, 2, 3, 5, 10} }

var nameRule = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// automaticIDs are the automatic groups' names.
var automaticIDs = []string{"auto", "best", "balanced", "fast"}

var automaticTiers = client.Tiers{Light: "group/fast", Standard: "group/balanced", Heavy: "group/best"}

// editor is the group editor's state: a new group, an edit, or an
// automatic group's pins.
type editor struct {
	mode                     string // "new", "edit", "pin"
	id                       string
	name                     string
	kind                     string // "members" or "tiers"
	members                  []string
	accts                    []string // each member's account ("" any), as members
	strategy                 string
	switchBelow, switchAfter int
	defaultFor               []string
	allowScarce, crossVendor bool
	fallback                 string
	tiers                    client.Tiers
	pin                      string
}

func newEditor() *editor {
	return &editor{mode: "new", kind: "members", members: []string{""}, accts: []string{""}, strategy: "smart"}
}

// fitAccts gives every member an account entry ("" any).
func (e *editor) fitAccts() {
	for len(e.accts) < len(e.members) {
		e.accts = append(e.accts, "")
	}
	e.accts = e.accts[:len(e.members)]
}

// move puts member i at j, its account with it.
func (e *editor) move(i, j int) {
	e.fitAccts()
	if i == j || i < 0 || j < 0 || i >= len(e.members) || j >= len(e.members) {
		return
	}
	m, a := e.members[i], e.accts[i]
	e.members = slices.Delete(e.members, i, i+1)
	e.accts = slices.Delete(e.accts, i, i+1)
	e.members = slices.Insert(e.members, j, m)
	e.accts = slices.Insert(e.accts, j, a)
}

func editorFor(g client.Group, mode string) *editor {
	e := &editor{mode: mode, id: g.ID, name: g.ID, kind: "members", members: slices.Clone(g.Models), strategy: g.Strategy, fallback: g.Fallback, allowScarce: g.AllowScarce, crossVendor: g.CrossVendor,
		switchBelow: g.SwitchBelow, switchAfter: g.SwitchAfter, defaultFor: slices.Clone(g.DefaultFor)}
	if len(g.Slots) > 0 {
		e.members = nil
		for _, st := range g.Slots {
			e.members, e.accts = append(e.members, st.Ref), append(e.accts, st.Account)
		}
	}
	if e.strategy == "" {
		e.strategy = "smart"
	}
	if g.Tiers != nil {
		e.kind, e.tiers = "tiers", *g.Tiers
	}
	if len(e.members) == 0 {
		e.members = []string{""}
	}
	e.fitAccts()
	if mode == "copy" {
		e.defaultFor = nil // one group at most is the default for each
		e.mode, e.id, e.name = "new", "", g.ID+"-copy"
		if g.Automatic && g.Tiers != nil {
			// the copy names what auto picks now
			e.tiers = client.Tiers{Light: g.Picks["light"], Standard: g.Picks["standard"], Heavy: g.Picks["heavy"]}
		}
		if g.Automatic {
			e.strategy = "smart"
		}
	}
	if mode == "pin" {
		e.pin = ""
		if g.Auto && len(g.Models) > 0 {
			e.pin = g.Models[0]
		}
		if g.Tiers != nil {
			for _, t := range []string{"light", "standard", "heavy"} {
				if r := g.Tiers.Ref(t); r == automaticTiers.Ref(t) {
					*tierRef(&e.tiers, t) = "" // automatic
				}
			}
		}
	}
	return e
}

// check validates the editor; "" when it can be saved.
func (e *editor) check(w *client.Workspace) string {
	name := strings.TrimSpace(e.name)
	if e.mode == "new" {
		switch {
		case name == "":
			return nui.T("Give it a name")
		case !nameRule.MatchString(name):
			return nui.T("Use lowercase letters, digits and dashes")
		case slices.Contains(automaticIDs, name):
			return nui.T("{0} is an automatic group's name", name)
		case slices.ContainsFunc(w.Groups, func(g client.Group) bool { return g.ID == name }):
			return nui.T("group/{0} already exists", name)
		}
	}
	if e.mode == "pin" {
		return ""
	}
	if e.kind == "tiers" {
		if e.tiers.Light == "" && e.tiers.Standard == "" && e.tiers.Heavy == "" {
			return nui.T("Choose a model for at least one tier")
		}
		return ""
	}
	if !slices.ContainsFunc(e.members, func(m string) bool { return m != "" }) {
		return nui.T("Add at least one model")
	}
	return ""
}

// group is the group the editor makes.
func (e *editor) group(g0 *client.Group) client.Group {
	g := client.Group{ID: strings.TrimSpace(e.name), AllowScarce: e.allowScarce, CrossVendor: e.crossVendor}
	if e.mode != "new" {
		g.ID = e.id
	}
	if e.mode == "pin" {
		if g0.Tiers != nil {
			t := automaticTiers
			t.HeavyTokens = e.tiers.HeavyTokens
			for _, k := range []string{"light", "standard", "heavy"} {
				if v := *tierRef(&e.tiers, k); v != "" {
					*tierRef(&t, k) = v
				}
			}
			g.Tiers = &t
			return g
		}
		g.Models, g.Auto = []string{e.pin}, true
		return g
	}
	if e.kind == "tiers" {
		t := e.tiers
		g.Tiers = &t
		return g
	}
	e.fitAccts()
	withAcct := false
	for i, m := range e.members {
		if m == "" {
			continue
		}
		if !slices.Contains(g.Models, m) {
			g.Models = append(g.Models, m)
		}
		st := client.GroupSlot{Ref: m, Account: e.accts[i]}
		if strings.HasPrefix(m, "group/") {
			st.Account = ""
		}
		if !slices.Contains(g.Slots, st) {
			g.Slots = append(g.Slots, st)
		}
		withAcct = withAcct || st.Account != ""
	}
	if !withAcct {
		g.Slots = nil // models alone: Models says it all
	}
	g.SwitchBelow, g.SwitchAfter = e.switchBelow, e.switchAfter
	g.DefaultFor = slices.Clone(e.defaultFor)
	g.Strategy, g.Fallback = e.strategy, e.fallback
	if g.Strategy == "smart" {
		g.Strategy = ""
	}
	return g
}

// tierRef is tier k of t.
func tierRef(t *client.Tiers, k string) *string {
	switch k {
	case "light":
		return &t.Light
	case "standard":
		return &t.Standard
	}
	return &t.Heavy
}

// clone is a copy that shares nothing.
func (e editor) clone() editor {
	e.members, e.accts, e.defaultFor = slices.Clone(e.members), slices.Clone(e.accts), slices.Clone(e.defaultFor)
	return e
}
