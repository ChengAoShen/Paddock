package library

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/pages/library/browser"
)

// Official extensions (官方扩展): what Paddock itself brings its agents,
// each with a line on what it is for and how it is doing: the browser (its
// own, or the person's everyday one through the Chrome extension; its page
// is inside Extensions, /library/browser), and the team tools every
// conversation gets.

// browserPath is the browser's page inside Extensions.
const browserPath = "/library/browser"

// cardPad is how much narrower than the page a card's content is.
const cardPad = 34

// officialMin is the least width of an official extension's card: two
// stand side by side where they fit.
const officialMin = 440

// partMin is the least height of a part: the two cards' parts, side by
// side, are of one height (the everyday Chrome's, with its state).
const partMin = 100

// inCard is the width inside one of the cards, for its grid's first frame.
func (p *page) inCard() float32 {
	w := p.Width()
	if w >= 2*officialMin+12 {
		w = (w - 12) / 2
	}
	return w - cardPad
}

func (p *page) official() {
	nui.CardGrid(officialMin, 2, 12, p.Width).Children(func() {
		p.browserCard()
		p.teamTools()
	})
}

// cardHead is an official extension's icon, name and what end builds.
func cardHead(icon string, color s.Color, name string, end func()) {
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		kit.WidgetTile(icon, color, 36)
		ui.Text(name).Style(s.FontSize(nui.FSH2), s.FontWeight(650), s.TextColor(nui.Tok().Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		end()
	})
}

// part is a piece of an official extension: what it is and what it is for;
// end (nil: none) builds how it is doing.
func part(icon, name, text string, end func()) {
	k := nui.Tok()
	kit.Well(ui.Row(), nui.RTile).Style(s.Gap(10), s.Padding(10, 12), s.Align(s.Start), s.MinHeight(partMin)).Children(func() {
		nui.Icon(icon, 16).Style(s.TextColor(k.Text2), s.AlignSelf(s.Start), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(name).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text))
			ui.Text(text).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text2))
			if end != nil {
				end()
			}
		})
	})
}

// browserCard is the browser: Paddock's own Chrome, and the person's
// everyday one through the Chrome extension. The card opens its page.
func (p *page) browserCard() {
	k := nui.Tok()
	at := browser.Glimpse(p.Page)
	open := func() { p.Go(browserPath) }
	type state struct {
		text string
		tone nui.Tone
	}
	say := func(of func(g browser.Glance) state) {
		ui.DynamicOn(func() state {
			if g := at.Get(); g.Ready {
				return of(g)
			}
			return state{}
		}, func(x state) {
			if x.text != "" {
				nui.Pill(x.text, x.tone).Style(s.NoShrink(true))
			}
		})
	}
	kit.Card().Style(lift, s.Gap(12), s.Cursor(s.CursorPointer)).Label(nui.T("Browser")).OnClick(open).Children(func() {
		cardHead("globe", k.Accent, nui.T("Browser"), func() {
			say(func(g browser.Glance) state { return state{g.Text, g.Tone} })
			nui.Btn(nui.T("Open"), "", nui.BtnDefault, nui.BtnSm).Label(nui.T("Open") + ": " + nui.T("Browser")).OnClick(open)
		})
		nui.CardGrid(260, 2, 12, p.inCard).Children(func() {
			part("globe", nui.T("Dedicated Chrome"), nui.T("A Chrome your agents use; sign in once and they reuse it"), nil)
			part("link", nui.T("Everyday Chrome"), nui.T("Lets agents work in your everyday Chrome with your sign-ins, only in tabs of the Paddock group"), func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Margin(6, 0, 0, 0)).Children(func() {
					say(func(g browser.Glance) state { return state{g.ExtText, g.ExtTone} })
					ui.Show(func() bool { return at.Get().Install }, func() {
						nui.Btn(nui.T("Install"), "", nui.BtnDefault, nui.BtnXs).Label(nui.T("Install the Chrome extension")).OnClick(func() { browser.OpenInstall(p.Page) })
					})
				})
			})
		})
	})
}

// teamTools is the card of the tools Paddock gives its conversations: what
// each is for, and which programs here get them (by their capability
// records; Paddock has no switch for them).
func (p *page) teamTools() {
	k := nui.Tok()
	type program struct{ id, name, icon string }
	get := nui.PickList(p.Page, func(w *client.Workspace) []program {
		var out []program
		for _, pr := range w.Programs {
			x := program{pr.ID, pr.Name, pr.Icon}
			if pr.Installed && pr.Can != nil && pr.Can.TeamTools && !pr.NoMCP && !slices.ContainsFunc(out, func(o program) bool { return o.id == x.id }) {
				out = append(out, x)
			}
		}
		return out
	})
	any := func() bool { return len(get.Get()) > 0 }
	kit.Card().Style(s.Gap(12)).Children(func() {
		cardHead("group", k.Orange, nui.T("Team tools"), func() {
			ui.Show(any, func() { nui.Pill(nui.T("Built in"), nui.ToneOK).Style(s.NoShrink(true)) }, func() {
				nui.Pill(nui.T("No program here takes them"), nui.ToneGray).Style(s.NoShrink(true))
			})
		})
		nui.CardGrid(165, 3, 12, p.inCard).Children(func() {
			part("arrow.triangle.branch", nui.T("Delegate"), nui.T("An agent hands part of its work to another agent and gets the result back."), nil)
			part("bubble", nui.T("Messages"), nui.T("Agents ask and answer one another without going through you."), nil)
			part("description", nui.T("Reports"), nui.T("An agent tells you what it did and what it needs, so you need not read the conversation."), nil)
		})
		ui.Show(any, func() {
			ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Center)).Children(func() {
				nui.Faint(nui.T("Programs here that get them:"))
				ui.For(get, func(x program) string { return x.id }, func(x program) { programLabel(x.icon, x.name) })
			})
		})
	})
}

// programLabel is a program's logo and name, small.
func programLabel(icon, name string) {
	ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		nui.Logo(icon, name, 14)
		ui.Text(name).Style(s.FontSize(nui.FSXs), s.FontWeight(550), s.TextColor(nui.Tok().Text2), s.SingleLine(true))
	})
}

// browserPage is the browser's page inside Extensions, under a way back.
func browserPage(p *nui.Page) {
	ui.Column().Children(func() {
		nui.Btn(nui.T("Extensions"), "chevron.left", nui.BtnGhost, nui.BtnSm).Label(nui.T("Back to Extensions")).Style(s.AlignSelf(s.Start), s.Margin(0, 0, 6, 0)).
			OnClick(func() { p.Go("/library") })
		browser.Content(p)
	})
}
