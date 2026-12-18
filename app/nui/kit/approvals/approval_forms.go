package approvals

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"paddock/app/nui"
	"slices"
	"strings"
)

func scopeBox(c *ui.Context, p *nui.Page, ap client.Approval, a *client.Agent, st *cardState) {
	k := nui.Tok(c)
	type opt struct{ key, label, detail string }
	var opts []opt
	if ap.Command != "" {
		opts = append(opts, opt{"command", "This command", ap.Command}, opt{"pattern", "Commands like it", ""})
	}
	if ap.Tool != "" {
		opts = append(opts, opt{"tool", "This tool", ap.Tool})
	}
	if ap.Dir != "" {
		opts = append(opts, opt{"dir", "This directory", ap.Dir})
	}
	sess := ""
	if a != nil {
		sess = a.Name + " · " + a.ProgramName
	}
	opts = append(opts, opt{"session", "This conversation", sess})
	box(c).Children(func() {
		nui.Faint(c, nui.T("Always allow for:"))
		for _, o := range opts {
			o := o
			on := st.scope == o.key
			row := ui.Row(c.Key(o.key)).Gap(8).AlignItems(ui.Start).Padding(3, 0)
			row.Children(func() {
				radio(c, on).MarginTop(2)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, nui.T(o.label)).FontSize(nui.FSSm).TextColor(k.Text)
					if o.key == "pattern" {
						in := ui.TextInput(c, &st.pattern).Font(nui.Mono).FontSize(nui.FSSm).Height(26).Label(nui.T("Pattern")).MarginTop(4)
						if in.Focused() {
							st.scope = "pattern"
						}
					} else if o.detail != "" {
						nui.Faint(c, o.detail).SingleLine()
					}
				})
			})
			if row.Clicked() {
				st.scope = o.key
			}
		}
		ui.Row(c).Gap(6).Children(func() {
			ui.Spacer(c)
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.menu = ""
			}
			if nui.Btn(c, nui.T("Always allow"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
				st.menu = ""
				pat := ""
				if st.scope == "pattern" {
					pat = st.pattern
				}
				AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_always", Scope: st.scope, Pattern: pat})
			}
		})
	})
}

// radio is a radio's ring, filled when on.
func radio(c *ui.Context, on bool) ui.Element {
	k := nui.Tok(c)
	r := ui.Box(c).Size(14, 14).Radius(7).Shrink(0).Center()
	if on {
		r.Border(1.5, k.Accent).Children(func() { ui.Box(c).Size(6, 6).Radius(3).Background(k.Accent) })
	} else {
		r.Border(1.5, k.Text3)
	}
	return r
}

func denyBox(c *ui.Context, p *nui.Page, ap client.Approval, st *cardState) {
	box(c).Children(func() {
		in := ui.TextArea(c, &st.why).Placeholder(nui.T("Why, or what to do instead")).FontSize(nui.FSSm).Lines(2, 6).AutoFocus()
		send := func() {
			st.menu = ""
			AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "reject_once", Reason: strings.TrimSpace(st.why)})
		}
		if in.Shortcut(ui.Cmd, ui.KeyEnter) {
			send()
		}
		ui.Row(c).Gap(6).Children(func() {
			ui.Spacer(c)
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.menu = ""
			}
			label := nui.T("Deny")
			if strings.TrimSpace(st.why) != "" {
				label = nui.T("Deny and tell the agent")
			}
			if nui.Btn(c, label, "", nui.BtnDanger, nui.BtnSm).Clicked() {
				send()
			}
		})
	})
}

// questionsReady: the answers can go. A question with choices needs one
// (or the person's own words); one that only asks for words may stay
// empty, as long as something is answered: "anything to add?" after a
// choice is not a reason to hold the choice back.
func questionsReady(qs []client.Question, ans map[string][]string, text map[string]string) bool {
	any := false
	for _, q := range qs {
		if len(ans[q.ID]) > 0 || strings.TrimSpace(text[q.ID]) != "" {
			any = true
		} else if len(q.Options) > 0 {
			return false
		}
	}
	return any
}

