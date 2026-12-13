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
}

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
	strategy                 string
	allowScarce, crossVendor bool
	harness                  string
	fallback                 string
	tiers                    client.Tiers
	pin                      string
}

func newEditor() *editor {
	return &editor{mode: "new", kind: "members", members: []string{""}, strategy: "smart"}
}

func editorFor(g client.Group, mode string) *editor {
	e := &editor{mode: mode, id: g.ID, name: g.ID, kind: "members", members: slices.Clone(g.Models), strategy: g.Strategy, fallback: g.Fallback, allowScarce: g.AllowScarce, crossVendor: g.CrossVendor}
	if e.strategy == "" {
		e.strategy = "smart"
	}
	if g.Tiers != nil {
		e.kind, e.tiers = "tiers", *g.Tiers
	}
	if len(e.members) == 0 {
		e.members = []string{""}
	}
	if mode == "copy" {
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

// groupsSection is the groups' heading and cards, and the editor's drawer.
func groupsSection(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, edit bool) {
	ui.Row(c).Margin(4, 0, 8, 0).Gap(8).Children(func() {
		nui.SectLabel(c, nui.T("Groups")).Grow(1)
		if edit && st.ed == nil && nui.Btn(c, nui.T("New group"), "plus", nui.BtnDefault, nui.BtnSm).Clicked() {
			st.ed = newEditor()
		}
	})
	// Making or changing a group is a drawer at the right (SPEC §7): the
	// cards stay where they are. It has input, so a press on the page
	// does not throw it away; Escape and Close do.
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
	if len(w.Groups) == 0 {
		if st.ed == nil {
			nui.Empty(c, nui.T("No groups"), func() {
				if edit {
					ui.Text(c, nui.T("Make one with New group above")).TextAlign(ui.Center)
				}
			})
		}
		return
	}
	nui.CardGrid(c, 300, 0, 12).Margin(0, 0, 22, 0).Children(func() {
		for _, g := range w.Groups {
			groupCard(c.Key(g.ID), p, w, st, g, edit)
		}
	})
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

func groupCard(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, g client.Group, edit bool) {
	k := nui.Tok(c)
	kit.Card(c).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "group/"+g.ID).Font(nui.Mono).FontWeight(600).TextColor(k.Text).Shrink(1).MinWidth(0).SingleLine()
			ui.Box(c).Grow(1)
			if g.Automatic {
				nui.Pill(c, nui.T("Automatic"), nui.ToneAccent)
				if g.Customised {
					nui.Chip(c, "", nui.T("Customised"))
				}
			} else {
				name := nui.T("By difficulty")
				if g.Tiers == nil {
					s := strategyName[g.Strategy]
					if s == "" {
						s = "Smart quota savings"
					}
					name = nui.T(s)
				}
				nui.Chip(c, "", name)
			}
		})
		if hint := client.AutomaticHints["group/"+g.ID]; g.Automatic && hint != "" {
			ui.Text(c, nui.T(hint)).FontSize(nui.FSSm).TextColor(k.Text3)
		}
		groupBody(c, g)
		if !edit {
			return
		}
		ui.Spacer(c) // the buttons sit at the card's bottom, whatever its row's height
		ui.Row(c).Gap(6).Wrap().Margin(4, 0, 0, 0).Children(func() {
			if g.Automatic {
				if nui.Btn(c, nui.T("Customise"), "pin", nui.BtnDefault, nui.BtnSm).Clicked() {
					st.ed = editorFor(g, "pin")
				}
				if g.Customised && nui.Btn(c, nui.T("Reset to automatic"), "restore", nui.BtnGhost, nui.BtnSm).Clicked() {
					id := g.ID
					p.App.Do(func(ctx context.Context, s client.Source) error {
						ge, ok := s.(client.QuotaRoutingAPI)
						if !ok {
							return client.ErrUnsupported
						}
						return ge.DeleteGroup(ctx, id, false)
					}, func() { p.App.Toast(nui.T("group/{0} is automatic again", id)) })
				}
				if nui.Btn(c, nui.T("Customise a copy"), "copy", nui.BtnGhost, nui.BtnSm).Clicked() {
					st.ed = editorFor(g, "copy")
				}
				return
			}
			if nui.Btn(c, nui.T("Edit"), "wrench", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.ed = editorFor(g, "edit")
			}
			del := nui.Btn(c, nui.T("Delete"), "trash", nui.BtnGhost, nui.BtnSm)
			if del.Clicked() {
				st.del, st.delErr = g.ID, nil
			}
			// Asked by the button, over the page (SPEC §0.3).
			if st.del == g.ID {
				open := true
				kit.Popover(c, del, &open, kit.PopoverOpts{}, func() { deleteConfirm(c, p, w, st, g) })
				if !open {
					st.del, st.delErr = "", nil
				}
			}
		})
	})
}

