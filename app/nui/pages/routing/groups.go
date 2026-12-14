package routing

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The groups: the automatic ones first (each can be customised, a tier
// or a model pinned, and reset), then the person's own, which are made,
// edited and deleted here. A group is members with one of the gateway's
// strategies, or difficulty tiers: there is no other strategy language.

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
	role                     string // 现在试一次 asked as (a DefaultFor role, "" none)
	allowScarce, crossVendor bool
	harness                  string
	tries                    int // 现在试一次 presses: each asks the Hub again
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
	if len(g.Seats) > 0 {
		e.members = nil
		for _, st := range g.Seats {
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

// groupsSection is the groups' card (SPEC §7): a row each, the
// automatic ones first. Hovering a row lights its path in the flow;
// clicking it opens the drawer, where it is changed, tried and deleted.
// New group opens the same drawer.
func groupsSection(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, edit bool) {
	k := nui.Tok(c)
	// The drawer at the right: the rows stay where they are. It has
	// input, so a press on the page does not throw it away; Escape and
	// Close do.
	if st.ed != nil {
		open := true
		title := nui.T("New group")
		if st.ed.mode != "new" {
			title = "group/" + st.ed.id
		}
		kit.Drawer(c, &open, title, func() { groupEditor(c, p, w, st) }, nil, nui.Busy(true))
		if !open {
			st.ed = nil
		}
	}
	kit.Card(c).Gap(2).Children(func() {
		kit.Row(c).Children(func() {
			// What a group is: the title's hover tip (SPEC §11.3).
			ui.Text(c, nui.T("Groups")).FontWeight(600).TextColor(k.Text).Grow(1).MinWidth(0).
				Tooltip(nui.T("One name for several models. Open one to set its candidates, how to pick and when to move on"))
			if edit && nui.Btn(c, nui.T("New group"), "plus", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.ed = newEditor()
			}
		})
		if len(w.Groups) == 0 {
			nui.Faint(c, nui.T("No groups"))
			st.flow.group = ""
			return
		}
		lit := ""
		for _, g := range w.Groups {
			if groupRow(c.Key(g.ID), st, g, edit).Hovered() {
				lit = g.ID
			}
		}
		st.flow.group = lit
	})
}

// groupRow is one group in the list: its name, what kind it is and how
// many candidates it has.
func groupRow(c *ui.Context, st *state, g client.Group, edit bool) ui.Element {
	k := nui.Tok(c)
	// Without full permission the row only lights its path: it opens nothing.
	label := "group/" + g.ID
	if edit {
		label = nui.T("Open {0}", "group/"+g.ID)
	}
	r := ui.ButtonBase(c).Padding(8).Gap(10).Radius(8).Justify(ui.Start).AlignItems(ui.Center).Label(label)
	if r.Hovered() {
		r.Background(k.Hover)
	}
	if edit && r.Clicked() {
		st.ed = editorFor(g, groupMode(g))
	}
	r.Children(func() {
		nui.Icon(c, "arrow.triangle.branch", 14).TextColor(k.Text3).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
				ui.Text(c, "group/"+g.ID).Font(nui.Mono).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
				if g.Automatic {
					kit.Chip(c, nui.T("Automatic"))
				}
				if g.Customised {
					kit.Chip(c, nui.T("Customised"))
				}
			})
			ui.Text(c, groupLine(g)).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine()
		})
		if edit {
			nui.Icon(c, "chevron.right", 12).TextColor(k.Text3).Shrink(0)
		}
	})
	return r
}

// groupMode is how a group's drawer edits it: an automatic group's pins,
// or the person's own group.
func groupMode(g client.Group) string {
	if g.Automatic {
		return "pin"
	}
	return "edit"
}

