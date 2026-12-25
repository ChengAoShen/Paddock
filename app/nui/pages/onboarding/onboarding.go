// Package onboarding is the welcome: what Paddock is, then where the
// agents run, on a computer a phone to pair, the first task, then the
// Overview. A computer is used on its own by default (it is the Hub of its
// network); it can join another computer's network instead, with the
// pairing link that computer's Devices page shows; the sample stays a
// quiet third way when the build offers it. Phones pair, or look around.
package onboarding

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/newmenu"
)

func init() {
	nui.Register(nui.PageDef{Head: "onboarding", Title: "Welcome", OwnStage: true, View: view})
}

// The steps, in order.
const (
	stepIntro = "intro"
	stepWhere = "where"
	stepPhone = "phone" // on a computer that can pair one
	stepTask  = "task"  // on this machine: the first task
)

// Where the agents run.
const (
	live = "live" // this machine
	hub  = "hub"  // another computer's network, or a phone's Hub
	mock = "mock" // the sample
)

// welcome is the page while it shows.
type welcome struct {
	*nui.Page
	at, choice *ui.Signal[string]
	err        *ui.Signal[string]
	busy       *ui.Signal[bool]
	scanning   *ui.Signal[bool]   // waiting for a pairing that switches the source to a Hub
	code       *ui.Signal[string] // the pairing link pasted to join a network
	paste      *ui.Signal[bool]   // phone: a field for the link instead of the camera
	first      *newmenu.FirstTask
}

func view(p *nui.Page) {
	pf := p.App.Platform()
	choice := live
	switch {
	case pf.Browser && pf.Sample:
		choice = mock
	case pf.Phone || pf.Browser:
		choice = hub
	}
	w := &welcome{Page: p, at: ui.NewSignal(stepIntro), choice: ui.NewSignal(choice), err: ui.NewSignal(""), busy: ui.NewSignal(false),
		scanning: ui.NewSignal(false), code: ui.NewSignal(""), paste: ui.NewSignal(false), first: newmenu.NewFirstTask(p)}
	// Paired from elsewhere (the Me tab, a scanned link) while the welcome
	// showed (phoneShell.paired saves Onboarded): nothing is left to
	// welcome to.
	if pf.Phone {
		onboarded := func() bool { return p.App.Settings().Onboarded }
		before := ui.Untrack(onboarded) // the welcome shown again
		ui.Watch(onboarded, func(on, _ bool) {
			if on && !before {
				p.Replace("/home")
			}
		})
	}
	// A code scanned on the phone pairs and switches the source to the Hub.
	ui.Watch(func() bool { x := p.Workspace(); return w.scanning.Get() && x != nil && x.Source == "hub" }, func(paired, _ bool) {
		if paired {
			w.scanning.Set(false)
			w.next()
		}
	})
	if p.Phone {
		ui.Column().Style(s.Padding(30, 0, 40, 0)).Children(w.body)
		return
	}
	nui.Panel().Style(s.Grow(1)).Children(func() {
		nui.Scroll().Style(s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(560), s.AlignSelf(s.Center), s.Padding(80, 24, 40, 24)).Children(w.body)
		})
	})
}

// steps are the ones the choice leads through.
func (w *welcome) steps() []string {
	out := []string{stepIntro, stepWhere}
	if w.choice.Get() == live {
		if ok, _ := w.App.CanPairPhone(); ok {
			out = append(out, stepPhone)
		}
		out = append(out, stepTask)
	}
	return out
}

// next goes on to the step after this one, or out to the Overview.
func (w *welcome) next() {
	l := w.steps()
	if i := slices.Index(l, w.at.Peek()); i+1 < len(l) {
		w.at.Set(l[i+1])
		return
	}
	w.leave("/home")
}

func (w *welcome) back() {
	l := w.steps()
	if i := slices.Index(l, w.at.Peek()); i > 0 {
		w.at.Set(l[i-1])
	}
}

// leave ends the welcome, for good.
func (w *welcome) leave(to string) {
	w.App.SaveSettings(func(x *nui.Settings) { x.Onboarded = true })
	w.App.Refresh()
	w.Replace(to)
}

func (w *welcome) body() {
	k := nui.Tok()
	ui.Row().Style(s.Gap(6), s.Margin(0, 0, 22, 0)).Children(func() {
		ui.For(w.steps, func(step string) string { return step }, func(step string) {
			ui.Box().Style(s.Width(22), s.Height(4), s.Radius(2), s.Background(k.Track), s.When(func() bool {
				l := w.steps()
				return slices.Index(l, step) <= slices.Index(l, w.at.Get())
			}, s.Background(k.Accent)))
		})
	})
	ui.DynamicOn(w.at.Get, func(step string) {
		ui.Column().Children(func() {
			switch step {
			case stepIntro:
				w.intro()
			case stepWhere:
				w.where()
			case stepPhone:
				w.phone()
			case stepTask:
				w.task()
			}
		})
	})
}

