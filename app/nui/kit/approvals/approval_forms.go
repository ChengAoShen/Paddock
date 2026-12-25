package approvals

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"maps"
	"paddock/app/client"
	"paddock/app/nui"
	"slices"
	"strings"
)

func scopeBox(p *nui.Page, ap client.Approval, st *cardState, how look) {
	k := nui.Tok()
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
	if w := ui.Untrack(p.Workspace); w != nil {
		for _, a := range w.Agents {
			if a.ID == ap.SessionID {
				sess = a.Name + " · " + a.ProgramName
			}
		}
	}
	opts = append(opts, opt{"session", "This conversation", sess})
	box().Children(func() {
		nui.Faint(nui.T("Always allow for:"))
		for _, o := range opts {
			on := func() bool { return st.scope.Get() == o.key }
			ui.Row().Style(s.Gap(8), s.Align(s.Start), s.Padding(3, 0), s.When(how.phone, s.MinHeight(nui.PhoneTap), s.Padding(6, 0))).Children(func() {
				ring := ui.Box().Style(s.Width(14), s.Height(14), s.Radius(7), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Margin(2, 0, 0, 0), s.BorderWidth(1.5), s.BorderColor(k.Text3), s.When(on, s.BorderColor(k.Accent)))
				ring.Children(func() {
					ui.Show(on, func() { ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(k.Accent)) })
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(nui.T(o.label)).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text))
					if o.key == "pattern" {
						ui.TextInput(st.pattern).Style(s.Font(nui.Mono), s.FontSize(nui.FSSm), s.Height(how.tall(26)), s.Margin(4, 0, 0, 0)).Label(nui.T("Pattern")).OnFocus(func(in bool) {
							if in {
								st.scope.Set("pattern")
							}
						})
					} else if o.detail != "" {
						nui.Faint(o.detail).Style(s.SingleLine(true))
					}
				})
			}).OnClick(func() { st.scope.Set(o.key) })
		}
		ui.Row().Style(s.Gap(6)).Children(func() {
			how.apart()
			how.small(nui.T("Cancel"), nui.BtnDefault).OnClick(func() { st.menu.Set("") })
			how.small(nui.T("Always allow"), nui.BtnPrimary).OnClick(func() {
				st.menu.Set("")
				in := client.AnswerInput{ID: ap.ID, Decision: "allow_always", Scope: st.scope.Peek()}
				if in.Scope == "pattern" {
					in.Pattern = st.pattern.Peek()
				}
				AnswerWith(p, in)
			})
		})
	})
}

