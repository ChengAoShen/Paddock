package approvals

import (
	"cmp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// An approval's card on a phone: the same answers and the same rules as on
// a computer, said once each in a phone's sizes, its buttons a finger high.

// btn is a card's button: a phone's shares the row with the other.
func (how look) btn(label string, kind nui.BtnKind) ui.Element {
	if how.phone {
		return kit.PhoneBtn(label, kind)
	}
	return nui.Btn(label, "", kind, nui.BtnMd)
}

// small is a button of what a card opens in itself.
func (how look) small[V ui.StringValue](label V, kind nui.BtnKind) ui.Element {
	if how.phone {
		return kit.PhoneBtn(label, kind)
	}
	return nui.Btn(label, "", kind, nui.BtnSm)
}

// tall is a control's height: h, a finger's on a phone.
func (how look) tall(h float32) float32 {
	if how.phone {
		return nui.PhoneTap
	}
	return h
}

// text is the size of a card's words.
func (how look) text() float32 {
	if how.phone {
		return kit.PhoneTitle
	}
	return nui.FSSm
}

// apart puts a computer's two buttons at the row's ends.
func (how look) apart() {
	if !how.phone {
		ui.Spacer()
	}
}

// asker is who an item is from, as a phone says it: the logo, and "Backend
// · Passkey sign-in"; the Secretary Bot's own proposals are its.
type asker struct {
	icon, program, line string
	secretary           bool
}

func askerOf(w *client.Workspace, session, task, name string) asker {
	if session == "" && task == "" {
		return asker{secretary: true, line: nui.T("Secretary Bot")}
	}
	x := asker{line: cmp.Or(name, nui.T("Agent"))}
	if i := slices.IndexFunc(w.Agents, func(a client.Agent) bool { return a.ID == session }); i >= 0 {
		a := w.Agents[i]
		x.icon, x.program, x.line = a.Icon, a.ProgramName, nui.RoleName(a)
		task = cmp.Or(task, a.TaskID)
	}
	if i := slices.IndexFunc(w.Tasks, func(t client.Task) bool { return t.ID == task }); i >= 0 && w.Tasks[i].Title != "" {
		x.line += " · " + w.Tasks[i].Title
	}
	return x
}

func (x asker) mark() { x.markOf(28) }

func (x asker) markOf(size float32) {
	if x.secretary {
		nui.SecretaryAvatar(size)
	} else {
		nui.Mark(x.icon, cmp.Or(x.program, x.line), size)
	}
}

// Here is an approval's card on a phone in the conversation of the agent
// that asks, in a frame of the page's.
func Here(p *nui.Page, ap client.Approval) {
	card(p, ap, may(p), func() bool { return false }, look{phone: true, bare: true})
}

// phoneHead is a card's head on a phone: what is asked, whole, a dangerous
// or read-only one marked, and by whom, unless the page says it.
func phoneHead(p *nui.Page, ap client.Approval, how look, title string) {
	body := func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			ui.Text(title).Style(s.FontSize(kit.PhoneTitle), s.FontWeight(600), s.TextColor(nui.Tok().Text), s.Shrink(1), s.MinWidth(0))
			if ap.Danger {
				nui.Pill(nui.T("Dangerous"), nui.ToneError).Style(s.NoShrink(true))
			}
			if ap.ReadOnly {
				nui.Pill(nui.T("Read-only"), nui.ToneGray).Style(s.NoShrink(true))
			}
		})
	}
	if !how.alone {
		body()
		return
	}
	who := nui.Pick(p, func(w *client.Workspace) asker { return askerOf(w, ap.SessionID, ap.TaskID, ap.Agent) })
	ui.Row().Style(s.Gap(12), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		ui.DynamicOn(who.Get, asker.mark)
		kit.PhoneTwo(func() {
			body()
			kit.PhoneLine(func() string { return who.Get().line })
		})
	})
}