// head is a step's title and the line under it; big on the first two.
func head(title, sub string, big bool) {
	k := nui.Tok()
	if big {
		ui.Text(title).Style(s.FontSize(28), s.FontWeight(s.Bold), s.LetterSpacing(-0.5), s.TextColor(k.Text))
		ui.Text(sub).Style(s.FontSize(15), s.LineHeight(1.55), s.TextColor(k.Text2), s.Margin(10, 0, 22, 0))
		return
	}
	ui.Text(title).Style(s.FontSize(nui.FSH1), s.FontWeight(s.Bold), s.TextColor(k.Text), s.Margin(0, 0, 6, 0))
	ui.Text(sub).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.Margin(0, 0, 18, 0))
}

// foot is a step's buttons: Back at the left (not on the first), then what
// end builds.
func (w *welcome) foot(top float32, end func()) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Margin(top, 0, 0, 0)).Children(func() {
		if w.at.Peek() != stepIntro {
			nui.Btn(nui.T("Back"), "", nui.BtnGhost, nui.BtnMd).Disabled(func() bool { return w.busy.Get() || w.first.Busy() }).OnClick(w.back)
		}
		ui.Spacer()
		end()
	})
}

// goOn is a step's main button.
func goOn[V ui.StringValue](label V, do func()) ui.Element {
	return nui.Btn(label, "", nui.BtnPrimary, nui.BtnMd).Style(s.Height(38), s.Padding(0, 20)).OnClick(do)
}

var vendors = []string{"claudecode", "codex", "antigravity", "opencode", "kimi", "qwen", "githubcopilot"}

func (w *welcome) intro() {
	k := nui.Tok()
	head(nui.T("Your agents, one team"), nui.T("Claude Code, Codex and others work side by side as one team, using your subscriptions first."), true)
	ui.Row().Style(s.Gap(10), s.Wrap(true), s.Margin(0, 0, 28, 0)).Children(func() {
		for _, v := range vendors {
			kit.Frost(ui.Box(), 10).Style(s.Width(40), s.Height(40), s.Align(s.Center), s.Justify(s.Center)).Children(func() { nui.Logo(v, "", 26) })
		}
	})
	ui.Column().Style(s.Gap(12)).Children(func() {
		feature := func(icon, title, text string) {
			ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
				kit.Well(ui.Box(), 8).Style(s.Width(30), s.Height(30), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.BorderWidth(1), s.BorderColor(k.Hairline), s.TextColor(k.Text)).
					Children(func() { nui.Icon(icon, 16) })
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(title).Style(s.FontWeight(600), s.TextColor(k.Text))
					ui.Text(text).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
				})
			})
		}
		feature("people", nui.T("Teams across vendors"), nui.T("A lead delegates, workers build in parallel, you approve"))
		feature("gauge", nui.T("Every subscription in one place"), nui.T("Every quota at a glance. Requests go where there is room."))
		feature("laptopcomputer.and.iphone", nui.T("From your phone"), nui.T("Pair once, approve from anywhere. End-to-end encrypted."))
	})
	w.foot(32, func() { goOn(nui.T("Continue"), w.next) })
}