// groupLine is a group's row's second line: what it does and how many
// candidates it has.
func groupLine(g client.Group) string {
	var head string
	switch {
	case g.Automatic:
		head = nui.T("Automatic")
		if h := client.AutomaticHints["group/"+g.ID]; h != "" {
			head = nui.T(h)
		}
	case g.Tiers != nil:
		head = nui.T("By difficulty")
	default:
		s := strategyName[g.Strategy]
		if s == "" {
			s = "Smart quota savings"
		}
		head = nui.T(s)
	}
	if n := len(g.Models); n > 0 && g.Tiers == nil && !g.Automatic {
		head += " · " + nui.T("{0} candidates", n)
	}
	return head
}

// shortRef is a ref without its provider: "claude-opus-5-5".
func shortRef(ref string) string {
	if strings.HasPrefix(ref, "group/") {
		return ref
	}
	if _, m, ok := strings.Cut(ref, "/"); ok {
		return m
	}
	return ref
}

// usesOf is where a group is chosen in the app: agent programs'
// defaults and conversations running on it.
func usesOf(w *client.Workspace, id string) []string {
	ref := "group/" + id
	var out []string
	for _, pr := range w.Programs {
		if w.Defaults[pr.ID].Model == ref {
			out = append(out, nui.T("{0}'s default", pr.Name))
		}
	}
	n := 0
	for _, a := range w.Agents {
		if a.Model == ref {
			switch a.Status {
			case client.StatusDone, client.StatusStopped, client.StatusError:
			default:
				n++
			}
		}
	}
	if n > 0 {
		out = append(out, nui.T("{0} running conversations", n))
	}
	return out
}

func deleteConfirm(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, g client.Group) {
	k := nui.Tok(c)
	uses := usesOf(w, g.ID)
	var inUse *client.InUse
	if errors.As(st.delErr, &inUse) {
		uses = append(uses, inUse.UsedBy...)
	}
	ui.Column(c).Gap(6).Children(func() {
		ui.Text(c, nui.T("Delete group/{0}?", g.ID)).FontWeight(600).TextColor(k.Text)
		if len(uses) > 0 {
			ui.Text(c, nui.T("It is in use: {0}. Those requests will find no model.", strings.Join(uses, ", "))).FontSize(nui.FSSm).TextColor(k.RedFG)
		} else {
			ui.Text(c, nui.T("Nothing uses it now.")).FontSize(nui.FSSm).TextColor(k.Text2)
		}
		ui.Row(c).Gap(8).Children(func() {
			force := inUse != nil
			label := nui.T("Delete group/{0}", g.ID) // not "Delete": its card's button, beside it, says that
			if force {
				label = nui.T("Delete anyway")
			}
			if nui.Btn(c, label, "trash", nui.BtnPrimary, nui.BtnSm).Background(k.Red).Clicked() {
				id := g.ID
				var err error
				p.App.Do(func(ctx context.Context, s client.Source) error {
					ge, ok := s.(client.QuotaRoutingAPI)
					if !ok {
						return client.ErrUnsupported
					}
					err = ge.DeleteGroup(ctx, id, force)
					if errors.As(err, &inUse) {
						return nil // shown in the box, not as a toast
					}
					return err
				}, func() {
					if err != nil {
						st.delErr = err
						return
					}
					st.del, st.delErr, st.ed = "", nil, nil
					p.App.Toast(nui.T("Deleted group/{0}", id))
				})
			}
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.del, st.delErr = "", nil
			}
		})
	})
}

// modelsFor are the choices for a group's member or tier: the pool's
// models and the other groups.
func modelsFor(w *client.Workspace, self string) []client.ModelInfo {
	var out []client.ModelInfo
	for _, m := range w.Models {
		if m.ID != "group/"+self {
			out = append(out, m)
		}
	}
	return out
}

