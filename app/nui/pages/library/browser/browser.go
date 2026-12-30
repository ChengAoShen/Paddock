// Package browser is the Browser page, inside Extensions
// (/library/browser): Paddock's own browser that agents drive
// (internal/browser). It says which browser it is, whether it runs and
// where its profile lives, opens it or brings it to the front, lists its
// open tabs with a picture of each (refreshed every few seconds while the
// page shows), and turns the agents' browser tools on or off.
//
// The browser is the one of the machine the agents run on: this computer
// when it is the Hub, and the Hub's machine when the app is paired with a
// remote Hub (the source's client.HubBrowser). There the page says whose
// browser it is, and a tab opens in a viewer (viewer.go) to sign in to
// sites from here.
package browser

import (
	"cmp"
	"context"
	"regexp"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// homeRel is a home folder at a path's start, shown as ~ (as the
// projects' paths are); the profile's tooltip has the whole path.
var homeRel = regexp.MustCompile(`^(/Users/[^/]+|/home/[^/]+|[A-Za-z]:\\Users\\[^\\]+)`)

// refresh is how often the status, the tabs and their pictures are read
// again while the page shows.
const refresh = 3 * time.Second

// page is the browser's page while it shows.
type page struct {
	*nui.Page
	hb      client.HubBrowser // the remote Hub's; nil for this computer's
	remote  bool
	d       *nui.Loaded[status]
	st      *ui.Memo[status]
	view    *ui.Signal[tab]  // the tab open in the viewer; id "" for none
	details *ui.Signal[bool] // the profile, the extension's folder and its manual steps unfolded
}

func (p *page) local() *client.LocalBrowser { return factoryOf(p.App).newBrowser() }

func (p *page) full() bool { return nui.Can(p.Workspace(), "full") }

// hub is the Hub machine's name, as the rest of the app calls it.
func (p *page) hub() string {
	if w := p.Workspace(); w != nil {
		return w.Hub.Name
	}
	return ""
}

// machine is whose browser it is, for a sentence.
func (p *page) machine() string { return cmp.Or(p.hub(), p.st.Get().machine) }

// off: a control of a Hub's browser this device may not use.
func (p *page) off() bool { return p.st.Get().hub && !p.full() }

// act runs what a control does, on the Hub's browser or on this
// computer's, then reads the status again.
func (p *page) act(hub func(ctx context.Context) error, local func(ctx context.Context, b *client.LocalBrowser) error) {
	remote := p.st.Peek().hub
	p.App.Do(func(ctx context.Context, src client.Source) error {
		if remote {
			return hub(ctx)
		}
		if err := local(ctx, p.local()); err != nil {
			return err
		}
		tellHub(ctx, src)
		return nil
	}, func() { p.App.Reload(statusKey) })
}

// tellHub has this machine's Hub read the browser's settings, which the app
// wrote itself: it listens for the extension from then on, not only after its
// next start.
func tellHub(ctx context.Context, src client.Source) {
	if hb, ok := src.(client.HubBrowser); ok {
		_, _ = hb.BrowserStatus(ctx)
	}
}

// Content is the Browser page, inside Extensions at /library/browser (the
// official extension's page). Another source has another browser.
func Content(np *nui.Page) {
	ui.DynamicOn(func() string {
		if w := np.Workspace(); w != nil {
			return w.Source
		}
		return ""
	}, func(string) { content(np) })
}

func content(np *nui.Page) {
	hb, remote := hubBrowser(np.App.Backend().Source())
	d := load(np)
	p := &page{Page: np, hb: hb, remote: remote, d: d, st: followed(d), view: ui.NewSignalFunc(tab{}, nil), details: ui.NewSignal(false)}
	ui.Column().Children(func() {
		// The viewer ends when this device may no longer use the Hub in
		// full.
		ui.Watch(p.full, func(on, _ bool) {
			if !on {
				p.view.Set(tab{})
			}
		})
		ui.DynamicOn(func() string { return p.view.Get().id }, func(id string) {
			if id != "" {
				p.viewer(p.view.Peek())
				return
			}
			p.overview()
		})
	})
}

func (p *page) overview() {
	// What it is is the title's hover tip (SPEC §11.3); the line under the
	// title is there only for another machine's browser, which it names.
	nui.PageHeadTip(nui.T("Browser"), nui.T("A browser for your agents. Sign in once and they reuse it."), func() {
		nui.ShownLine(func() string {
			if p.remote && p.hub() != "" {
				return nui.T("The agents' browser on {0}. Sign in once and they reuse it.", p.hub())
			}
			return ""
		}, nil, s.TextColor(nui.Tok().Text2))
	}, nil)
	if noDesktop(p.Page) {
		nui.Empty(nui.T("Only on a desktop"), func() { ui.Text(nui.T("It runs on the Hub's machine")).Style(s.TextAlign(s.Center)) })
		return
	}
	failed := func() string {
		if err := p.d.Get().Err; err != nil {
			return nui.ErrText(err)
		}
		return ""
	}
	ui.Show(p.d.Ready, func() {
		// The Hub did not answer: say so, not an empty page.
		ui.Show(func() bool { return failed() != "" }, func() {
			nui.Empty(func() string { return nui.T("The browser on {0} cannot be reached", p.hub()) }, func() { ui.Text(failed).Style(s.TextAlign(s.Center)) })
		}, p.ready)
	}, func() { nui.Loading() })
	p.polled()
}

// polled reads the status again every few seconds while the page shows.
func (p *page) polled() {
	c, shown, hidden := ui.Current(), nui.ViewShown(), ui.Current().WindowHidden()
	ui.Watch(func() bool { return p.Route.Active() && !hidden.Get() && shown() }, func(on, _ bool) {
		if !on {
			return
		}
		var cancel func()
		var tick func()
		tick = func() {
			p.App.Reload(statusKey)
			for _, t := range p.st.Peek().tabs {
				p.App.Reload(shotKey(t.id))
			}
			cancel = c.After(refresh, tick)
		}
		cancel = c.After(refresh, tick)
		ui.OnCleanup(func() { cancel() })
	})
}

func (p *page) ready() {
	ui.Show(func() bool { return p.st.Get().old }, func() {
		nui.Notice(func() string {
			older := nui.OlderHubText(p.hub(), nui.HubRelease(p.Workspace()), p.App.Platform().Release)
			return nui.T("{0}. Below is this machine's browser, which the Hub's agents don't use.", older)
		}).Style(s.Margin(0, 0, 12, 0))
	})
	p.statusCard()
	p.agentsCard()
	ui.Show(p.hasExtension, p.extensionCard)
	ui.Show(func() bool { return !p.st.Get().missing }, p.tabs)
}

// viewable: a tab of the Hub's browser opens in the viewer, on a computer,
// for devices that may use the Hub in full.
func (p *page) viewable() bool { return p.st.Get().hub && p.full() && !p.Phone }

func (p *page) tabs() {
	ui.Row().Style(s.Margin(18, 0, 8, 0), s.Align(s.Center)).Children(func() {
		nui.SectLabel(nui.T("Open tabs")).Style(s.Grow(1))
		nui.ShownLine(func() string {
			switch st := p.st.Get(); {
			case len(st.tabs) == 0:
			case p.viewable():
				return nui.T("Click a tab to see and use it from here")
			case !st.hub:
				return nui.T("Click a tab to show it in the browser")
			}
			return ""
		}, nil, s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3))
	})
	ui.Show(func() bool { return !p.st.Get().running }, func() {
		nui.Empty(nui.T("The browser is closed"), func() { ui.Text(nui.T("It opens when an agent needs it")).Style(s.TextAlign(s.Center)) })
	}, func() {
		ui.Show(func() bool { return len(p.st.Get().tabs) == 0 }, func() { nui.Empty(nui.T("No open tabs"), nil) }, func() {
			nui.CardGrid(240, 0, 12).Children(func() {
				ui.For(func() []tab { return p.st.Get().tabs }, func(t tab) string { return t.id }, p.tabCard)
			})
		})
	})
}