// phoneAsk is a plain request: what it would run or change, the Secretary
// Bot's advice, Deny and Allow once, then the whole change and the rules.
func phoneAsk(p *nui.Page, ap client.Approval, st *cardState, can *ui.Memo[bool], how look, verb string, own []client.ApprovalOption) {
	k := nui.Tok()
	title := cmp.Or(ap.Title, ap.Tool, verb)
	if ap.Command != "" && title == ap.Command {
		title = verb // the command is under it
	}
	phoneHead(p, ap, how, title)
	more := false // there is more of it than shows
	if ap.Command != "" {
		more = len(ap.Command) > 240 || strings.Count(ap.Command, "\n") > 5
		kit.Well(ui.Column().Style(s.Padding(9, 11)), 10).Children(func() {
			ui.Text(ap.Command).Style(s.Font(nui.Mono), s.FontSize(kit.PhoneSub), s.TextColor(k.Text), s.LineHeight(1.4), s.When(func() bool { return !st.open.Get() }, s.MaxLines(6))).Selectable()
		})
	}
	if ap.Diff != "" {
		n := phoneDiff(ap.Diff, st.open.Get)
		more = more || n > phoneDiffLines
	} else if len(ap.Files) > 0 {
		var names []string
		for _, f := range ap.Files {
			names = append(names, f.Path)
		}
		ui.Text(strings.Join(names, ", ")).Style(s.FontSize(kit.PhoneSub), s.TextColor(k.Text2))
	}
	if ap.Dir != "" {
		kit.PhoneText(ap.Dir, 12, k.Text3)
	}
	suggestion(p, ap, can, how)
	// What Deny and Always allow open takes the buttons' place: a second tap
	// meets its Cancel, not an answer.
	ui.Show(func() bool { return st.menu.Get() == "" }, func() { phoneAnswers(p, ap, st, can, how, more, own) })
	cardMenu(st, "always", func() { scopeBox(p, ap, st, how) })
	cardMenu(st, "deny", func() { denyBox(p, ap, st, how) })
}

// phoneAnswers are a plain request's buttons; more: there is more of it than
// shows; own are the program's own choices.
func phoneAnswers(p *nui.Page, ap client.Approval, st *cardState, can *ui.Memo[bool], how look, more bool, own []client.ApprovalOption) {
	buttons(can, how, func() {
		how.btn(nui.T("Deny"), nui.BtnDefault).OnClick(func() { st.flip("deny") })
		how.btn(nui.T("Allow once"), nui.BtnPrimary).OnClick(func() { AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_once"}) })
	})
	// Always allow makes a rule: never for a dangerous one.
	always := func() bool { return !ap.Danger && can.Get() }
	ui.Show(func() bool { return more || always() }, func() {
		ui.Row().Style(s.Margin(-6, 0, -8, 0)).Children(func() {
			if more {
				kit.PhoneLink(func() string {
					if st.open.Get() {
						return nui.T("Show less")
					}
					return nui.T("See all of it")
				}).OnClick(func() { st.open.Set(!st.open.Peek()) })
			}
			ui.Spacer()
			ui.Show(always, func() { kit.PhoneLink(nui.T("Always allow…")).OnClick(func() { st.flip("always") }) })
		})
	})
	if len(own) > 0 {
		ui.Show(can, func() {
			ui.Column().Style(s.Gap(8)).Children(func() {
				kit.PhoneLine(nui.T("The agent offers:"))
				for _, o := range own {
					// the program's own words, in the app's language when known
					how.btn(nui.T(o.Name), nui.BtnDefault).Style(s.Grow(0), s.Basis(s.Auto)).OnClick(func() { AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: o.ID}) })
				}
			})
		})
	}
}

// phoneDiffLines is how much of a change shows until all of it is asked for.
const phoneDiffLines = 6

// phoneDiff is a change on a phone, its long lines wrapped, not cut; the
// file is in the title, so its heads are left out where there is one file.
// It returns how many lines there are.
func phoneDiff(text string, all func() bool) int {
	k := nui.Tok()
	one := strings.Count("\n"+text, "\n+++ ") <= 1
	type line struct {
		i    int
		text string
	}
	var lines []line
	for i, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if one && (strings.HasPrefix(l, "--- ") || strings.HasPrefix(l, "+++ ") || strings.HasPrefix(l, "diff ") || strings.HasPrefix(l, "index ") || strings.HasPrefix(l, "@@")) {
			continue
		}
		lines = append(lines, line{i, strings.ReplaceAll(l, "\t", "  ")})
	}
	kit.Well(ui.Column().Style(s.Padding(6, 0), s.Overflow(s.Clip)), 10).Children(func() {
		ui.For(func() []line {
			if all() {
				return lines
			}
			return lines[:min(len(lines), phoneDiffLines)]
		}, func(l line) int { return l.i }, func(l line) {
			t := ui.Text(cmp.Or(l.text, " ")).Style(s.Font(nui.Mono), s.FontSize(12), s.LineHeight(1.4), s.TextColor(k.Text), s.Padding(1, 11))
			switch {
			case strings.HasPrefix(l.text, "+++") || strings.HasPrefix(l.text, "---") || strings.HasPrefix(l.text, "@@"):
				t.Style(s.TextColor(k.Text2))
			case strings.HasPrefix(l.text, "+"):
				t.Style(s.Background(k.DiffAdd))
			case strings.HasPrefix(l.text, "-"):
				t.Style(s.Background(k.DiffDel))
			}
		})
	})
	return len(lines)
}
