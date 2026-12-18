package approvals

import (
	"cmp"
	"context"
	"fmt"
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"paddock/app/nui"
	"strings"
)

// ── A card ──────────────────────────────────────────────────

var stdIDs = map[string]bool{"allow": true, "always": true, "reject": true, "allow_once": true, "allow_always": true, "reject_once": true, "reject_always": true}

var stdKinds = map[string]bool{"allow_once": true, "allow_always": true, "reject_once": true, "reject_always": true}

// Item is one card on its own, e.g. inline in a conversation.
func Item(c *ui.Context, p *nui.Page, w *client.Workspace, ap client.Approval) {
	var a *client.Agent
	for i := range w.Agents {
		if w.Agents[i].ID == ap.SessionID {
			a = &w.Agents[i]
		}
	}
	if forgetLeft(p.App, w); Leaving(p.App, ap.ID) {
		// Answered here: it says so until the Hub has it, rather than a
		// card that seems to ignore the press.
		nui.Faint(c.Key(ap.ID), nui.T("Answering…"))
		return
	}
	card(c.Key(ap.ID), p, w, ap, a, nui.Can(w, "approve"), false, false)
}

// shell is a card's material (.apcard.frost and its kinds).
func shell(a *nui.App, c *ui.Context, ap client.Approval, sel, phone bool) ui.Element {
	k := nui.Tok(c)
	pad := float32(12)
	if phone {
		pad = 14
	}
	e := nui.Frost(c, ui.Column(c).Radius(nui.RCard).Padding(pad).Gap(8).MinWidth(0))
	switch {
	case ap.Kind == "mode" || ap.Kind == "continue":
		e.BorderColor(k.Gold.Alpha(.7)).Background(k.Gold.Alpha(.10).Mix(k.FrostBG, .5))
	case ap.Kind == "question":
		e.BorderColor(k.AccentLine)
	case ap.Danger:
		e.BorderColor(k.Red.Alpha(.45))
	}
	if sel {
		e.Shadow(0, 0, 0, 2, k.Accent)
	}
	if e.Clicked() {
		pageStateOf(a).queueSel = ap.ID
	}
	return e
}

