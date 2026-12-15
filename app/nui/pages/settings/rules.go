package settings

import (
	"context"
	"fmt"
	"log"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// Approval rules (approvals.tsx RulesSection): standing answers, read
// with nui.Load, changed with App.Do, edited in a form kept in the page's
// state. The pattern for any list a page reads beyond the workspace.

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

// ruleForm is a rule being added or edited.
type ruleForm struct {
	r client.ApprovalRule
}

const rulesKey = "approval-rules"

func loadRules(ctx context.Context, s client.Source) ([]client.ApprovalRule, error) {
	ap, ok := s.(client.SessionAPI)
	if !ok {
		return nil, client.ErrUnsupported
	}
	return ap.ApprovalRules(ctx)
}

func rules(c *ui.Context, p *nui.Page, st *state) {
	k := nui.Tok(c)
	nui.GroupHead(c, nui.T("Remembered approvals"))
	nui.Card(c).Padding(14).Gap(10).Children(func() {
		w := p.Workspace()
		if w == nil {
			nui.Loading(c)
			return
		}
		d := nui.Load(p.App, rulesKey, loadRules)
		switch {
		case !d.Ready:
			ui.Text(c, nui.T("Loading…")).FontSize(nui.FSSm).TextColor(k.Text3)
			return
		case d.Err != nil:
			// Plain words, never the request's own ("agentd: GET
			// /v1/rules: 404 Not Found"): an old Hub has no rules, an
			// unreachable one shows them once it answers.
			msg := nui.T("The rules show once the Hub answers.")
			if oldHubErr(d.Err) {
				msg = nui.T("This Hub cannot keep rules yet. “Always allow” is remembered by the agent itself.")
			}
			log.Printf("settings: approval rules: %v", d.Err)
			ui.Text(c, msg).FontSize(nui.FSSm).TextColor(k.Text3)
			return
		}
		ui.Row(c).Gap(8).Children(func() {
			show := []nui.Option{
				{Value: "", Label: nui.T("All")}, {Value: "agent", Label: nui.T("By agent")}, {Value: "project", Label: nui.T("By project")},
				{Value: "device", Label: nui.T("By machine")}, {Value: "pattern", Label: nui.T("By pattern")},
			}
			nui.Dropdown(c, &st.by, show, nui.DropdownOpts{Label: nui.T("Show"), Small: true})
			ui.Spacer(c)
			nui.Faint(c, nui.T("Dangerous operations always ask")).
				Tooltip(nui.T("Like deleting files, force pushing or touching secrets, whatever the rules"))
			if nui.Btn(c, "＋ "+nui.T("Add a rule"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.rule = &ruleForm{r: client.ApprovalRule{Decision: "allow"}}
			}
		})
		if st.rule != nil {
			ruleEditor(c, p, st, w)
		}
		var shown []client.ApprovalRule
		for _, r := range d.Value {
			if st.by == "" || *field(&r, st.by) != "" {
				shown = append(shown, r)
			}
		}
		if len(shown) == 0 {
			ui.Text(c, nui.T("No rules. \"Always allow\" on an approval adds one.")).FontSize(nui.FSSm).TextColor(k.Text3)
			return
		}
		ui.Column(c).Dividers(1, k.Hairline).Children(func() {
			for _, r := range shown {
				ruleRow(c, p, st, w, r)
			}
		})
	})
}

func programName(w *client.Workspace, id string) string {
	for _, pr := range w.Programs {
		if pr.ID == id {
			return pr.Name
		}
	}
	return id
}

// projectName is a project's name for a rule's project, which is its id
// or its path; anything else shows as is.
func projectName(w *client.Workspace, v string) string {
	for _, pr := range w.Projects {
		if pr.ID == v || (pr.Path != "" && pr.Path == v) {
			return pr.Name
		}
	}
	return v
}

func ruleRow(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, r client.ApprovalRule) {
	k := nui.Tok(c)
	ui.Row(c.Key(r.ID)).Gap(10).Padding(8, 2).Children(func() {
		if r.Decision == "allow" {
			nui.Pill(c, nui.T("Allow"), nui.ToneOK)
		} else {
			nui.Pill(c, nui.T("Deny"), nui.ToneError)
		}
		// How often it applied, and its buttons: at the row's end, or on a
		// phone under what it matches, where the row has no room for both.
		tail := func() {
			ui.Text(c, nui.T("used {0}×", r.Uses)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
			if nui.Btn(c, nui.T("Edit"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
				st.rule = &ruleForm{r: r}
			}
			if nui.Btn(c, nui.T("Delete"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
				id := r.ID
				p.App.Do(func(ctx context.Context, s client.Source) error {
					ap, ok := s.(client.SessionAPI)
					if !ok {
						return client.ErrUnsupported
					}
					return ap.DeleteApprovalRule(ctx, id)
				}, func() { p.App.Reload(rulesKey) })
			}
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Row(c).Wrap().Gap(4).Children(func() {
				n := 0
				for _, f := range ruleFields {
					v := *field(&r, f.key)
					if v == "" {
						continue
					}
					switch f.key {
					case "agent":
						v = programName(w, v)
					case "project":
						v = projectName(w, v)
					}
					nui.Chip(c, nui.T(f.label), v)
					n++
				}
				// What a Hub's rule says beyond the form's fields.
				for _, x := range [][2]string{{"Tool kind", r.Kind}, {"URL", r.URL}, {"Team", r.Team}, {"Task", r.Task}} {
					if x[1] != "" {
						nui.Chip(c, nui.T(x[0]), x[1])
						n++
					}
				}
				if n == 0 {
					nui.Chip(c, "", nui.T("Everything"))
				}
				if r.Session != "" {
					nui.Chip(c, "", nui.T("One conversation"))
				}
			})
			if r.Note != "" {
				nui.Faint(c, r.Note)
			}
			if p.Phone {
				ui.Row(c).Gap(6).PaddingTop(2).Children(func() {
					tail()
				})
			}
		})
		if !p.Phone {
			tail()
		}
	})
}

// ruleEditor is the form of a rule being added or edited.
func ruleEditor(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	k := nui.Tok(c)
	f := st.rule
	nui.Card(c).Padding(12).Gap(8).Children(func() {
		nui.Seg(c, &f.r.Decision, nui.Opts("allow", nui.T("Allow"), "deny", nui.T("Deny")))
		ui.Grid(c).Columns(3).Gap(8).Children(func() {
			for _, fd := range ruleFields {
				v := field(&f.r, fd.key)
				kit.Field(c, ui.Row(c.Key(fd.key)).MinHeight(38).Padding(0, 12).Gap(8), nui.RTile).
					Children(func() {
						ui.Text(c, nui.T(fd.label)).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
						switch fd.key {
						case "agent":
							opts := []nui.Option{{Value: "", Label: nui.T("Any")}}
							for _, pr := range w.Programs {
								opts = append(opts, nui.Option{Value: pr.ID, Label: pr.Name, Logo: pr.Icon})
							}
							nui.Dropdown(c, v, opts, nui.DropdownOpts{Small: true, Placeholder: nui.T("Any")})
						case "device":
							opts := []nui.Option{{Value: "", Label: nui.T("Any")}}
							for _, d := range w.Devices {
								if d.Kind != "phone" {
									opts = append(opts, nui.Option{Value: d.Name, Label: d.Name})
								}
							}
							nui.Dropdown(c, v, opts, nui.DropdownOpts{Small: true, Placeholder: nui.T("Any")})
						default:
							in := ui.TextInput(c, v).Placeholder(nui.T("Any")).Grow(1).MinWidth(0).FontSize(nui.FSSm).Background(ui.Color{}).Border(0, ui.Color{}).Padding(0)
							if fd.key == "pattern" || fd.key == "dir" {
								in.Font(nui.Mono)
							}
						}
					})
			}
		})
		kit.Field(c, ui.Row(c).MinHeight(38).Padding(0, 12).Gap(8), nui.RTile).Children(func() {
			ui.Text(c, nui.T("Note")).FontSize(nui.FSSm).TextColor(k.Text2)
			ui.TextInput(c, &f.r.Note).Grow(1).FontSize(nui.FSSm).Background(ui.Color{}).Border(0, ui.Color{}).Padding(0)
		})
		ui.Row(c).Gap(6).Children(func() {
			ui.Spacer(c)
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.rule = nil
			}
			if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
				r := f.r
				p.App.Do(func(ctx context.Context, s client.Source) error {
					ap, ok := s.(client.SessionAPI)
					if !ok {
						return client.ErrUnsupported
					}
					if _, err := ap.SaveApprovalRule(ctx, r); err != nil {
						return fmt.Errorf("%s: %w", nui.T("Save"), err)
					}
					return nil
				}, func() {
					st.rule = nil
					p.App.Reload(rulesKey)
				})
			}
		})
	})
}