// shotKey is a tab's picture: read again on the page's own schedule
// (polled), not on every workspace change as well.
func shotKey(id string) string { return nui.KeepPrefix + "browser:shot:" + id }

// shotSide is the longest side a tab's picture is decoded at: its card
// is 140 pt high (a whole screenshot decoded is 20 MB and more).
const shotSide = 480

func (p *page) tabCard(t tab) {
	k := nui.Tok()
	title := cmp.Or(t.title, t.url)
	works := func() bool { return !p.st.Get().hub || p.viewable() }
	img := nui.Load(p.Page, shotKey(t.id), func(ctx context.Context, _ client.Source) (ui.ImageSource, error) {
		var data []byte
		var err error
		if p.st.Peek().hub {
			data, err = p.hb.BrowserShot(ctx, t.id)
		} else {
			data, err = p.local().Thumbnail(ctx, t.local, shotSide)
		}
		if err != nil {
			return nil, err
		}
		img, _, err := nui.DecodePicture(data, shotSide)
		return img, err
	})
	nui.Frost(ui.ButtonBase()).Style(s.Direction(s.Vertical), s.Radius(nui.RCard), s.Overflow(s.Clip), s.Align(s.Stretch), s.Justify(s.Start), s.MinWidth(0),
		s.When(works, s.Hover(s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: k.GlassShadow})))).Label(title).Children(func() {
		ui.Box().Style(s.Height(140), s.NoShrink(true), s.Background(k.Well), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip), s.BorderWidth(0, 0, 1, 0), s.BorderColor(k.Hairline)).Children(func() {
			ui.Show(func() bool { return img.Value() != nil }, func() {
				ui.Image(img.Value).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
			}, func() { nui.Icon("globe", 30).Style(s.TextColor(k.Text3)) })
		})
		ui.Column().Style(s.Padding(9, 11), s.Gap(3), s.MinWidth(0)).Children(func() {
			ui.Text(title).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true))
			nui.Faint(t.url).Style(s.SingleLine(true))
		})
	}).OnClick(func() {
		switch {
		case p.viewable():
			p.view.Set(t)
		case !p.st.Peek().hub:
			p.App.Do(func(ctx context.Context, _ client.Source) error { return p.local().Activate(ctx, t.id) }, nil)
		}
	})
}