func card(c *ui.Context, p *nui.Page, w *client.Workspace, ap client.Approval, a *client.Agent, may, sel, phone bool) {
	k := nui.Tok(c)
	st := stateOf(p.App, ap)
	switch ap.Kind {
	case "question":
		questionCard(c, p, ap, st, may, sel, phone)
		return
	case "workflow_limit":
		limitCard(c, p, ap, sel, phone)
		return
	case "confirm":
		// A proposal (a rule, a plan, work: client.Proposal): only the
		// person confirms it; the Hub applies it.
		shell(p.App, c, ap, sel, phone).Children(func() {
			ui.Row(c).Gap(6).Children(func() {
				nui.Pill(c, nui.T("Needs your OK"), nui.ToneWarn)
				ui.Text(c, ap.Title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).MinWidth(0).Tooltip(ap.Title)
				nui.Faint(c, nui.Ago(ap.Created))
			})
			if ap.Reason != "" {
				reason(c, ap.Reason)
			}
			stale := ap.Proposal != nil && ap.Proposal.Stale()
			if ap.Proposal != nil && ap.Proposal.Err() != "" {
				nui.ErrorText(c, ap.Proposal.Err())
			}
			if may {
				ui.Row(c).Gap(8).Children(func() {
					if nui.Btn(c, nui.T("Dismiss"), "", nui.BtnDefault, btnSize(phone)).Clicked() {
						AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "dismiss"})
					}
					ui.Spacer(c)
					if nui.Btn(c, nui.T("Confirm"), "", nui.BtnPrimary, btnSize(phone)).Disabled(stale).Clicked() {
						AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "confirm"})
					}
				})
			}
		})
		return
	case "continue":
		shell(p.App, c, ap, sel, phone).Children(func() {
			ui.Row(c).Gap(6).Children(func() {
				nui.Pill(c, nui.T("Paused"), nui.ToneWarn)
				title := ap.Title
				if title == "" {
					title = nui.T("Continue?")
				}
				ui.Text(c, title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
				nui.Faint(c, nui.Ago(ap.Created))
			})
			if ap.Reason != "" {
				reason(c, ap.Reason)
			}
			if may {
				opts := ap.Options
				if len(opts) == 0 {
					opts = []client.ApprovalOption{{ID: "allow", Name: nui.T("Continue"), Kind: "allow_once"}, {ID: "reject", Name: nui.T("Stop"), Kind: "reject_once"}}
				}
				ui.Row(c).Gap(8).Children(func() {
					for _, o := range opts {
						if strings.HasPrefix(o.Kind, "reject") {
							if nui.Btn(c.Key(o.ID), o.Name, "", nui.BtnDefault, nui.BtnMd).Clicked() {
								AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: o.ID})
							}
						}
					}
					ui.Spacer(c)
					for _, o := range opts {
						if !strings.HasPrefix(o.Kind, "reject") {
							kind := nui.BtnDefault
							if strings.HasPrefix(o.Kind, "allow") {
								kind = nui.BtnPrimary
							}
							if nui.Btn(c.Key(o.ID), o.Name, "", kind, nui.BtnMd).Clicked() {
								AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: o.ID})
							}
						}
					}
				})
			}
		})
		return
	case "mode":
		shell(p.App, c, ap, sel, phone).Children(func() {
			ui.Row(c).Gap(6).Children(func() {
				// The line says the mode: no chip of it beside (免审批 by
				// 申请 免审批 30 分钟 said it twice).
				ui.Text(c, modeAsk(ap)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).
					Tooltip(nui.T("Dangerous operations still ask. Ends when time is up or you revoke it."))
				ui.Spacer(c)
				nui.Faint(c, nui.Ago(ap.Created))
			})
			if ap.Reason != "" {
				reason(c, ap.Reason)
			}
			suggestion(c, p, ap, may)
			if may {
				ui.Row(c).Gap(8).Children(func() {
					if nui.Btn(c, nui.T("Deny"), "", nui.BtnDefault, btnSize(phone)).Clicked() {
						st.menu = toggle(st.menu, "deny")
					}
					ui.Spacer(c)
					label := nui.T("Allow")
					if ap.Minutes > 0 {
						label = nui.T("Allow for {0} min", ap.Minutes)
					}
					if nui.Btn(c, label, "", nui.BtnPrimary, btnSize(phone)).Clicked() {
						AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_once"})
					}
				})
			}
			if st.menu == "deny" {
				denyBox(c, p, ap, st)
			}
		})
		return
	}
	// The agent's own choices, beyond what the buttons already answer: an
	// option is covered when its id is a standard one or it is the only one
	// of a standard kind.
	perKind := map[string]int{}
	for _, o := range ap.Options {
		perKind[o.Kind]++
	}
	var own []client.ApprovalOption
	for _, o := range ap.Options {
		if !stdIDs[o.ID] && !(stdKinds[o.Kind] && perKind[o.Kind] == 1) {
			own = append(own, o)
		}
	}
	verb := nui.T("asks")
	switch {
	case ap.Command != "" && ap.ReadOnly:
		verb = nui.T("wants to read")
	case ap.Command != "":
		verb = nui.T("wants to run")
	case ap.Diff != "" || len(ap.Files) > 0:
		verb = nui.T("wants to edit")
	}
	long := len(ap.Command) > 90 || strings.Contains(ap.Command, "\n")
	shell(p.App, c, ap, sel, phone).Children(func() {
		ui.Row(c).Gap(6).MinWidth(0).Children(func() {
			ui.Row(c).Gap(0).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, verb).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(0)
				// what it is, in the words the conversation's card uses: its
				// title; the tool's own name only when it gives none
				if title := cmp.Or(ap.Title, ap.Tool); ap.Command == "" && title != "" {
					ui.Text(c, "·").FontSize(nui.FSSm).TextColor(k.Text3).Padding(0, 5).Shrink(0)
					ui.Text(c, title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).Tooltip(title)
				}
			})
			if ap.Danger {
				nui.Pill(c, nui.T("Dangerous"), nui.ToneError).Tooltip(nui.T("Dangerous operations always ask"))
			}
			if ap.ReadOnly {
				nui.Pill(c, nui.T("Read-only"), nui.ToneGray)
			}
			nui.Faint(c, nui.Ago(ap.Created)).SingleLine()
		})
		if ap.Command != "" {
			cmd := ui.Text(c, ap.Command).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).Padding(6, 8).Radius(nui.RTab).Background(k.Well).Selectable()
			if long && !st.open {
				cmd.MaxLines(2)
			}
			if long && cmd.Clicked() {
				st.open = !st.open
			}
		}
		if ap.Diff != "" {
			ui.Column(c).Gap(4).AlignItems(ui.Start).Children(func() {
				max := 6
				if st.open {
					max = 0
				}
				Diff(c, ap.Diff, max).AlignSelf(ui.Stretch)
				label := nui.T("Show the whole diff")
				if st.open {
					label = nui.T("Show less")
				}
				if link(c, label).Clicked() {
					st.open = !st.open
				}
			})
		}
		if len(ap.Files) > 0 && ap.Diff == "" {
			var names []string
			for _, f := range ap.Files {
				names = append(names, f.Path)
			}
			ui.Text(c, strings.Join(names, ", ")).FontSize(nui.FSSm).TextColor(k.Text3)
		}
		if ap.Dir != "" {
			// where; what (the tool's raw name: Edit, Bash) the line above says
			nui.Faint(c, ap.Dir).SingleLine()
		}
		suggestion(c, p, ap, may) // the secretary's advice (suggestion.go)
		if may {
			ui.Row(c).Gap(8).Children(func() {
				deny := nui.Btn(c, nui.T("Deny"), "", nui.BtnDefault, btnSize(phone)).
					Tooltip(nui.T("Deny") + " (⌫) · " + nui.T("Why, or what to do instead"))
				if st.menu == "deny" {
					deny.BorderColor(k.AccentLine)
				}
				if deny.Clicked() {
					st.menu = toggle(st.menu, "deny")
				}
				ui.Spacer(c)
				splitAllow(c, p, ap, st, phone)
			})
		}
		if may && len(own) > 0 {
			ui.Row(c).Gap(6).Wrap().GapY(6).Children(func() {
				nui.Faint(c, nui.T("The agent offers:"))
				for _, o := range own {
					// the program's own words, in the app's language when known
					if nui.Btn(c.Key(o.ID), nui.T(o.Name), "", nui.BtnDefault, nui.BtnXs).Clicked() {
						AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: o.ID})
					}
				}
			})
		}
		if st.menu == "always" {
			scopeBox(c, p, ap, a, st)
		}
		if st.menu == "deny" {
			denyBox(c, p, ap, st)
		}
	})
}