// tierModels uses the catalog when available. The automatic rankings still
// advertise concrete pool models if the catalog request fails independently.
func tierModels(w *client.Workspace) []client.ModelInfo {
	var models []client.ModelInfo
	seen := map[string]bool{}
	add := func(m client.ModelInfo) {
		if m.ID == "" || m.Group || strings.HasPrefix(m.ID, "group/") || seen[m.ID] {
			return
		}
		seen[m.ID] = true
		models = append(models, m)
	}
	for _, m := range w.Models {
		add(m)
	}
	if len(models) == 0 {
		for _, g := range w.Groups {
			if !g.Automatic {
				continue
			}
			for _, id := range g.Models {
				add(client.ModelInfo{ID: id, Icon: client.IconFor(id)})
			}
			for _, id := range g.Picks {
				add(client.ModelInfo{ID: id, Icon: client.IconFor(id)})
			}
		}
	}
	slices.SortFunc(models, func(a, b client.ModelInfo) int { return strings.Compare(a.ID, b.ID) })
	return models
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
		st := client.GroupSeat{Ref: m, Account: e.accts[i]}
		if strings.HasPrefix(m, "group/") {
			st.Account = ""
		}
		if !slices.Contains(g.Seats, st) {
			g.Seats = append(g.Seats, st)
		}
		withAcct = withAcct || st.Account != ""
	}
	if !withAcct {
		g.Seats = nil // models alone: Models says it all
	}
	g.SwitchBelow, g.SwitchAfter = e.switchBelow, e.switchAfter
	g.DefaultFor = slices.Clone(e.defaultFor)
	g.Strategy, g.Fallback = e.strategy, e.fallback
	if g.Strategy == "smart" {
		g.Strategy = ""
	}
	return g
}

