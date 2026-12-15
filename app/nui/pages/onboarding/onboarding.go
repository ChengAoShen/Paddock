// Package onboarding is the welcome flow (frontend/src/pages/
// onboarding.tsx): what Paddock is, then where the agents run, then the
// board. A computer is used on its own by default (it is the Hub of its
// network); it can join another computer's network instead, with the
// pairing link that computer's Devices page shows; the sample stays a
// quiet third way when the build offers it. Phones pair, or look around.
package onboarding

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/newmenu"
)

func init() {
	nui.Register(nui.PageDef{Head: "onboarding", Title: "Welcome", OwnStage: true, View: view})
}

type state struct {
	// looked: wasOnboarded holds Onboarded as the page first showed.
	looked, wasOnboarded bool
	step                 int
	choice               string
	err                  string
	busy                 bool
	scanning             bool   // waiting for a pairing that switches the source to a Hub
	code                 string // the pairing link pasted to join a network (desktop or phone)
	paste                bool   // phone: show paste pairing link field instead of scanning
	first                newmenu.FirstTask
}

var vendors = []string{"claudecode", "codex", "antigravity", "opencode", "kimi", "qwen", "githubcopilot"}

func view(c *ui.Context, p *nui.Page) {
	k := nui.Tok(c)
	root := ui.Column(c).Grow(1).MinHeight(0)
	st := ui.Local(root, "onboarding", func() state { return state{} })
	pf := p.App.Platform()
	// Paired from elsewhere (the Me tab, a scanned link) while the
	// welcome showed (phoneShell.paired saves Onboarded): nothing is left
	// to welcome to.
	if !st.looked {
		st.looked, st.wasOnboarded = true, p.App.Settings().Onboarded
	} else if pf.Phone && !st.wasOnboarded && p.App.Settings().Onboarded {
		p.Replace("/home")
		return
	}
	if st.choice == "" {
		st.choice = "live"
		if pf.Phone || pf.Browser {
			st.choice = "hub"
			if pf.Browser && pf.Sample {
				st.choice = "mock"
			}
		}
	}
	// This machine on a computer: one more, optional step, the phone.
	phoneStep := false
	if ok, _ := p.App.CanPairPhone(); ok && st.choice == "live" {
		phoneStep = true
	}
	// On this machine the last step starts the first task (skippable).
	taskStep := st.choice == "live"
	taskAt := 2
	if phoneStep {
		taskAt = 3
	}
	finish := func() {
		if phoneStep && st.step < 2 {
			st.step = 2
			return
		}
		if taskStep && st.step < taskAt {
			st.step = taskAt
			return
		}
		p.App.SaveSettings(func(s *nui.Settings) { s.Onboarded = true })
		p.App.Refresh()
		if st.choice == "live" {
			// This machine: offer the conversations its agents already had.
			p.Replace("/sessions?import=first")
			return
		}
		p.Replace("/home")
	}
	// A code scanned on the phone pairs and switches the source to the Hub.
	if st.scanning {
		if w := p.Workspace(); w != nil && w.Source == "hub" {
			st.scanning = false
			finish()
		}
	}
	top, side := float32(80), float32(24)
	if p.Phone {
		top, side = 30, 0
	}
	body := func() {
		ui.Column(c).MaxWidth(560).Margin(0, ui.Auto).Padding(top, side, 40, side).Gap(0).Children(func() {
			ui.Row(c).Gap(6).Margin(0, 0, 22, 0).Children(func() {
				steps := 2
				if phoneStep {
					steps++
				}
				if taskStep {
					steps++
				}
				for i := 0; i < steps; i++ {
					col := k.Track
					if i <= st.step {
						col = k.Accent
					}
					kit.Fill(ui.Box(c.Key(i)).Size(22, 4), col, 2)
				}
			})
			switch {
			case st.step == 0:
				intro(c, st)
			case phoneStep && st.step == 2:
				phone(c, p, finish)
			case taskStep && st.step == taskAt:
				firstTask(c, p, st, finish)
			default:
				choose(c, p, st, finish)
			}
		})
	}
	root.Children(func() {
		if p.Phone {
			body()
			return
		}
		nui.Panel(c).Grow(1).Children(func() {
			nui.Scroll(c).Grow(1).Children(body)
		})
	})
}

