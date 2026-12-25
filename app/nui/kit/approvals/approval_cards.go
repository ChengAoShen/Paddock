package approvals

import (
	"cmp"
	"context"
	"fmt"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"paddock/app/nui"
	"slices"
	"strings"
)

// ── A card ──────────────────────────────────────────────────

var stdIDs = map[string]bool{"allow": true, "always": true, "reject": true, "allow_once": true, "allow_always": true, "reject_once": true, "reject_always": true}

var stdKinds = map[string]bool{"allow_once": true, "allow_always": true, "reject_once": true, "reject_always": true}

// Item is one card on its own, e.g. inline in a conversation. It shows ap
// as it is: rows of cards are keyed by their id (ui.For).
func Item(p *nui.Page, ap client.Approval) {
	can := may(p)
	ui.Show(func() bool { return Leaving(p.App, ap.ID) }, func() {
		// Answered here: it says so until the Hub has it, rather than a
		// card that seems to ignore the press.
		nui.Faint(nui.T("Answering…"))
	}, func() { card(p, ap, can, func() bool { return false }, look{alone: true, phone: p.Phone}) })
}

// modeBG is the ground of a mode request's card.
var modeBG = nui.Tok().Gold.Alpha(.10).Mix(nui.Tok().FrostBG, .5)

// shell is a card's material (.apcard.frost and its kinds).
func shell(p *nui.Page, ap client.Approval, sel func() bool, how look, body func()) {
	if how.bare {
		ui.Column().Style(style.Gap(10), style.MinWidth(0)).Children(body)
		return
	}
	k := nui.Tok()
	pad := float32(12)
	if how.phone {
		pad = 14
	}
	e := nui.Frost(ui.Column().Style(style.Radius(nui.RCard), style.Padding(pad), style.Gap(8), style.MinWidth(0)))
	switch {
	case ap.Kind == "mode" || ap.Kind == "continue":
		e.Style(style.BorderColor(k.Gold.Alpha(.7)), style.Background(modeBG))
	case ap.Kind == "question":
		e.Style(style.BorderColor(k.AccentLine))
	case ap.Danger:
		e.Style(style.BorderColor(k.Red.Alpha(.45)))
	}
	selected(e, sel).OnClick(func() { pageStateOf(p.App).sel.Set(ap.ID) }).Children(func() {
		if how.alone && !how.phone { // a phone's head says it (phone.go)
			who(p, ap)
		}
		body()
	})
}

// selected rings the card the keys act on.
func selected(e ui.Element, sel func() bool) ui.Element {
	return e.Style(style.When(sel, style.Shadow(style.BoxShadow{Spread: 2, Color: nui.Tok().Accent})))
}

// cardHead is a card's first line: a word on its kind, its title, when.
func cardHead(ap client.Approval, pill string, tone nui.Tone, title string) {
	ui.Row().Style(style.Gap(6)).Children(func() {
		nui.Pill(pill, tone)
		ui.Text(title).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(nui.Tok().Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(title)
		nui.Faint(nui.Ago(ap.Created))
	})
}

// look is where a card is: on a phone; alone, not in the queue, whose
// groups are headed by who asks for what task.
type look struct {
	phone, alone bool
	bare         bool // on a sheet of its own, which is its card
}

// who is the first line of a card alone: who asks, and for which task
// (B11: a card on the report page did not say whose it was).
func who(p *nui.Page, ap client.Approval) {
	k := nui.Tok()
	task := nui.Pick(p, func(w *client.Workspace) string {
		i := slices.IndexFunc(w.Tasks, func(t client.Task) bool { return t.ID == ap.TaskID })
		if i < 0 || ap.TaskID == "" {
			return ""
		}
		return w.Tasks[i].Title
	})
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		nui.Mark(ap.Icon, ap.Agent, 18)
		ui.Text(cmp.Or(ap.Agent, nui.T("Agent"))).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(k.Text), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(200))
		nui.ShownLine(task.Get, task.Get, style.FontSize(nui.FSSm), style.TextColor(k.Text2), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	})
}