// groupEditor is the editor of st.ed: a new group or an edit (members
// and a strategy, or tiers), or an automatic group's pins.
func groupEditor(c *ui.Context, p *nui.Page, w *client.Workspace, st *state) {
	k := nui.Tok(c)
	e := st.ed
	var g0 client.Group
	for _, g := range w.Groups {
		if g.ID == e.id {
			g0 = g
		}
	}
	opts := modelsFor(w, e.id)
	ui.Column(c).Gap(10).Children(func() {
		if e.mode == "pin" {
			if g0.Tiers != nil {
				ui.Text(c, nui.T("Pin a tier to a model; the others stay automatic")).FontSize(nui.FSSm).TextColor(k.Text2)
				pins := tierModels(w)
				rows := ui.Column(c).Gap(10).AlignSelf(ui.Start)
				active := ui.Local(rows, "active-tier", func() string { return "" })
				rows.Children(func() {
					for _, t := range tiers {
						ui.Row(c.Key(t[0])).Gap(8).AlignItems(ui.Center).Children(func() {
							label := nui.T(t[1])
							ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text).Width(96).Shrink(0).SingleLine()
							nui.TierModelPicker(c, tierRef(&e.tiers, t[0]), pins, label, rows, active).Shrink(1).MinWidth(0)
						})
					}
				})
			} else {
				ui.Text(c, nui.T("Pin a model to go first; the ranking stays behind it")).FontSize(nui.FSSm).TextColor(k.Text2)
				nui.ModelPicker(c, &e.pin, opts, nui.T("Automatic"), 260).Shrink(1).MinWidth(0)
			}
		} else {
			if e.mode == "new" {
				nui.FieldRow(c, nui.T("Name"), func() {
					nui.TextBox(c, &e.name, "coding").Font(nui.Mono).Label(nui.T("Group name")).Grow(1).MinWidth(0)
				})
			}
			nui.FieldRow(c, nui.T("Kind"), func() {
				nui.Seg(c, &e.kind, nui.Opts("members", nui.T("Members"), "tiers", nui.T("By difficulty")))
			})
			if e.kind == "tiers" {
				ui.Text(c, nui.T("Each request goes to the model you set for how hard it is")).FontSize(nui.FSSm).TextColor(k.Text3)
				for _, t := range tiers {
					ui.Row(c.Key(t[0])).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, nui.T(t[1])).FontSize(nui.FSSm).TextColor(k.Text).Width(96).Shrink(0).SingleLine()
						nui.ModelPicker(c, tierRef(&e.tiers, t[0]), opts, nui.T("Fall back"), 220).Shrink(1).MinWidth(0)
					})
				}
			} else {
				ui.Text(c, nui.T("Candidates: a model and, if you like, one account of it. Drag to reorder")).FontSize(nui.FSSm).TextColor(k.Text3)
				membersEditor(c, e, opts, w.Accounts)
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, nui.T("Which account goes first")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
					if e.strategy == "usage" {
						nui.Faint(c, nui.T("Least used first"))
					}
					for _, s := range strategies {
						on := e.strategy == s[0]
						r := ui.ButtonBase(c.Key(fmt.Sprint("s", s[0]))).Padding(5, 8).Gap(8).Radius(8).Justify(ui.Start).AlignItems(ui.Center).Label(nui.T(s[1]))
						if on {
							r.Background(k.AccentSoft)
						} else if r.Hovered() {
							r.Background(k.Hover)
						}
						if r.Clicked() {
							e.strategy = s[0]
						}
						r.Children(func() {
							nui.Dot(c, map[bool]ui.Color{true: k.Accent, false: k.Track}[on], 8)
							ui.Text(c, nui.T(s[1])).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).Width(120).Shrink(0)
							ui.Text(c, nui.T(s[2])).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(1).MinWidth(0)
						})
					}
				})
				switchRules(c, e)
				nui.FieldRow(c, nui.T("When all are used up"), func() {
					nui.ModelPicker(c, &e.fallback, opts, nui.T("Nothing more"), 240).Shrink(1).MinWidth(0)
				})
				defaultFor(c, e, w, e.id)
			}
		}
		check(c, &e.allowScarce, nui.T("Allow scarce top-tier models"))
		check(c, &e.crossVendor, nui.T("Disable harness affinity"))
		tryNow(c, p, e)
		msg := ""
		if e.mode != "new" || e.name != "" {
			msg = e.check(w)
		}
		if msg != "" {
			ui.Text(c, msg).FontSize(nui.FSSm).TextColor(k.RedFG)
		}
		ui.Row(c).Gap(8).Children(func() {
			ok := e.check(w) == ""
			if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Disabled(!ok).Clicked() && ok {
				g := e.group(&g0)
				create := e.mode == "new"
				reset := e.mode == "pin" && g.Tiers == nil && g.Models[0] == ""
				if reset && (g.AllowScarce || g.CrossVendor) {
					g.Models = nil
					reset = false
				}
				if e.mode == "pin" && g.Tiers != nil && *g.Tiers == automaticTiers && !g.AllowScarce && !g.CrossVendor {
					reset = true
				}
				p.App.Do(func(ctx context.Context, s client.Source) error {
					ge, ok := s.(client.QuotaRoutingAPI)
					if !ok {
						return client.ErrUnsupported
					}
					if reset {
						return ge.DeleteGroup(ctx, g.ID, false)
					}
					return ge.PutGroup(ctx, g, create)
				}, func() {
					st.ed = nil
					p.App.Toast(nui.T("Saved group/{0}", g.ID))
				})
			}
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.ed = nil
			}
			ui.Spacer(c)
			drawerActions(c, p, w, st, g0)
		})
	})
}

