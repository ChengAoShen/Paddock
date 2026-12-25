package settings

import (
	"context"
	"fmt"
	"log"
	"reflect"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Remembered approvals (approvals.tsx RulesSection): standing answers,
// read with nui.Load, changed with App.Do, edited in a form over the list.

// ruleFields are a rule's scope, in the form's order.
var ruleFields = []struct{ key, label string }{
	{"agent", "Agent"}, {"project", "Project"}, {"device", "Machine"}, {"tool", "Tool"}, {"pattern", "Command pattern"}, {"dir", "Directory"},
}

func field(r *client.ApprovalRule, key string) *string {
	switch key {
	case "agent":
		return &r.Agent
	case "project":
		return &r.Project
	case "device":
		return &r.Device
	case "tool":
		return &r.Tool
	case "pattern":
		return &r.Pattern
	case "dir":
		return &r.Dir
	}
	return new(string)
}

const rulesKey = "approval-rules"

func (p *page) rules() {
	k := nui.Tok()
	d := load(p, rulesKey, func(ctx context.Context, api client.SessionAPI) ([]client.ApprovalRule, error) {
		return api.ApprovalRules(ctx)
	})
	by := ui.NewSignal("") // the rules shown: "" (all), "agent", "project", "device", "pattern"
	editing := ui.NewSignal[*client.ApprovalRule](nil)
	small := s.Of(s.FontSize(nui.FSSm), s.TextColor(k.Text3))
	nui.GroupHead(nui.T("Remembered approvals"))
	nui.Card().Style(s.Padding(14), s.Gap(10)).Children(func() {
		ui.Show(func() bool { return p.Workspace() == nil || !d.Ready() }, func() { ui.Text(nui.T("Loading…")).Style(small) }, func() {
			ui.Show(good(d), func() {
				ui.Row().Style(s.Gap(8)).Children(func() {
					nui.Dropdown(by, []nui.Option{
						{Value: "", Label: nui.T("All")}, {Value: "agent", Label: nui.T("By agent")}, {Value: "project", Label: nui.T("By project")},
						{Value: "device", Label: nui.T("By machine")}, {Value: "pattern", Label: nui.T("By pattern")},
					}, nui.DropdownOpts{Label: nui.T("Show"), Small: true}, nil)
					ui.Spacer()
					nui.Faint(nui.T("Dangerous operations always ask")).
						Tooltip(nui.T("Like deleting files, force pushing or touching secrets, whatever the rules"))
					nui.Btn("＋ "+nui.T("Add a rule"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { editing.Set(&client.ApprovalRule{Decision: "allow"}) })
				})
				ui.DynamicOn(editing.Get, func(r *client.ApprovalRule) {
					if r != nil {
						p.ruleEditor(*r, func() { editing.Set(nil) })
					}
				})
				p.ruleRows(d, by.Get, func(r client.ApprovalRule) { editing.Set(&r) }, small)
			}, func() {
				// Plain words, never the request's own ("agentd: GET
				// /v1/rules: 404 Not Found"): an old Hub has no rules, an
				// unreachable one shows them once it answers.
				ui.Watch(func() string {
					if err := d.Get().Err; err != nil {
						return err.Error()
					}
					return ""
				}, func(err, _ string) {
					if err != "" {
						log.Printf("settings: approval rules: %s", err)
					}
				})
				ui.Text(func() string {
					if err := d.Get().Err; err != nil && oldHubErr(err) {
						return nui.T("This Hub cannot keep rules yet. “Always allow” is remembered by the agent itself.")
					}
					return nui.T("The rules show once the Hub answers.")
				}).Style(small)
			})
		})
	})
}

func (p *page) ruleRows(d *nui.Loaded[[]client.ApprovalRule], by func() string, edit func(client.ApprovalRule), small s.Attr) {
	type row struct {
		client.ApprovalRule
		chips [][2]string
	}
	rows := ui.NewMemoFunc(func() []row {
		w := p.Workspace()
		var out []row
		for _, r := range d.Value() {
			if by() == "" || *field(&r, by()) != "" {
				out = append(out, row{r, ruleChips(w, r)})
			}
		}
		return out
	}, func(x, y []row) bool { return reflect.DeepEqual(x, y) })
	ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
		ui.Text(nui.T("No rules. \"Always allow\" on an approval adds one.")).Style(small)
	}, func() {
		ui.Column().Dividers(s.Rule{Width: 1, Color: nui.Tok().Hairline}).Children(func() {
			ui.For(rows, func(r row) string { return r.ID }, func(r row) { p.ruleRow(r.ApprovalRule, r.chips, func() { edit(r.ApprovalRule) }) })
		})
	})
}

// ruleChips are what a rule matches, each a name and its value.
func ruleChips(w *client.Workspace, r client.ApprovalRule) [][2]string {
	var out [][2]string
	add := func(label, v string) {
		if v != "" {
			out = append(out, [2]string{label, v})
		}
	}
	for _, f := range ruleFields {
		v := *field(&r, f.key)
		switch f.key {
		case "agent":
			v = programName(w, v)
		case "project":
			v = projectName(w, v)
		}
		add(nui.T(f.label), v)
	}
	// What a Hub's rule says beyond the form's fields.
	add(nui.T("Tool kind"), r.Kind)
	add(nui.T("URL"), r.URL)
	add(nui.T("Team"), r.Team)
	add(nui.T("Task"), r.Task)
	if len(out) == 0 {
		out = append(out, [2]string{"", nui.T("Everything")})
	}
	if r.Session != "" {
		out = append(out, [2]string{"", nui.T("One conversation")})
	}
	return out
}