func card(p *nui.Page, ap client.Approval, can *ui.Memo[bool], sel func() bool, how look) {
	k := nui.Tok()
	answer := func(decision string) func() {
		return func() { AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: decision}) }
	}
	st := stateOf(p.App, ap)
	switch ap.Kind {
	case "question":
		questionCard(p, ap, st, can, sel, how)
		return
	case "workflow_limit":
		limitCard(p, ap, can, sel, how)
		return
	case "confirm":
		// A proposal (a rule, a plan, work: client.Proposal): only the
		// person confirms it; the Hub applies it.
		shell(p, ap, sel, how, func() {
			if how.phone {
				phoneHead(p, ap, how, ap.Title)
			} else {
				cardHead(ap, nui.T("Needs your OK"), nui.ToneWarn, ap.Title)
			}
			reason(ap.Reason)
			stale := ap.Proposal != nil && ap.Proposal.Stale()
			if ap.Proposal != nil && ap.Proposal.Err() != "" {
				nui.ErrorText(ap.Proposal.Err())
			}
			buttons(can, how, func() {
				how.btn(nui.T("Dismiss"), nui.BtnDefault).OnClick(answer("dismiss"))
				how.apart()
				how.btn(nui.T("Confirm"), nui.BtnPrimary).Disabled(stale).OnClick(answer("confirm"))
			})
		})
		return
	case "continue":
		shell(p, ap, sel, how, func() {
			if title := cmp.Or(ap.Title, nui.T("Continue?")); how.phone {
				phoneHead(p, ap, how, title)
			} else {
				cardHead(ap, nui.T("Paused"), nui.ToneWarn, title)
			}
			reason(ap.Reason)
			opts := ap.Options
			if len(opts) == 0 {
				opts = []client.ApprovalOption{{ID: "allow", Name: nui.T("Continue"), Kind: "allow_once"}, {ID: "reject", Name: nui.T("Stop"), Kind: "reject_once"}}
			}
			buttons(can, how, func() {
				show := func(rejects bool) {
					for _, o := range opts {
						if strings.HasPrefix(o.Kind, "reject") != rejects {
							continue
						}
						kind := nui.BtnDefault
						if strings.HasPrefix(o.Kind, "allow") {
							kind = nui.BtnPrimary
						}
						how.btn(o.Name, kind).OnClick(answer(o.ID))
					}
				}
				show(true)
				how.apart()
				show(false)
			})
		})
		return
	case "mode":
		shell(p, ap, sel, how, func() {
			if how.phone {
				phoneHead(p, ap, how, modeAsk(ap))
			} else {
				modeHead(ap)
			}
			reason(ap.Reason)
			suggestion(p, ap, can, how)
			answers := func() {
				how.btn(nui.T("Deny"), nui.BtnDefault).OnClick(func() { st.flip("deny") })
				how.apart()
				label := nui.T("Allow")
				if ap.Minutes > 0 {
					label = nui.T("Allow for {0} min", ap.Minutes)
				}
				how.btn(label, nui.BtnPrimary).OnClick(answer("allow_once"))
			}
			ui.Show(func() bool { return !how.phone || st.menu.Get() == "" }, func() { buttons(can, how, answers) }) // phoneAsk says why
			cardMenu(st, "deny", func() { denyBox(p, ap, st, how) })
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
	if how.phone {
		shell(p, ap, sel, how, func() { phoneAsk(p, ap, st, can, how, verb, own) })
		return
	}
	long := len(ap.Command) > 90 || strings.Contains(ap.Command, "\n")
	shell(p, ap, sel, how, func() {
		ui.Row().Style(style.Gap(6), style.MinWidth(0)).Children(func() {
			ui.Row().Style(style.Gap(0), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Text(verb).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text), style.SingleLine(true), style.NoShrink(true))
				// what it is, in the words the conversation's card uses: its
				// title; the tool's own name only when it gives none
				if title := cmp.Or(ap.Title, ap.Tool); ap.Command == "" && title != "" {
					ui.Text("·").Style(style.FontSize(nui.FSSm), style.TextColor(k.Text3), style.Padding(0, 5), style.NoShrink(true))
					ui.Text(title).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(k.Text), style.SingleLine(true), style.Shrink(1)).Tooltip(title)
				}
			})
			if ap.Danger {
				nui.Pill(nui.T("Dangerous"), nui.ToneError).Tooltip(nui.T("Dangerous operations always ask"))
			}
			if ap.ReadOnly {
				nui.Pill(nui.T("Read-only"), nui.ToneGray)
			}
			nui.Faint(nui.Ago(ap.Created)).Style(style.SingleLine(true))
		})
		if ap.Command != "" {
			cmd := ui.Text(ap.Command).Style(style.Font(nui.Mono), style.FontSize(nui.FSSm), style.TextColor(k.Text), style.Padding(6, 8), style.Radius(nui.RTab), style.Background(k.Well)).Selectable()
			if long {
				cmd.Style(style.When(func() bool { return !st.open.Get() }, style.MaxLines(2))).OnClick(func() { st.open.Set(!st.open.Peek()) })
			}
		}
		if ap.Diff != "" {
			ui.Column().Style(style.Gap(4), style.Align(style.Start)).Children(func() {
				ui.Show(st.open, func() { Diff(ap.Diff, 0).Style(style.AlignSelf(style.Stretch)) }, func() { Diff(ap.Diff, 6).Style(style.AlignSelf(style.Stretch)) })
				label := func() string {
					if st.open.Get() {
						return nui.T("Show less")
					}
					return nui.T("Show the whole diff")
				}
				ui.ButtonBase().Group().Label(label).Children(func() {
					nui.Faint(label).Style(style.TextColor(k.AccentInk), style.GroupHover(style.Underline(true)))
				}).OnClick(func() { st.open.Set(!st.open.Peek()) })
			})
		}
		if len(ap.Files) > 0 && ap.Diff == "" {
			var names []string
			for _, f := range ap.Files {
				names = append(names, f.Path)
			}
			ui.Text(strings.Join(names, ", ")).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text3))
		}
		if ap.Dir != "" {
			// where; what (the tool's raw name: Edit, Bash) the line above says
			nui.Faint(ap.Dir).Style(style.SingleLine(true))
		}
		suggestion(p, ap, can, how) // the secretary's advice (suggestion.go)
		buttons(can, how, func() {
			nui.Btn(nui.T("Deny"), "", nui.BtnDefault, nui.BtnMd).
				Tooltip(nui.T("Deny") + " (⌫) · " + nui.T("Why, or what to do instead")).
				Style(style.When(func() bool { return st.menu.Get() == "deny" }, style.BorderColor(k.AccentLine))).OnClick(func() { st.flip("deny") })
			ui.Spacer()
			splitAllow(p, ap, st)
		})
		if len(own) > 0 {
			ui.Show(can, func() {
				ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
					nui.Faint(nui.T("The agent offers:"))
					for _, o := range own {
						// the program's own words, in the app's language when known
						nui.Btn(nui.T(o.Name), "", nui.BtnDefault, nui.BtnXs).OnClick(answer(o.ID))
					}
				})
			})
		}
		cardMenu(st, "always", func() { scopeBox(p, ap, st, how) })
		cardMenu(st, "deny", func() { denyBox(p, ap, st, how) })
	})
}