// answerable says some question of the card takes an answer: a choice, or
// words of one's own.
func answerable(qs []client.Question) bool {
	for _, q := range qs {
		if len(q.Options) > 0 || !q.Closed {
			return true
		}
	}
	return false
}

// questionCard: the agent asks; choose, or write, and send.
func questionCard(c *ui.Context, p *nui.Page, ap client.Approval, st *cardState, may, sel, phone bool) {
	k := nui.Tok(c)
	qs := ap.Questions
	ready := questionsReady(qs, st.ans, st.text)
	shell(p.App, c, ap, sel, phone).Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			nui.Pill(c, nui.T("Question"), nui.ToneAccent)
			ui.Text(c, ap.Title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
			nui.Faint(c, nui.Ago(ap.Created))
		})
		for _, q := range qs {
			q := q
			ui.Column(c.Key(q.ID)).Gap(6).MinWidth(0).Children(func() {
				ui.Row(c).Gap(6).Wrap().GapY(4).MarginBottom(6).Children(func() {
					if q.Header != "" {
						nui.Chip(c, "", q.Header)
					}
					ui.Text(c, q.Text).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
					if q.Multi {
						nui.Faint(c, "· "+nui.T("choose any"))
					}
				})
				ui.Column(c).Gap(4).Children(func() {
					for _, o := range q.Options {
						o := o
						on := slices.Contains(st.ans[q.ID], o.Label)
						b := ui.ButtonBase(c.Key(o.Label)).MinHeight(30).Padding(4, 10).Gap(8).Radius(nui.RBtn).Justify(ui.Start).
							Background(k.FieldBG).Border(1, k.FieldBorder).Disabled(!may).Label(o.Label).Tooltip(o.Description)
						if on {
							b.BorderColor(k.Accent).Background(k.AccentSoft)
						}
						b.Children(func() {
							tick := ui.Box(c).Size(14, 14).Radius(7).Shrink(0)
							if q.Multi {
								tick.Radius(4)
							}
							if on {
								tick.Background(k.Accent).Border(1.5, k.Accent).InsetShadow(0, 0, 0, 2, k.FieldBG)
							} else {
								tick.Border(1.5, k.Text3)
							}
							ui.Row(c).Grow(1).MinWidth(0).Wrap().Children(func() {
								ui.Text(c, o.Label).FontSize(nui.FSSm).TextColor(k.Text)
								if o.Description != "" {
									nui.Faint(c, " · "+o.Description)
								}
							})
						})
						if b.Clicked() {
							cur := st.ans[q.ID]
							switch {
							case !q.Multi:
								st.ans[q.ID] = []string{o.Label}
							case on:
								var next []string
								for _, x := range cur {
									if x != o.Label {
										next = append(next, x)
									}
								}
								st.ans[q.ID] = next
							default:
								st.ans[q.ID] = append(cur, o.Label)
							}
						}
					}
				})
				if (q.Free || len(q.Options) == 0) && !q.Closed {
					ph := nui.T("Your answer")
					if len(q.Options) > 0 {
						ph = nui.T("Or write your own answer")
					}
					v := st.text[q.ID]
					in := ui.TextInput(c, &v).Placeholder(ph).FontSize(nui.FSSm).Disabled(!may)
					_ = in
					st.text[q.ID] = v
				}
			})
		}
		if may {
			ui.Row(c).Gap(8).Children(func() {
				if nui.Btn(c, nui.T("Skip"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
					AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "reject_once"})
				}
				ui.Spacer(c)
				if !answerable(qs) {
					return // only Skip: nothing of it can be picked
				}
				if nui.Btn(c, nui.T("Send answers"), "", nui.BtnPrimary, nui.BtnMd).Disabled(!ready).Clicked() && ready {
					final := map[string][]string{}
					for _, q := range qs {
						v := append([]string(nil), st.ans[q.ID]...)
						if t := strings.TrimSpace(st.text[q.ID]); t != "" {
							v = append(v, t)
						}
						if len(v) > 0 {
							final[q.ID] = v
						}
					}
					AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_once", Answers: final})
				}
			})
		}
	})
}