// groupBody is what a group routes to: tiers with what each picks now,
// or members in order, and the fallback.
func groupBody(c *ui.Context, g client.Group) {
	k := nui.Tok(c)
	ui.Column(c).Gap(4).Children(func() {
		if g.Tiers != nil {
			for _, t := range tiers {
				ui.Row(c.Key(t[0])).Gap(6).AlignItems(ui.Center).Children(func() {
					nui.Faint(c, nui.T(t[1])).Width(96).Shrink(0).SingleLine()
					ref := g.Tiers.Ref(t[0])
					pick := g.Picks[t[0]]
					shown := ref
					if pick != "" && (g.Automatic || ref == "" || strings.HasPrefix(ref, "group/")) {
						shown = pick
					}
					if shown == "" {
						shown = "—"
					}
					if pick != "" {
						nui.Logo(c, client.IconFor(shortRef(pick)), "", 13)
					}
					ui.Text(c, shortRef(shown)).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
					if g.Automatic && ref != "" && !strings.HasPrefix(ref, "group/") {
						nui.Icon(c, "pin", 12).TextColor(k.AccentInk).Tooltip(nui.T("Pinned"))
					}
					// An empty tier: the group's other tiers serve it; a tier that
					// serves nothing now says what took its place.
					if fb := g.TierFallback[t[0]]; fb != "" {
						nui.Faint(c, nui.T("stand-in")).TextColor(k.OrangeFG).Shrink(0).SingleLine().Tooltip(fb)
					} else if ref == "" && !g.Automatic {
						nui.Faint(c, nui.T("not set")).Shrink(0).SingleLine().Tooltip(nui.T("This tier is not set: the group's other tiers serve it"))
					}
				})
			}
		}
		show := g.Models
		more := 0
		if g.Automatic && len(show) > 3 {
			show, more = show[:3], len(show)-3
		}
		for i, m := range show {
			ui.Row(c.Key(fmt.Sprint("m", m))).Gap(6).AlignItems(ui.Center).Children(func() {
				nui.Faint(c, fmt.Sprint(i+1)).Width(14).Shrink(0)
				if !strings.HasPrefix(m, "group/") {
					nui.Logo(c, client.IconFor(shortRef(m)), "", 13)
				}
				ui.Text(c, m).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
				if g.Automatic && g.Auto && i == 0 {
					nui.Icon(c, "pin", 12).TextColor(k.AccentInk).Tooltip(nui.T("Pinned"))
				}
			})
		}
		if more > 0 {
			nui.Faint(c, nui.T("then {0} more, weaker first", more))
		}
		if g.Fallback != "" {
			ui.Row(c).Gap(6).Children(func() {
				nui.Faint(c, nui.T("When all are used up")).Shrink(0)
				ui.Text(c, g.Fallback).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
			})
		}
	})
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
					st.del, st.delErr = "", nil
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
	for _, m := range e.members {
		if m != "" && !slices.Contains(g.Models, m) {
			g.Models = append(g.Models, m)
		}
	}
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
				ui.Text(c, nui.T("Members in order, or by quota")).FontSize(nui.FSSm).TextColor(k.Text3)
				membersEditor(c, e, opts)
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
				nui.FieldRow(c, nui.T("When all are used up"), func() {
					nui.ModelPicker(c, &e.fallback, opts, nui.T("Nothing more"), 240).Shrink(1).MinWidth(0)
				})
			}
		}
		nui.CheckBox(c, &e.allowScarce, nui.T("Allow scarce top-tier models"))
		nui.CheckBox(c, &e.crossVendor, nui.T("Disable harness affinity"))
		if e.id != "" {
			groupPreview(c, p, e)
		}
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
		})
	})
}

// membersEditor is the members in order: each a model, moved up or
// down, removed; one more added.
func membersEditor(c *ui.Context, e *editor, opts []client.ModelInfo) {
	k := nui.Tok(c)
	ui.Column(c).Gap(6).Children(func() {
		move := -1
		dir := 0
		remove := -1
		for i := range e.members {
			ui.Row(c.Key(fmt.Sprint("mem", i))).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprint(i+1)).FontSize(nui.FSSm).TextColor(k.Text3).Width(16).Shrink(0)
				nui.ModelPicker(c, &e.members[i], opts, nui.T("Choose a model"), 240).Shrink(1).MinWidth(0)
				if i > 0 && nui.IconBtn(c, "chevron.up", nui.T("Move up"), 12).Clicked() {
					move, dir = i, -1
				}
				if i < len(e.members)-1 && nui.IconBtn(c, "chevron.down", nui.T("Move down"), 12).Clicked() {
					move, dir = i, 1
				}
				if len(e.members) > 1 && nui.IconBtn(c, "xmark", nui.T("Remove"), 12).Clicked() {
					remove = i
				}
			})
		}
		if move >= 0 {
			j := move + dir
			e.members[move], e.members[j] = e.members[j], e.members[move]
		}
		if remove >= 0 {
			e.members = slices.Delete(e.members, remove, remove+1)
		}
		if nui.Btn(c, nui.T("Add a model"), "plus", nui.BtnGhost, nui.BtnSm).AlignSelf(ui.Start).Clicked() {
			e.members = append(e.members, "")
		}
	})
}

func groupPreview(c *ui.Context, p *nui.Page, e *editor) {
	if e.harness == "" {
		e.harness = "codex"
	}
	nui.SectLabel(c, nui.T("Current first-hop preview"))
	nui.Seg(c, &e.harness, nui.Opts("codex", "Codex", "claude", "Claude", "antigravity", "Antigravity"))
	ref, harness := "group/"+e.id, e.harness
	preview := nui.Load(p.App, "routing-preview:"+ref+":"+harness, func(ctx context.Context, s client.Source) (*client.TryResult, error) {
		api, ok := s.(client.QuotaRoutingAPI)
		if !ok {
			return nil, client.ErrUnsupported
		}
		return api.TryRouteForHarness(ctx, ref, harness, "tools")
	})
	switch {
	case !preview.Ready:
		nui.Loading(c)
	case preview.Err != nil:
		nui.Faint(c, nui.ErrText(preview.Err))
	case preview.Value != nil && len(preview.Value.Seats) > 0:
		seat := preview.Value.Seats[0]
		nui.Faint(c, seat.Model+" · "+seat.Account)
	default:
		nui.Faint(c, nui.T("No eligible routing account"))
	}
}