func btnSize(phone bool) nui.BtnSize {
	return nui.BtnMd
}

func toggle(cur, v string) string {
	if cur == v {
		return ""
	}
	return v
}

// splitAllow is "Allow once" with its caret for "Always allow" (.split).
func splitAllow(c *ui.Context, p *nui.Page, ap client.Approval, st *cardState, phone bool) {
	k := nui.Tok(c)
	h := float32(32)
	if phone {
		h = 38
	}
	ui.Row(c).Gap(0).Shrink(0).Children(func() {
		once := nui.Btn(c, nui.T("Allow once"), "", nui.BtnPrimary, nui.BtnMd).Height(h).Tooltip("⏎").Padding(0, 14)
		if !ap.Danger {
			once.Radius(nui.RBtn, 0, 0, nui.RBtn)
		}
		if once.Clicked() {
			AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_once"})
		}
		if ap.Danger {
			return
		}
		caret := ui.ButtonBase(c).Size(30, h).Radius(0, nui.RBtn, nui.RBtn, 0).Background(k.Accent).TextColor(k.AccentFG).Center().
			BorderWidth(0, 0, 0, 1).BorderColor(k.AccentFG.Alpha(.3)).Label(nui.T("Always allow")).Tooltip(nui.T("Always allow") + " (⌘⏎)")
		if caret.Hovered() || st.menu == "always" {
			caret.Opacity(.92)
		}
		caret.Children(func() { nui.Icon(c, "chevron.down", 12) })
		if caret.Clicked() {
			st.menu = toggle(st.menu, "always")
		}
	})
}