func programName(w *client.Workspace, id string) string {
	if i := slices.IndexFunc(w.Programs, func(p client.Program) bool { return p.ID == id }); i >= 0 {
		return w.Programs[i].Name
	}
	return id
}

// projectName is a project's name for a rule's project, which is its id
// or its path; anything else shows as is.
func projectName(w *client.Workspace, v string) string {
	for _, pr := range w.Projects {
		if v != "" && (pr.ID == v || pr.Path == v) {
			return pr.Name
		}
	}
	return v
}

func (p *page) ruleRow(r client.ApprovalRule, chips [][2]string, edit func()) {
	ui.Row().Style(s.Gap(10), s.Padding(8, 2)).Children(func() {
		if r.Decision == "allow" {
			nui.Pill(nui.T("Allow"), nui.ToneOK)
		} else {
			nui.Pill(nui.T("Deny"), nui.ToneError)
		}
		// How often it applied, and its buttons: at the row's end, or on a
		// phone under what it matches, where the row has no room for both.
		tail := func() {
			nui.Faint(nui.T("used {0}×", r.Uses)).Style(s.SingleLine(true), s.NoShrink(true))
			nui.Btn(nui.T("Edit"), "", nui.BtnDefault, nui.BtnXs).OnClick(edit)
			nui.Btn(nui.T("Delete"), "", nui.BtnDefault, nui.BtnXs).OnClick(func() {
				p.App.Do(func(ctx context.Context, src client.Source) error {
					api, ok := src.(client.SessionAPI)
					if !ok {
						return client.ErrUnsupported
					}
					return api.DeleteApprovalRule(ctx, r.ID)
				}, func() { p.App.Reload(rulesKey) })
			})
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(4)).Children(func() {
				for _, c := range chips {
					nui.Chip(c[0], c[1])
				}
			})
			if r.Note != "" {
				nui.Faint(r.Note)
			}
			if p.Phone {
				ui.Row().Style(s.Gap(6), s.Padding(2, 0, 0, 0)).Children(tail)
			}
		})
		if !p.Phone {
			tail()
		}
	})
}

// ruleEditor is the form of a rule being added or edited; done closes it.
func (p *page) ruleEditor(r client.ApprovalRule, done func()) {
	decision, note := ui.NewSignal(r.Decision), ui.NewSignal(r.Note)
	parts := map[string]*ui.Signal[string]{}
	for _, f := range ruleFields {
		parts[f.key] = ui.NewSignal(*field(&r, f.key))
	}
	choose := func(at *ui.Signal[string], list func(w *client.Workspace) []nui.Option) {
		options := nui.PickList(p.Page, func(w *client.Workspace) []nui.Option {
			return append([]nui.Option{{Value: "", Label: nui.T("Any")}}, list(w)...)
		})
		nui.Dropdown(at, options, nui.DropdownOpts{Small: true, Placeholder: nui.T("Any")}, nil)
	}
	nui.Card().Style(s.Padding(12), s.Gap(8)).Children(func() {
		nui.Seg(decision, nui.Opts("allow", nui.T("Allow"), "deny", nui.T("Deny")), nil)
		ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1).Min(0))), s.Gap(8)).Children(func() {
			for _, f := range ruleFields {
				at := parts[f.key]
				labelled(nui.T(f.label), 38, func() {
					switch f.key {
					case "agent":
						choose(at, func(w *client.Workspace) (out []nui.Option) {
							for _, pr := range w.Programs {
								out = append(out, nui.Option{Value: pr.ID, Label: pr.Name, Logo: pr.Icon})
							}
							return out
						})
					case "device":
						choose(at, func(w *client.Workspace) (out []nui.Option) {
							for _, d := range w.Devices {
								if d.Kind != "phone" {
									out = append(out, nui.Option{Value: d.Name, Label: d.Name})
								}
							}
							return out
						})
					case "pattern", "dir":
						nui.PlainInput(at, nui.T("Any")).Style(s.Font(nui.Mono)).Label(nui.T(f.label))
					default:
						nui.PlainInput(at, nui.T("Any")).Label(nui.T(f.label))
					}
				})
			}
		})
		labelled(nui.T("Note"), 38, func() { nui.PlainInput(note, "").Label(nui.T("Note")) })
		ui.Row().Style(s.Gap(6), s.Justify(s.End)).Children(func() {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).OnClick(done)
			nui.Btn(nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).OnClick(func() {
				r.Decision, r.Note = decision.Peek(), note.Peek()
				for key, at := range parts {
					*field(&r, key) = at.Peek()
				}
				p.App.Do(func(ctx context.Context, src client.Source) error {
					api, ok := src.(client.SessionAPI)
					if !ok {
						return client.ErrUnsupported
					}
					if _, err := api.SaveApprovalRule(ctx, r); err != nil {
						return fmt.Errorf("%s: %w", nui.T("Save"), err)
					}
					return nil
				}, func() {
					done()
					p.App.Reload(rulesKey)
				})
			})
		})
	})
}