// drawerActions are the drawer's buttons at the right end: Delete for
// the person's own group (asked by the button); Reset to automatic and
// Customise a copy for an automatic one.
func drawerActions(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, g0 client.Group) {
	k := nui.Tok(c)
	e := st.ed
	if e == nil { // saved or cancelled this frame
		return
	}
	switch {
	case e.mode == "edit":
		del := nui.Btn(c, nui.T("Delete group"), "trash", nui.BtnGhost, nui.BtnSm).TextColor(k.RedFG)
		if del.Clicked() {
			st.del, st.delErr = g0.ID, nil
		}
		if st.del == g0.ID {
			open := true
			kit.Popover(c, del, &open, kit.PopoverOpts{}, func() { deleteConfirm(c, p, w, st, g0) })
			if !open {
				st.del, st.delErr = "", nil
			}
		}
	case e.mode == "pin" && g0.Automatic:
		if g0.Customised && nui.Btn(c, nui.T("Reset to automatic"), "restore", nui.BtnGhost, nui.BtnSm).Clicked() {
			id := g0.ID
			p.App.Do(func(ctx context.Context, s client.Source) error {
				ge, ok := s.(client.QuotaRoutingAPI)
				if !ok {
					return client.ErrUnsupported
				}
				return ge.DeleteGroup(ctx, id, false)
			}, func() {
				st.ed = nil
				p.App.Toast(nui.T("group/{0} is automatic again", id))
			})
		}
		if nui.Btn(c, nui.T("Customise a copy"), "copy", nui.BtnGhost, nui.BtnSm).Clicked() {
			st.ed = editorFor(g0, "copy")
		}
	}
}

// memberDrag is the value a candidate row drags: its index.
type memberDrag int

// membersEditor is the candidates in order (SPEC §7): each a model and
// an account of it (any, or one), dragged into place or moved up and
// down, removed; one more added.
func membersEditor(c *ui.Context, e *editor, opts []client.ModelInfo, accounts []client.Account) {
	k := nui.Tok(c)
	e.fitAccts()
	ui.Column(c).Gap(6).Children(func() {
		from, to := -1, -1
		remove := -1
		for i := range e.members {
			row := ui.Row(c.Key(fmt.Sprint("mem", i))).Gap(6).AlignItems(ui.Center).Radius(6).Label(nui.T("Candidate {0}", i+1))
			row.Drag(memberDrag(i))
			if row.Dragging() {
				row.Opacity(.5)
			}
			if f, over := ui.DragOver[memberDrag](row); over && int(f) != i {
				row.Shadow(0, -2, 0, 0, k.Accent)
			}
			if f, ok := ui.Drop[memberDrag](row); ok && int(f) != i {
				from, to = int(f), i
			}
			row.Children(func() {
				nui.Icon(c, "drag", 14).TextColor(k.Text3).Shrink(0)
				nui.ModelPicker(c, &e.members[i], opts, nui.T("Choose a model"), 190).Shrink(1).MinWidth(0)
				if ao := accountOpts(e.members[i], accounts); len(ao) > 1 {
					if !slices.ContainsFunc(ao, func(o nui.Option) bool { return o.Value == e.accts[i] }) {
						e.accts[i] = "" // its model changed: any account
					}
					// The account keeps its words ("任一账号" was cut to
					// "任—…"); the model's name gives way instead.
					nui.Dropdown(c, &e.accts[i], ao, nui.DropdownOpts{Small: true, Width: 118}).Shrink(0)
				} else {
					e.accts[i] = ""
				}
				// Up and down keep their places in every row (the first has
				// no up, the last no down), so the rows line up.
				if i > 0 {
					if nui.IconBtn(c, "chevron.up", nui.T("Move up"), 12).Clicked() {
						from, to = i, i-1
					}
				} else {
					ui.Box(c).Size(26, 26).Shrink(0)
				}
				if i < len(e.members)-1 {
					if nui.IconBtn(c, "chevron.down", nui.T("Move down"), 12).Clicked() {
						from, to = i, i+1
					}
				} else {
					ui.Box(c).Size(26, 26).Shrink(0)
				}
				if len(e.members) > 1 && nui.IconBtn(c, "xmark", nui.T("Remove"), 12).Clicked() {
					remove = i
				}
			})
		}
		if from >= 0 {
			e.move(from, to)
		}
		if remove >= 0 {
			e.members = slices.Delete(e.members, remove, remove+1)
			e.accts = slices.Delete(e.accts, remove, remove+1)
		}
		if nui.Btn(c, nui.T("Add a model"), "plus", nui.BtnGhost, nui.BtnSm).AlignSelf(ui.Start).Clicked() {
			e.members, e.accts = append(e.members, ""), append(e.accts, "")
		}
	})
}