// buttons is a card's row of answers, for a device that may give them.
func buttons(can *ui.Memo[bool], how look, row func()) {
	gap := float32(8)
	if how.phone {
		gap = 10
	}
	ui.Show(can, func() { ui.Row().Style(style.Gap(gap)).Children(row) })
}

// cardMenu is what a card opens under its buttons.
func cardMenu(st *cardState, name string, view func()) {
	ui.Show(func() bool { return st.menu.Get() == name }, view)
}

// splitAllow is "Allow once" with its caret for "Always allow" (.split).
func splitAllow(p *nui.Page, ap client.Approval, st *cardState) {
	const h = 32
	k := nui.Tok()
	ui.Row().Style(style.NoShrink(true)).Children(func() {
		once := nui.Btn(nui.T("Allow once"), "", nui.BtnPrimary, nui.BtnMd).Style(style.Height(h), style.Padding(0, 14)).Tooltip(nui.KeysText("⏎")).
			OnClick(func() { AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_once"}) })
		if ap.Danger {
			return
		}
		once.Style(style.Radius(nui.RBtn, 0, 0, nui.RBtn))
		ui.ButtonBase().Style(style.Width(30), style.Height(h), style.Background(k.Accent), style.TextColor(k.AccentFG), style.Align(style.Center), style.Justify(style.Center), style.BorderColor(k.AccentFG.Alpha(.3)), style.BorderWidth(0, 0, 0, 1), style.Radius(0, nui.RBtn, nui.RBtn, 0),
			style.Hover(style.Opacity(.92)), style.When(func() bool { return st.menu.Get() == "always" }, style.Opacity(.92))).
			Label(nui.T("Always allow")).Tooltip(nui.T("Always allow") + nui.KeysText(" (⌘⏎)")).
			Children(func() { nui.Icon("chevron.down", 12) }).OnClick(func() { st.flip("always") })
	})
}

// reason is why an agent asks, "" for nothing.
func reason(s string) {
	if s == "" {
		return
	}
	k := nui.Tok()
	ui.Text(s).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text2), style.LineHeight(1.45), style.Padding(6, 10), style.Background(k.Well), style.BorderColor(k.Gold), style.BorderWidth(0, 0, 0, 3), style.Radius(0, nui.RTab, nui.RTab, 0))
}