func (w *welcome) where() {
	pf := w.App.Platform()
	desktop := !pf.Phone && !pf.Browser
	later := nui.T("You can change this later on the Devices page.")
	if pf.Phone {
		later = nui.T("You can change this later under Me.")
	}
	head(nui.T("Where do your agents run?"), later, true)
	way := func(id, icon, title, sub string) {
		kit.Choice(func() bool { return w.choice.Get() == id }, icon, title, sub, func() { w.choice.Set(id); w.err.Set("") })
	}
	link := func() { nui.PairLinkRow(w.code, "", w.busy.Get, true, w.start) }
	joining := func() bool { return w.choice.Get() == hub }
	ui.Column().Style(s.Gap(12)).Children(func() {
		switch {
		case desktop:
			runs := nui.Pick(w.Page, func(x *client.Workspace) bool { return x.Hub.Agentd })
			ui.DynamicOn(runs.Get, func(already bool) {
				sub := nui.T("Agents run here. Add other machines later.")
				if already {
					sub = nui.T("Paddock already runs here. Add other machines later.")
				}
				way(live, "cpu", nui.T("Use this machine"), sub)
			})
			way(hub, "link", nui.T("Join a network"), nui.T("Paste the pairing link from another machine's Devices page"))
			ui.Show(joining, link)
		case pf.Phone:
			way(hub, "qrcode", nui.T("Pair with a Hub"), nui.T("On the Hub's machine open Devices › Phones"))
			ui.Show(joining, func() {
				quiet(func() string {
					if w.paste.Get() {
						return nui.T("Use camera instead")
					}
					return nui.T("Or paste a pairing link")
				}, func() { w.paste.Set(!w.paste.Peek()); w.err.Set("") })
				ui.Show(w.paste, link)
			})
		}
		switch {
		case !pf.Sample:
		case desktop: // a link under the two ways to start
			on := func() bool { return w.choice.Get() == mock }
			quiet(nui.T("Look around a sample workspace first"), func() { w.choice.Set(mock); w.err.Set("") }).AccessSelected(on).
				Style(s.When(on, s.Underline(true), s.FontWeight(600)))
		default:
			way(mock, "sparkle", nui.T("Look around first"), nui.T("A sample team at work. Nothing runs."))
		}
	})
	ui.Show(func() bool { return w.err.Get() != "" }, func() { nui.ErrorText(w.err).Style(s.Margin(14, 0, 0, 0)) })
	w.foot(28, func() {
		goOn(func() string {
			switch {
			case !pf.Phone || !joining():
				return nui.T("Start")
			case w.paste.Get():
				return nui.T("Pair")
			}
			return nui.T("Scan code")
		}, w.start).Disabled(w.busy)
	})
}

// quiet is a way on that is only a line of words.
func quiet[V ui.StringValue](label V, do func()) ui.Element {
	return ui.ButtonBase().Style(s.Padding(5, 0), s.AlignSelf(s.Start), s.FontSize(nui.FSSm), s.TextColor(nui.Tok().AccentInk), s.Hover(s.Underline(true))).
		Label(label).OnClick(do).Children(func() { ui.Text(label) })
}

// start takes the choice: a pairing first, for another machine's Hub.
func (w *welcome) start() {
	w.err.Set("")
	app, choice := w.App, w.choice.Peek()
	if choice != hub {
		if app.Settings().Source != choice {
			app.SetSource(choice)
		}
		w.next()
		return
	}
	phone := app.Platform().Phone
	pr, ok := app.Backend().(nui.Pairing)
	switch {
	case !ok && phone && !w.paste.Peek():
		w.err.Set(nui.T("Not supported by this data source"))
	case !ok:
		w.leave("/devices")
	case phone && !w.paste.Peek():
		w.busy.Set(true)
		w.scanning.Set(true)
		app.Background(func() {
			err := pr.ScanPairingCode()
			app.Update(func() {
				w.busy.Set(false)
				if err != nil {
					w.scanning.Set(false)
					w.err.Set(nui.ErrText(err))
				}
			})
		})
	default:
		code, why := nui.PairLink(w.code.Peek())
		if why != "" {
			w.err.Set(why)
			return
		}
		// Pairing switches the source to that computer's Hub.
		w.busy.Set(true)
		nui.PairWithLink(app, pr.PairWith, code, func(err error) {
			w.busy.Set(false)
			if err != nil {
				w.err.Set(nui.ErrText(err))
				return
			}
			w.next()
		})
	}
}

// phone is a step on a computer: pair a phone now, or skip.
func (w *welcome) phone() {
	head(nui.T("Pair your phone"), nui.T("Approve and follow your agents from anywhere. You can do this later in Devices › Phones."), false)
	w.App.PairBlock(w.Page)
	w.foot(28, func() {
		nui.Btn(nui.T("Skip"), "", nui.BtnGhost, nui.BtnMd).OnClick(w.next)
		goOn(nui.T("Done"), w.next)
	})
}

// task is the step "Start your first task": programs, a project, a first
// prompt. Skip leaves it for later.
func (w *welcome) task() {
	head(nui.T("Start your first task"), nui.T("Pick a project, say what to do, and an agent gets to work. Everything it does shows up here."), false)
	ui.Show(func() bool { return w.Workspace() != nil }, func() {
		w.first.Draw(func(id string) { w.leave("/session/" + id) })
	})
	w.foot(20, func() { nui.Btn(nui.T("Skip"), "", nui.BtnGhost, nui.BtnMd).Disabled(w.first.Busy).OnClick(w.next) })
}