// accountOpts are the accounts a candidate of model ref can be held to:
// any, then each account of its provider. A group has none to choose.
func accountOpts(ref string, accounts []client.Account) []nui.Option {
	pid, _, ok := strings.Cut(ref, "/")
	if !ok || pid == "group" {
		return nil
	}
	out := []nui.Option{{Value: "", Label: nui.T("Any account")}}
	for _, a := range accounts {
		if a.Provider != pid {
			continue
		}
		id := strings.TrimPrefix(a.ID, pid+"/")
		label := a.Label
		if a.Mask != "" {
			label += " " + a.Mask
		}
		if label == "" {
			label = id
		}
		out = append(out, nui.Option{Value: id, Label: label})
	}
	return out
}

// switchRules is 什么时候换下一个 (SPEC §7): allowance below X %, or N
// errors in a row, puts an account behind the group's others.
func switchRules(c *ui.Context, e *editor) {
	k := nui.Tok(c)
	pct := func(n int) string {
		if n == 0 {
			return nui.T("Only when used up")
		}
		return nui.T("Under {0}% left", n)
	}
	errs := func(n int) string {
		if n == 0 {
			return nui.T("Never by errors")
		}
		return nui.T("After {0} errors in a row", n)
	}
	ui.Column(c).Gap(6).Children(func() {
		ui.Text(c, nui.T("When to move on to the next")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
		nui.FieldRow(c, nui.T("Allowance"), func() {
			below := fmt.Sprint(e.switchBelow)
			if nui.Dropdown(c, &below, intOpts(switchBelowOpts(), e.switchBelow, pct), nui.DropdownOpts{Small: true, Width: 200}).Changed() {
				fmt.Sscan(below, &e.switchBelow)
			}
		})
		nui.FieldRow(c, nui.T("Errors"), func() {
			after := fmt.Sprint(e.switchAfter)
			if nui.Dropdown(c, &after, intOpts(switchAfterOpts(), e.switchAfter, errs), nui.DropdownOpts{Small: true, Width: 200}).Changed() {
				fmt.Sscan(after, &e.switchAfter)
			}
		})
		nui.Faint(c, nui.T("An account past either goes behind the others until it recovers; the fallback still comes last"))
	})
}

// intOpts are ns as options worded by label, with cur among them.
func intOpts(ns []int, cur int, label func(int) string) []nui.Option {
	if !slices.Contains(ns, cur) {
		ns = append(slices.Clone(ns), cur)
		slices.Sort(ns)
	}
	out := make([]nui.Option, len(ns))
	for i, n := range ns {
		out[i] = nui.Option{Value: fmt.Sprint(n), Label: label(n)}
	}
	return out
}

// defaultFor is 默认给谁用 (SPEC §7): who asking group/auto gets this
// group. Another group that is the default for one is named; saving
// takes it over.
func defaultFor(c *ui.Context, e *editor, w *client.Workspace, self string) {
	k := nui.Tok(c)
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, nui.T("Default for")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
		nui.Faint(c, nui.T("Who asks for group/auto and gets this group instead"))
		for _, r := range defaultRoles() {
			on := slices.Contains(e.defaultFor, r[0])
			was := on
			ui.Row(c.Key("df" + r[0])).Gap(8).AlignItems(ui.Center).Children(func() {
				check(c, &on, nui.T(r[1]))
				if other := defaultHolder(w, r[0], self); other != "" && !on {
					nui.Faint(c, nui.T("now group/{0}", other))
				}
			})
			if on != was {
				if on {
					e.defaultFor = append(e.defaultFor, r[0])
				} else {
					e.defaultFor = slices.DeleteFunc(e.defaultFor, func(x string) bool { return x == r[0] })
				}
			}
		}
	})
}