// Diff shows a unified diff (ui.tsx Diff), its first max lines when max > 0.
func Diff(c *ui.Context, text string, max int) ui.Element {
	k := nui.Tok(c)
	rows := strings.Split(text, "\n")
	if len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	cut := 0
	if max > 0 && len(rows) > max {
		cut = len(rows) - max
		rows = rows[:max]
	}
	bg2 := k.Well
	return ui.Column(c).Radius(9).Border(1, k.BtnBorder).Clip().Background(k.FieldBG).Children(func() {
		sc := nui.ScrollX(c, nil).PaddingBottom(nui.ScrollGutter)
		sc.Children(func() {
			// At least the box's width (its last frame's), so that a
			// line's color spans it.
			ui.Column(c).MinWidth(sc.LayoutBounds().W).Children(func() {
				for i, l := range rows {
					line := l
					if line == "" {
						line = " "
					}
					t := ui.Text(c.Key(i), line).Font(nui.Mono).FontSize(11.5).LineHeight(1.5).NoWrap().Padding(0, 10).TextColor(k.Text)
					switch {
					case strings.HasPrefix(l, "+++") || strings.HasPrefix(l, "---") || strings.HasPrefix(l, "diff ") || strings.HasPrefix(l, "index "):
						t.TextColor(k.Text2).FontWeight(600).Background(bg2)
					case strings.HasPrefix(l, "@@"):
						t.TextColor(k.Text3).Background(bg2)
					case strings.HasPrefix(l, "+"):
						t.Background(k.DiffAdd)
					case strings.HasPrefix(l, "-"):
						t.Background(k.DiffDel)
					}
				}
				if cut > 0 {
					ui.Text(c, nui.T("… {0} more lines", cut)).Font(nui.Mono).FontSize(11.5).LineHeight(1.5).Padding(0, 10).TextColor(k.Text3).Background(bg2)
				}
			})
		})
	})
}

// ── Phone ───────────────────────────────────────────────────

// phoneAll: the phone shows every approval, not the first few.

// phoneFolded is how many approvals the phone shows until "Show all".
const phoneFolded = 3

// Phone is the phone board's approvals: the same queue, larger buttons,
// the first few until "Show all".
func Phone(c *ui.Context, p *nui.Page, w *client.Workspace) {
	k := nui.Tok(c)
	n := len(Waiting(p.App, w, nil))
	if n == 0 {
		return
	}
	ui.Column(c).Gap(10).Label(nui.T("Approvals")).Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			ui.Text(c, nui.T("Approvals")).FontSize(17).FontWeight(600).TextColor(k.Text)
			ui.Row(c).Height(20).MinWidth(20).Padding(0, 6).Radius(10).Background(k.Badge).Justify(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprint(n)).FontSize(nui.FSXs).FontWeight(600).TextColor(ui.RGB(255, 255, 255))
			})
		})
		// Folded, the first few cards, whole: a cut and faded one read as
		// a card half there.
		most := phoneFolded
		if pageStateOf(p.App).phoneAll {
			most = 0
		}
		Queue(c, p, w, Opts{Phone: true, Most: most})
		if n > phoneFolded {
			label := nui.T("Show all {0}", n)
			if pageStateOf(p.App).phoneAll {
				label = nui.T("Show less")
			}
			if nui.Btn(c, label, "", nui.BtnDefault, nui.BtnMd).Height(44).Clicked() {
				pageStateOf(p.App).phoneAll = !pageStateOf(p.App).phoneAll
			}
		}
	})
}