// phone is the last step on a computer: pair a phone now, or skip.
func phone(c *ui.Context, p *nui.Page, finish func()) {
	k := nui.Tok(c)
	ui.Text(c, nui.T("Pair your phone")).FontSize(nui.FSH1).Bold().TextColor(k.Text).Margin(0, 0, 6, 0)
	ui.Text(c, nui.T("Approve and follow your agents from anywhere. You can do this later in Devices › Phones.")).
		FontSize(nui.FSSm).TextColor(k.Text2).Margin(0, 0, 18, 0)
	p.App.PairBlock(c)
	ui.Row(c).Margin(28, 0, 0, 0).Children(func() {
		if nui.Btn(c, nui.T("Skip"), "", nui.BtnGhost, nui.BtnMd).Clicked() {
			finish()
		}
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).Height(38).Padding(0, 20).Clicked() {
			finish()
		}
	})
}

// firstTask is the step "Start your first task": programs, a project, a
// first prompt (the form the Overview's start card shares). Skip leaves
// it for later.
func firstTask(c *ui.Context, p *nui.Page, st *state, finish func()) {
	k := nui.Tok(c)
	ui.Text(c, nui.T("Start your first task")).FontSize(nui.FSH1).Bold().TextColor(k.Text).Margin(0, 0, 6, 0)
	ui.Text(c, nui.T("Pick a project, say what to do, and an agent gets to work. Everything it does shows up here.")).
		FontSize(nui.FSSm).TextColor(k.Text2).Margin(0, 0, 18, 0)
	if w := p.Workspace(); w != nil {
		st.first.Draw(c, p, w, "onboarding-first", func(id string) {
			p.App.SaveSettings(func(s *nui.Settings) { s.Onboarded = true })
			p.App.Refresh()
			p.Replace("/session/" + id)
		})
	}
	ui.Row(c).Margin(20, 0, 0, 0).Children(func() {
		if nui.Btn(c, nui.T("Skip"), "", nui.BtnGhost, nui.BtnMd).Disabled(st.first.Busy()).Clicked() {
			finish()
		}
	})
}

func intro(c *ui.Context, st *state) {
	k := nui.Tok(c)
	ui.Text(c, nui.T("Your agents, one team")).FontSize(28).Bold().LetterSpacing(-0.5).TextColor(k.Text)
	ui.Text(c, nui.T("Claude Code, Codex and others work side by side as one team, using your subscriptions first.")).
		FontSize(15).LineHeight(1.55).TextColor(k.Text2).Wrap().Margin(10, 0, 0, 0)
	ui.Row(c).Gap(10).Wrap().Margin(22, 0, 28, 0).Children(func() {
		for _, v := range vendors {
			kit.Frost(c, ui.Box(c.Key(v)).Size(40, 40), 10).Center().Children(func() {
				nui.Logo(c, v, "", 26)
			})
		}
	})
	ui.Column(c).Gap(12).Children(func() {
		for _, f := range [][3]string{
			{"people", "Teams across vendors", "A lead delegates, workers build in parallel, you approve"},
			{"gauge", "Every subscription in one place", "Every quota at a glance. Requests go where there is room."},
			{"laptopcomputer.and.iphone", "From your phone", "Pair once, approve from anywhere. End-to-end encrypted."},
		} {
			ui.Row(c.Key(f[1])).Gap(12).AlignItems(ui.Start).Children(func() {
				kit.Fill(ui.Box(c).Size(30, 30), k.Well, 8).Center().Shrink(0).Border(1, k.Hairline).TextColor(k.Text).Children(func() {
					nui.Icon(c, f[0], 16)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, nui.T(f[1])).FontWeight(600).TextColor(k.Text)
					ui.Text(c, nui.T(f[2])).FontSize(nui.FSSm).TextColor(k.Text2).Wrap()
				})
			})
		}
	})
	ui.Row(c).Margin(32, 0, 0, 0).Children(func() {
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Continue"), "", nui.BtnPrimary, nui.BtnMd).Height(38).Padding(0, 20).Clicked() {
			st.step = 1
		}
	})
}

