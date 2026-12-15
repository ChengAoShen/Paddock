package library

// Official extensions (官方扩展): what Paddock itself makes for its
// agents, each a card that says what it is and how it is doing, with
// Install or Open. The browser is the first; its card opens the Browser
// page inside Extensions (/library/browser; /browser is the same page).

import (
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/pages/library/browser"
)

// browserPath is the browser's page inside Extensions.
const browserPath = "/library/browser"

func officialView(c *ui.Context, p *nui.Page) {
	nui.CardGrid(c, tileW, 0, 12).Children(func() {
		browserCard(c, p)
	})
}

// browserCard is the browser: one line on what it is, its state, and
// Install (Chrome's extension, in everyday-Chrome mode) or Open.
func browserCard(c *ui.Context, p *nui.Page) {
	k := nui.Tok(c)
	text, tone, install, ready := browser.Summary(p)
	browser.InstallSheet(c, p)
	e := kit.Card(c.Key("browser")).Gap(0).Height(tileH).Padding(12, 14).Cursor(ui.CursorPointer).Label(nui.T("Browser"))
	lift := e.Animate("lift", b2f(e.Hovered()), 140*time.Millisecond)
	e.Translate(0, -2*lift)
	if e.Hovered() {
		e.Shadow(0, 6, 18, 0, k.GlassShadow)
	}
	pressed := false
	e.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			nui.Icon(c, "globe", 18).TextColor(k.Text2)
			ui.Text(c, nui.T("Browser")).FontSize(nui.FS).FontWeight(600).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine()
			if ready && text != "" {
				nui.Pill(c, text, tone).Shrink(0)
			}
		})
		ui.Text(c, nui.T("A Chrome your agents use; sign in once and they reuse it")).FontSize(nui.FSSm).TextColor(k.Text2).MaxLines(2).Margin(6, 0, 0, 0)
		ui.Box(c).Grow(1)
		ui.Row(c).Children(func() {
			ui.Box(c).Grow(1)
			if install {
				if nui.Btn(c, nui.T("Install"), "", nui.BtnPrimary, nui.BtnSm).Label(nui.T("Install the Chrome extension")).Clicked() {
					pressed = true
					browser.Install(c, p)
				}
				return
			}
			if nui.Btn(c, nui.T("Open"), "", nui.BtnDefault, nui.BtnSm).Label(nui.T("Open") + ": " + nui.T("Browser")).Clicked() {
				pressed = true
				p.Go(browserPath)
			}
		})
	})
	if e.Clicked() && !pressed {
		p.Go(browserPath)
	}
}

// browserPage is the browser's page inside Extensions, under a way back.
func browserPage(c *ui.Context, p *nui.Page) {
	ui.Column(c).Children(func() {
		if nui.Btn(c, nui.T("Extensions"), "chevron.left", nui.BtnGhost, nui.BtnSm).Label(nui.T("Back to Extensions")).AlignSelf(ui.Start).Margin(0, 0, 6, 0).Clicked() {
			p.Go("/library?tab=" + tabOfficial)
		}
		browser.Content(c, p)
	})
}