// defaultHolder is the group other than self that is the default for role.
func defaultHolder(w *client.Workspace, role, self string) string {
	for _, g := range w.Groups {
		if g.ID != self && slices.Contains(g.DefaultFor, role) {
			return g.ID
		}
	}
	return ""
}

// tryNow is 现在试一次 (SPEC §7): the Hub's own router says, for the
// saved group, which candidate it would pick now and why each other one
// is skipped or waits (gateway.TryForHarness, nothing sent). A new group
// is tried once saved.
func tryNow(c *ui.Context, p *nui.Page, e *editor) {
	nui.SectLabel(c, nui.T("Try it now"))
	if e.id == "" {
		nui.Faint(c, nui.T("Save the group first, then try it"))
		return
	}
	if e.harness == "" {
		e.harness = "codex"
	}
	kit.Row(c).Wrap().Children(func() {
		if nui.Btn(c, nui.T("See who it would pick now"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			e.tries++
		}
		if nui.Seg(c, &e.harness, nui.Opts("codex", "Codex", "claude", "Claude", "antigravity", "Antigravity")).Changed() && e.tries == 0 {
			e.tries = 1
		}
	})
	if len(e.defaultFor) > 0 {
		// As one it is the default for: group/auto asked, as the gateway
		// would send it here.
		roles := []string{"", nui.T("This group")}
		for _, r := range defaultRoles() {
			if slices.Contains(e.defaultFor, r[0]) {
				roles = append(roles, r[0], nui.T("group/auto from {0}", nui.T(r[1])))
			}
		}
		if !slices.Contains(e.defaultFor, e.role) {
			e.role = ""
		}
		if nui.Seg(c, &e.role, nui.Opts(roles...)).Changed() && e.tries == 0 {
			e.tries = 1
		}
	}
	if e.tries == 0 {
		return
	}
	ref, harness, role := "group/"+e.id, e.harness, e.role
	if role != "" {
		ref = "group/auto"
	}
	res := nui.Load(p.App, fmt.Sprintf("routing-try:%s:%s:%s:%d", ref, harness, role, e.tries), func(ctx context.Context, s client.Source) (*client.TryResult, error) {
		api, ok := s.(client.QuotaRoutingAPI)
		if !ok {
			return nil, client.ErrUnsupported
		}
		return api.TryRouteAs(ctx, ref, harness, role, "tools")
	})
	switch {
	case !res.Ready:
		nui.Loading(c)
	case res.Err != nil:
		nui.Faint(c, nui.ErrText(res.Err))
	case res.Value != nil:
		tryOut(c, res.Value)
	}
}

// tryOut is a dry run's answer, a line per candidate: the one picked,
// the ones skipped with why, the ones after it waiting.
func tryOut(c *ui.Context, r *client.TryResult) {
	k := nui.Tok(c)
	kit.Card(c).Padding(10, 12).Gap(5).Children(func() {
		for _, l := range tryHead(r) {
			ui.Text(c.Key("h"+l), l).FontSize(nui.FSXs).TextColor(k.Text2)
		}
		for i, s := range r.Seats {
			if i == 0 {
				ui.Text(c, "✓ "+nui.T("{0} · {1}: {2}, picked", s.Model, s.Account, seatWhy(r, s))).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
				continue
			}
			line := nui.T("{0} · {1}: after it, standby", s.Model, s.Account)
			if m := movedWhy(r, s); m != "" {
				line = nui.T("{0} · {1}: {2}, moved behind the others", s.Model, s.Account, m)
			}
			ui.Text(c.Key(fmt.Sprint("s", i)), "· "+line).FontSize(nui.FSSm).TextColor(k.Text3)
		}
		for i, s := range r.Skipped {
			ui.Text(c.Key(fmt.Sprint("x", i)), "✕ "+nui.T("{0} · {1}: {2}, skipped", s.Model, s.Account, skipWhy(s))).FontSize(nui.FSSm).TextColor(k.Text2)
		}
		if r.Nothing != "" {
			ui.Text(c, nui.T(r.Nothing)).FontSize(nui.FSSm).TextColor(k.RedFG)
			if len(r.Paused) > 0 {
				ui.Text(c, nui.T("Paused: {0}. A request now is refused; resume one on the Quotas page", strings.Join(r.Paused, ", "))).FontSize(nui.FSXs).TextColor(k.RedFG)
			}
		}
		if len(r.Seats)+len(r.Skipped) == 0 && r.Nothing == "" {
			nui.Faint(c, nui.T("No candidates yet"))
		}
		if r.NoSticky {
			nui.Faint(c, nui.T("A conversation already on an account stays there; this try has none."))
		}
	})
}

// tryHead are the lines above a dry run's candidates: who it was asked
// as and the group's own rules, so the answer names what decided it.
func tryHead(r *client.TryResult) []string {
	var out []string
	if r.Defaulted != "" {
		for _, d := range defaultRoles() {
			if d[0] == r.Defaulted {
				out = append(out, nui.T("group/auto from {0} goes to group/{1}, its default", nui.T(d[1]), r.DefaultGroup))
			}
		}
	}
	if name := strategyName[r.Strategy]; name != "" && r.Strategy != "" {
		out = append(out, nui.T("Picked by: {0}", nui.T(name)))
	}
	if ru := r.Rules; ru != nil {
		if ru.Listed {
			out = append(out, nui.T("Only the accounts listed serve their models"))
		}
		switch {
		case ru.SwitchBelow > 0 && ru.SwitchAfter > 0:
			out = append(out, nui.T("Moves on under {0}% left or after {1} errors in a row", ru.SwitchBelow, ru.SwitchAfter))
		case ru.SwitchBelow > 0:
			out = append(out, nui.T("Moves on under {0}% left", ru.SwitchBelow))
		case ru.SwitchAfter > 0:
			out = append(out, nui.T("Moves on after {0} errors in a row", ru.SwitchAfter))
		}
	}
	return out
}

// seatWhy is why the first candidate was picked: what it has left, and
// its price when the group picks the cheapest.
func seatWhy(r *client.TryResult, s client.TrySeat) string {
	if r.Strategy == "cheap" && s.Price > 0 {
		return nui.T("{0}, ${1} per million tokens", seatLeft(s), fmt.Sprintf("%.2f", s.Price))
	}
	if m := movedWhy(r, s); m != "" {
		return nui.T("{0}; every other is worse off", m)
	}
	return seatLeft(s)
}

// movedWhy says which of the group's thresholds moved s, or "".
func movedWhy(r *client.TryResult, s client.TrySeat) string {
	switch s.Moved {
	case "low":
		below := 0
		if r.Rules != nil {
			below = r.Rules.SwitchBelow
		}
		return nui.T("{0}, under {1}%", seatLeft(s), below)
	case "errors":
		return nui.T("{0} errors in a row", s.Errors)
	}
	return ""
}

// seatLeft is what a candidate has left, in words.
func seatLeft(s client.TrySeat) string {
	if s.Used < 0 {
		return nui.T("no quota reading")
	}
	return nui.T("{0}% left", max(0, 100-int(s.Used+0.5)))
}

// skipWhy is why the router skipped a candidate (TrySeat.Skip).
func skipWhy(s client.TrySeat) string {
	switch s.Skip {
	case "paused":
		return nui.T("paused")
	case "spent":
		return nui.T("quota used up")
	case "resting":
		return nui.T("cooling down")
	case "not_listed":
		return nui.T("not one of the accounts this group lists")
	}
	return nui.T("not available now")
}

// check is a checkbox with its words beside it, both flipping it (the
// checkbox alone names itself only to assistive technology).
func check(c *ui.Context, on *bool, label string) {
	k := nui.Tok(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		nui.CheckBox(c, on, label)
		t := ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text).Cursor(ui.CursorPointer)
		if t.Clicked() {
			*on = !*on
		}
	})
}