func choose(c *ui.Context, p *nui.Page, st *state, finish func()) {
	k := nui.Tok(c)
	pf := p.App.Platform()
	w := p.Workspace()
	ui.Text(c, nui.T("Where do your agents run?")).FontSize(28).Bold().LetterSpacing(-0.5).TextColor(k.Text)
	ui.Text(c, nui.T("You can change this later in Settings.")).FontSize(15).LineHeight(1.55).TextColor(k.Text2).Margin(10, 0, 0, 0)
	ui.Column(c).Gap(12).Margin(22, 0, 0, 0).Children(func() {
		desktop := !pf.Phone && !pf.Browser
		if desktop {
			sub := nui.T("Agents run here. Add other machines later.")
			if w != nil && w.Hub.Agentd {
				sub = nui.T("Paddock already runs here. Add other machines later.")
			}
			choice(c, st, "live", "cpu", nui.T("Use this machine"), sub)
			choice(c, st, "hub", "link", nui.T("Join a network"), nui.T("Paste the pairing link from another machine's Devices page"))
			if st.choice == "hub" {
				nui.PairLinkRow(c, &st.code, "", st.busy, true)
			}
		} else if !pf.Browser {
			choice(c, st, "hub", "qrcode", nui.T("Pair with a Hub"), nui.T("On the Hub's machine open Devices › Phones"))
			if st.choice == "hub" {
				toggleLabel := nui.T("Or paste a pairing link")
				if st.paste {
					toggleLabel = nui.T("Use camera instead")
				}
				b := ui.ButtonBase(c.Key("toggle-paste")).Padding(4, 0).Justify(ui.Start).Label(toggleLabel)
				b.Children(func() {
					ui.Text(c, toggleLabel).FontSize(nui.FSSm).TextColor(k.AccentInk)
				})
				if b.Clicked() {
					st.paste = !st.paste
					st.err = ""
				}
				if st.paste {
					nui.PairLinkRow(c, &st.code, "", st.busy, true)
				}
			}
		}
		if pf.Sample && desktop {
			// quiet: a link under the two ways to start
			b := ui.ButtonBase(c.Key("mock")).Padding(6, 0).Justify(ui.Start).Label(nui.T("Look around a sample workspace first"))
			b.Children(func() {
				t := ui.Text(c, nui.T("Look around a sample workspace first")).FontSize(nui.FSSm).TextColor(k.AccentInk)
				if st.choice == "mock" || b.Hovered() {
					t.Underline()
				}
				if st.choice == "mock" {
					t.FontWeight(600)
				}
			})
			if b.Clicked() {
				st.choice = "mock"
			}
		} else if pf.Sample {
			choice(c, st, "mock", "sparkle", nui.T("Look around first"), nui.T("A sample team at work. Nothing runs."))
		}
	})
	if st.err != "" {
		nui.ErrorText(c, st.err).Margin(14, 0, 0, 0)
	}
	ui.Row(c).Margin(28, 0, 0, 0).Children(func() {
		if nui.Btn(c, nui.T("Back"), "", nui.BtnGhost, nui.BtnMd).Clicked() {
			st.step = 0
		}
		ui.Spacer(c)
		label := nui.T("Start")
		if st.choice == "hub" && pf.Phone {
			if st.paste {
				label = nui.T("Pair")
			} else {
				label = nui.T("Scan code")
			}
		}
		b := nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnMd).Height(38).Padding(0, 20).Disabled(st.busy)
		if !b.Clicked() {
			return
		}
		st.err = ""
		switch {
		case st.choice == "hub" && pf.Phone && !st.paste:
			pr, ok := p.App.Backend().(nui.Pairing)
			if !ok {
				st.err = nui.T("Not supported by this data source")
				return
			}
			st.busy, st.scanning = true, true
			go func() {
				err := pr.ScanPairingCode()
				p.App.Update(func() {
					st.busy = false
					if err != nil {
						st.scanning, st.err = false, nui.ErrText(err)
					}
				})
			}()
		case st.choice == "hub":
			pr, ok := p.App.Backend().(nui.Pairing)
			if !ok {
				p.App.SaveSettings(func(s *nui.Settings) { s.Onboarded = true })
				p.Replace("/devices")
				return
			}
			code, why := nui.PairLink(st.code)
			if why != "" {
				st.err = why
				return
			}
			// Pairing switches the source to that computer's Hub.
			st.busy = true
			nui.PairWithLink(p.App, pr.PairWith, code, func(err error) {
				st.busy = false
				if err != nil {
					st.err = nui.ErrText(err)
					return
				}
				finish()
			})
		default:
			if p.App.Settings().Source != st.choice {
				p.App.SetSource(st.choice)
			}
			finish()
		}
	})
}

func choice(c *ui.Context, st *state, id, icon, title, sub string) {
	k := nui.Tok(c)
	on := st.choice == id
	b := nui.Frost(c, ui.ButtonBase(c.Key(id)).Padding(14, 16).Gap(14).Radius(nui.RCard).Justify(ui.Start)).Label(title)
	if on {
		b.BorderColor(k.Accent).Shadow(0, 0, 0, 1, k.Accent)
	} else if b.Hovered() {
		b.Shadow(0, 4, 16, 0, k.GlassShadow)
	}
	b.Children(func() {
		nui.Icon(c, icon, 20).TextColor(k.Text)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontWeight(600).TextColor(k.Text)
			ui.Text(c, sub).FontSize(nui.FSSm).TextColor(k.Text2).Wrap()
		})
		r := ui.Box(c).Size(16, 16).Radius(8).Shrink(0)
		if on {
			r.Border(5, k.Accent)
		} else {
			r.Border(1.5, k.BtnBorder)
		}
	})
	if b.Clicked() {
		st.choice = id
	}
}