func reason(c *ui.Context, s string) {
	k := nui.Tok(c)
	ui.Text(c, s).FontSize(nui.FSSm).TextColor(k.Text2).LineHeight(1.45).Padding(6, 10).Background(k.Well).
		BorderWidth(0, 0, 0, 3).BorderColor(k.Gold).Radius(0, nui.RTab, nui.RTab, 0)
}

func link(c *ui.Context, label string) ui.Element {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Label(label)
	b.Children(func() {
		t := ui.Text(c, label).FontSize(nui.FSXs).TextColor(k.AccentInk)
		if b.Hovered() {
			t.Underline()
		}
	})
	return b
}

// box is the inset of a card's menu (.scopebox).
func box(c *ui.Context) ui.Element {
	k := nui.Tok(c)
	return ui.Column(c).Gap(6).Padding(10).Radius(nui.RTile).Background(k.FieldBG).Border(1, k.FieldBorder)
}

// limitCard: a workflow run reached its limit; continue or stop
// (workflows.tsx LimitCard).
func limitCard(c *ui.Context, p *nui.Page, ap client.Approval, sel, phone bool) {
	k := nui.Tok(c)
	li := ap.Limit
	unit := func(v float64) string {
		if li == nil {
			return ""
		}
		switch li.Limit {
		case "cost":
			return fmt.Sprintf("$%.2f", v)
		case "duration":
			return fmt.Sprint(int(v/60+.5)) + nui.T(" min")
		}
		return fmt.Sprint(int(v + .5))
	}
	pct := float32(100)
	if li != nil && li.Max > 0 {
		pct = float32(min(100, li.Used/li.Max*100))
	}
	e := nui.Card(c).Padding(12).Gap(8)
	if sel {
		e.Shadow(0, 0, 0, 2, k.Accent)
	}
	e.Children(func() {
		ui.Row(c).Gap(7).Children(func() {
			icon := "loop"
			if li != nil && li.Kind == "watch" {
				icon = "watch"
			}
			nui.Icon(c, icon, 14).TextColor(k.Text2)
			title := ap.Title
			if title == "" && li != nil {
				title = li.Message
			}
			ui.Text(c, title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).Grow(1).MinWidth(0)
		})
		if li != nil {
			ui.Row(c).Gap(8).Children(func() {
				name := li.RunName
				if name == "" {
					name = ap.Agent
				}
				nui.Faint(c, name).SingleLine().Grow(1).MinWidth(0)
				ui.Text(c, unit(li.Used)+" / "+unit(li.Max)).FontSize(nui.FSXs).TextColor(k.Text).SingleLine()
			})
			ui.Box(c).Height(4).Radius(2).Background(k.Track).Clip().Children(func() {
				ui.Box(c).HeightPercent(100).WidthPercent(pct).Background(k.Orange).Radius(2)
			})
		}
		ui.Row(c).Gap(6).Children(func() {
			ui.Spacer(c)
			if nui.Btn(c, nui.T("Stop"), "stop", nui.BtnDefault, nui.BtnSm).Clicked() {
				run(p, []string{ap.ID}, func(ctx context.Context, s client.Source) error { return s.Answer(ctx, ap.ID, "stop") })
			}
			if nui.Btn(c, nui.T("Continue"), "play", nui.BtnPrimary, nui.BtnSm).Clicked() {
				run(p, []string{ap.ID}, func(ctx context.Context, s client.Source) error { return s.Answer(ctx, ap.ID, "continue") })
			}
		})
	})
}

// modeLabel is a mode as its chip shows it: capitalised, as the app's
// text names modes (the id stays lower case); in Chinese, the mode's name.
func modeLabel(mode string) string {
	s := nui.AgentChoice(mode, "")
	if nui.Lang() == "zh" || s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// modeAsk is a mode request in a line: for how many minutes, or, asked
// with no time (Minutes 0), until the task ends, as agentd grants it.
func modeAsk(ap client.Approval) string {
	if ap.Minutes > 0 {
		return nui.T("Asks for {0} for {1} min", modeLabel(ap.Mode), ap.Minutes)
	}
	return nui.T("Asks for {0} until the task ends", modeLabel(ap.Mode))
}