// box is the inset of a card's menu (.scopebox).
func box() ui.Element {
	k := nui.Tok()
	return ui.Column().Style(style.Gap(6), style.Padding(10), style.Radius(nui.RTile), style.Background(k.FieldBG), style.BorderWidth(1), style.BorderColor(k.FieldBorder))
}

// limitCard: a workflow run reached its limit; continue or stop
// (workflows.tsx LimitCard).
func limitCard(p *nui.Page, ap client.Approval, can *ui.Memo[bool], sel func() bool, how look) {
	k := nui.Tok()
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
	title := ap.Title
	if title == "" && li != nil {
		title = li.Message
	}
	answer := func(decision string) func() {
		return func() {
			run(p, []string{ap.ID}, func(ctx context.Context, s client.Source) error { return s.Answer(ctx, ap.ID, decision) })
		}
	}
	used := func() {
		if li == nil {
			return
		}
		ui.Row().Style(style.Gap(8)).Children(func() {
			name := li.RunName
			if name == "" {
				name = ap.Agent
			}
			nui.Faint(name).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			ui.Text(unit(li.Used)+" / "+unit(li.Max)).Style(style.FontSize(nui.FSXs), style.TextColor(k.Text), style.SingleLine(true))
		})
		nui.FillBar(pct/100, k.Orange, 4)
	}
	if how.phone {
		shell(p, ap, sel, how, func() {
			phoneHead(p, ap, how, title)
			used()
			buttons(can, how, func() {
				how.btn(nui.T("Stop"), nui.BtnDefault).OnClick(answer("stop"))
				how.btn(nui.T("Continue"), nui.BtnPrimary).OnClick(answer("continue"))
			})
		})
		return
	}
	selected(nui.Card().Style(style.Padding(12), style.Gap(8)), sel).Children(func() {
		ui.Row().Style(style.Gap(7)).Children(func() {
			icon := "loop"
			if li != nil && li.Kind == "watch" {
				icon = "watch"
			}
			nui.Icon(icon, 14).Style(style.TextColor(k.Text2))
			ui.Text(title).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
		})
		used()
		ui.Row().Style(style.Gap(6)).Children(func() {
			ui.Spacer()
			nui.Btn(nui.T("Stop"), "stop", nui.BtnDefault, nui.BtnSm).OnClick(answer("stop"))
			nui.Btn(nui.T("Continue"), "play", nui.BtnPrimary, nui.BtnSm).OnClick(answer("continue"))
		})
	})
}

// modeHead is a mode request's head: the line says the mode, with no chip of
// it beside (免审批 by 申请 免审批 30 分钟 said it twice).
func modeHead(ap client.Approval) {
	ui.Row().Style(style.Gap(6)).Children(func() {
		ui.Text(modeAsk(ap)).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(nui.Tok().Text), style.SingleLine(true), style.Shrink(1)).
			Tooltip(nui.T("Dangerous operations still ask. Ends when time is up or you revoke it."))
		ui.Spacer()
		nui.Faint(nui.Ago(ap.Created))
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