func denyBox(p *nui.Page, ap client.Approval, st *cardState, how look) {
	box().Children(func() {
		send := func() {
			st.menu.Set("")
			AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "reject_once", Reason: strings.TrimSpace(st.why.Peek())})
		}
		why := ui.TextArea(st.why).Placeholder(nui.T("Why, or what to do instead")).Lines(2, 6)
		if !how.phone { // there the keyboard would cover the card before a word is wanted
			why.AutoFocus()
		}
		why.Style(s.FontSize(nui.FSSm)).OnShortcut(ui.Cmd, ui.KeyEnter, send)
		ui.Row().Style(s.Gap(6)).Children(func() {
			how.apart()
			how.small(nui.T("Cancel"), nui.BtnDefault).OnClick(func() { st.menu.Set("") })
			how.small(func() string {
				if strings.TrimSpace(st.why.Get()) != "" {
					return nui.T("Deny and tell the agent")
				}
				return nui.T("Deny")
			}, nui.BtnDanger).OnClick(send)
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
func questionCard(p *nui.Page, ap client.Approval, st *cardState, can *ui.Memo[bool], sel func() bool, how look) {
	k := nui.Tok()
	qs := ap.Questions
	off := func() bool { return !can.Get() }
	shell(p, ap, sel, how, func() {
		if how.phone {
			phoneHead(p, ap, how, nui.T("Asked you a question")) // its words are under it
		} else {
			cardHead(ap, nui.T("Question"), nui.ToneAccent, ap.Title)
		}
		for _, q := range qs {
			ui.Column().Style(s.Gap(6), s.MinWidth(0)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Wrap(true), s.GapY(4), s.Margin(0, 0, 6, 0)).Children(func() {
					if q.Header != "" {
						nui.Chip("", q.Header)
					}
					ui.Text(q.Text).Style(s.FontSize(how.text()), s.FontWeight(600), s.TextColor(k.Text))
					if q.Multi {
						nui.Faint("· " + nui.T("choose any"))
					}
				})
				ui.Column().Style(s.Gap(4)).Children(func() {
					for _, o := range q.Options {
						on := func() bool { return slices.Contains(st.ans.Get()[q.ID], o.Label) }
						round := float32(7)
						if q.Multi {
							round = 4
						}
						ui.ButtonBase().Style(s.MinHeight(how.tall(30)), s.Padding(4, 10), s.Gap(8), s.Radius(nui.RBtn), s.Justify(s.Start), s.Background(k.FieldBG), s.BorderWidth(1), s.BorderColor(k.FieldBorder),
							s.When(on, s.BorderColor(k.Accent), s.Background(k.AccentSoft))).Disabled(off).Checked(on).Label(o.Label).Tooltip(o.Description).Children(func() {
							ui.Box().Style(s.Width(14), s.Height(14), s.Radius(round), s.NoShrink(true), s.BorderWidth(1.5), s.BorderColor(k.Text3),
								s.When(on, s.Background(k.Accent), s.BorderColor(k.Accent), s.Shadow(s.BoxShadow{Spread: 2, Color: k.FieldBG, Inset: true})))
							ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Wrap(true)).Children(func() {
								ui.Text(o.Label).Style(s.FontSize(how.text()), s.TextColor(k.Text))
								if o.Description != "" {
									nui.Faint(" · " + o.Description)
								}
							})
						}).OnClick(func() { st.choose(q, o.Label) })
					}
				})
				if (q.Free || len(q.Options) == 0) && !q.Closed {
					ph := nui.T("Your answer")
					if len(q.Options) > 0 {
						ph = nui.T("Or write your own answer")
					}
					ui.TextInput(st.text[q.ID]).Placeholder(ph).Style(s.FontSize(how.text()), s.When(how.phone, s.Height(nui.PhoneTap))).Label(ph).Disabled(off)
				}
			})
		}
		buttons(can, how, func() {
			how.btn(nui.T("Skip"), nui.BtnDefault).OnClick(func() {
				AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "reject_once"})
			})
			how.apart()
			if !answerable(qs) {
				return // only Skip: nothing of it can be picked
			}
			how.btn(nui.T("Send answers"), nui.BtnPrimary).Disabled(func() bool { return !questionsReady(qs, st.ans.Get(), st.words()) }).OnClick(func() {
				final := map[string][]string{}
				for _, q := range qs {
					v := slices.Clone(st.ans.Peek()[q.ID])
					if t := strings.TrimSpace(st.text[q.ID].Peek()); t != "" {
						v = append(v, t)
					}
					if len(v) > 0 {
						final[q.ID] = v
					}
				}
				AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_once", Answers: final})
			})
		})
	})
}

// choose picks label for q, or, where several can be, takes it back.
func (st *cardState) choose(q client.Question, label string) {
	st.ans.Update(func(ans map[string][]string) map[string][]string {
		ans = maps.Clone(ans)
		cur := slices.Clone(ans[q.ID])
		switch i := slices.Index(cur, label); {
		case !q.Multi:
			cur = []string{label}
		case i >= 0:
			cur = slices.Delete(cur, i, i+1)
		default:
			cur = append(cur, label)
		}
		ans[q.ID] = cur
		return ans
	})
}

// Diff shows a unified diff (ui.tsx Diff), its first max lines when max > 0.
func Diff(text string, max int) ui.Element {
	k := nui.Tok()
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
	return ui.Column().Style(s.Radius(9), s.BorderWidth(1), s.BorderColor(k.BtnBorder), s.Overflow(s.Clip), s.Background(k.FieldBG)).Children(func() {
		sc := nui.ScrollX(nil).Style(s.Padding(0, 0, nui.ScrollGutter, 0))
		sc.Children(func() {
			// At least the box's width, so that a line's color spans it.
			ui.Column().Style(s.MinWidth(s.Percent(100)), s.NoShrink(true)).Children(func() {
				for _, l := range rows {
					line := l
					if line == "" {
						line = " "
					}
					t := ui.Text(line).Style(s.Font(nui.Mono), s.FontSize(11.5), s.LineHeight(1.5), s.NoWrap(true), s.Padding(0, 10), s.TextColor(k.Text))
					switch {
					case strings.HasPrefix(l, "+++") || strings.HasPrefix(l, "---") || strings.HasPrefix(l, "diff ") || strings.HasPrefix(l, "index "):
						t.Style(s.TextColor(k.Text2), s.FontWeight(600), s.Background(bg2))
					case strings.HasPrefix(l, "@@"):
						t.Style(s.TextColor(k.Text3), s.Background(bg2))
					case strings.HasPrefix(l, "+"):
						t.Style(s.Background(k.DiffAdd))
					case strings.HasPrefix(l, "-"):
						t.Style(s.Background(k.DiffDel))
					}
				}
				if cut > 0 {
					ui.Text(nui.T("… {0} more lines", cut)).Style(s.Font(nui.Mono), s.FontSize(11.5), s.LineHeight(1.5), s.Padding(0, 10), s.TextColor(k.Text3), s.Background(bg2))
				}
			})
		})
	})
}
