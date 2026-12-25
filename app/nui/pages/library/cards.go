package library

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The catalog's cards (tileCard), all of one size, in the rows, the grids
// and the search: the item's icon (icon.go), its name with a small mark
// when it is the vendor's own, its author, one line on what it does, its
// stars and one pill, which installs (a skill at once, see oneClick), says
// it is installed, or updates. A card opens the item's detail.

// The cards' least width and their height.
const (
	tileW = 280
	tileH = 124
)

// lift is a card that rises a little under the pointer.
var lift = s.Of(ui.Animate(&ui.Transition{Pose: true, Shadow: true, Animation: ui.Animation{Duration: 140 * time.Millisecond}}),
	s.Hover(s.Y(-2), s.Shadow(s.BoxShadow{Y: 6, Blur: 18, Color: nui.Tok().GlassShadow})))

// tileCard is an item's card. kind adds what the item is (in search
// results, where skills and servers mix).
func (p *page) tileCard(id string, kind bool) {
	k := nui.Tok()
	at := p.item(id)
	it := ui.Untrack(at.Get) // what the catalog says of it; at says how it stands
	// Not one button: it has one in it, which assistive technology would
	// not reach.
	kit.Card().Style(lift, s.Cursor(s.CursorPointer), s.Gap(0), s.NoShrink(true), s.Height(tileH), s.Padding(12, 14)).Label(it.Name).OnClick(func() { p.openDetail(id) }).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			itemIcon(it, 36)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				nameLine(it, nui.FS)
				ui.Text(authorText(it)).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true)).Tooltip(repoText(it))
			})
		})
		sum := it.Summary.In(nui.Lang())
		ui.Text(sum).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.SingleLine(true), s.Margin(8, 0, 0, 0)).Tooltip(sum)
		ui.Spacer()
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			metaLine(it, kind)
			ui.Spacer()
			p.cardButton(at)
		})
	})
}

// authorText is who makes an item: its repository's owner, else its
// vendor, else the host of its page.
func authorText(it client.CatalogItem) string {
	if owner, _, ok := strings.Cut(it.Repo, "/"); ok {
		return owner
	}
	if it.Vendor != "" {
		return it.Vendor
	}
	return repoText(it)
}

// nameLine is an item's name with its Official mark.
func nameLine(it client.CatalogItem, size float32) {
	ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		ui.Text(it.Name).Style(s.FontSize(size), s.FontWeight(650), s.TextColor(nui.Tok().Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(it.Name)
		if it.Official {
			kit.Pill(nui.T("Official"), kit.Done).Tooltip(nui.T("From the vendor of the product it works with"))
		}
	})
}

// metaLine is the stars, then what the item is in mixed results, and the
// tags of a risk and of a licence that forbids commercial use (other
// licence words are the detail's).
func metaLine(it client.CatalogItem, kind bool) {
	k := nui.Tok()
	if it.Stars > 0 {
		ui.Row().Style(s.Gap(3), s.Align(s.Center), s.NoShrink(true)).Tooltip(nui.T("{0} stars on GitHub", it.Stars)).Children(func() {
			ui.Text("★").Style(s.FontSize(nui.FSXs), s.TextColor(k.GoldFG))
			ui.Text(compact(it.Stars)).Style(s.FontSize(nui.FSXs), s.FontWeight(550), s.TextColor(k.Text2), s.SingleLine(true))
		})
	}
	if kind {
		word := nui.T("Skill")
		if it.Kind == "mcp" {
			word = "MCP"
		}
		nui.Chip("", word)
	}
	if it.Risk.En != "" {
		nui.Pill(nui.T("Risk"), nui.ToneWarn).Tooltip(it.Risk.In(nui.Lang()))
	}
	if it.NonCommercial() {
		nui.Pill(nui.T("Non-commercial only"), nui.ToneWarn).Tooltip(licenseWords(it))
	}
}

// cardButton is a card's one button, a store's pill: Install, Update,
// Installing…, Installed, or Unavailable when no program here takes it.
// Install installs at once what oneClick allows, with a toast to undo it,
// and opens the detail for the rest.
func (p *page) cardButton(at *ui.Memo[client.CatalogItem]) {
	state := nui.Pick(p.Page, func(w *client.Workspace) pillState {
		switch it := at.Get(); {
		case p.work.Get()[it.ID] != 0:
			return pillBusy
		case it.Update():
			return pillUpdate
		case it.Installed != "":
			return pillDone
		case len(it.Reach(w)) == 0:
			return pillOff
		}
		return pillInstall
	})
	ui.DynamicOn(state.Get, func(x pillState) {
		installPill(x, func() {
			if it := at.Peek(); x == pillInstall && oneClick(it) {
				p.install(it, true)
			} else {
				p.openDetail(it.ID)
			}
		})
	})
}

// pillState is what a card's pill says.
type pillState int

const (
	pillInstall pillState = iota
	pillUpdate
	pillBusy
	pillDone
	pillOff
)

// pillMinW lines the pills up down a column of cards.
const pillMinW = 76

// installPill is the pill of a state: Install in the accent's tint,
// filled with the accent under the pointer; Update filled; Installing…
// with a spinner and Unavailable muted on the well; Installed a quiet
// check and its word.
func installPill(x pillState, press func()) {
	k := nui.Tok()
	word := s.Of(s.FontSize(nui.FSXs), s.FontWeight(600), s.SingleLine(true), s.NoShrink(true))
	if x == pillDone {
		// A state, not a button turned off (which is dimmed).
		ui.Row().Style(s.Height(24), s.Gap(4), s.NoShrink(true), s.Align(s.Center), s.TextColor(k.GreenFG)).Children(func() {
			nui.Icon("check", nui.FSXs+1)
			ui.Text(nui.T("Installed")).Style(word)
		})
		return
	}
	label, fg, bg := nui.T("Install"), k.AccentInk, k.AccentSoft
	switch x {
	case pillUpdate:
		label, fg, bg = nui.T("Update"), k.AccentFG, k.Accent
	case pillBusy:
		label, fg, bg = nui.T("Installing…"), k.Text2, k.Well
	case pillOff:
		label, fg, bg = nui.T("Unavailable"), k.Text3, k.Well
	}
	b := ui.ButtonBase().Style(s.Height(24), s.MinWidth(pillMinW), s.Padding(0, 12), s.Gap(5), s.Radius(12), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center),
		s.Background(bg), s.TextColor(fg)).Label(label)
	switch x {
	case pillOff:
		b.Disabled(true).Tooltip(nui.T("No agent program here takes it"))
	case pillBusy:
		b.Disabled(true)
	default:
		b.Style(s.Hover(s.Background(k.Accent), s.TextColor(k.AccentFG)), s.Pressed(s.Opacity(.85))).OnClick(press)
	}
	b.Children(func() {
		if x == pillBusy {
			ui.Spinner().Style(s.Width(nui.FSXs), s.Height(nui.FSXs))
		}
		ui.Text(label).Style(word)
	})
}

// compact is a count of stars, short: 950, 8.5k, 12.9k, 344k.
func compact(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 100000:
		s := fmt.Sprintf("%.1fk", float64(n)/1000)
		return strings.Replace(s, ".0k", "k", 1)
	default:
		return fmt.Sprintf("%.0fk", float64(n)/1000)
	}
}

// repoText is where an item comes from: owner/name, or the host of a
// hosted server's page.
func repoText(it client.CatalogItem) string {
	if it.Repo != "" {
		return it.Repo
	}
	s := strings.TrimPrefix(strings.TrimPrefix(it.URL, "https://"), "http://")
	host, _, _ := strings.Cut(s, "/")
	return host
}

// dayText is a date as t's location has it, short: "12月9日" in Chinese,
// "Dec 9" in English, with the year when it is not this one.
func dayText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	same := t.Year() == time.Now().Year()
	if nui.Lang() == "zh" {
		if same {
			return fmt.Sprintf("%d月%d日", int(t.Month()), t.Day())
		}
		return fmt.Sprintf("%d年%d月%d日", t.Year(), int(t.Month()), t.Day())
	}
	if same {
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2, 2006")
}

// pushedTime is when the item's repository was last pushed to.
func pushedTime(it client.CatalogItem) time.Time {
	t, _ := time.ParseInLocation("2006-01-02", it.Pushed, time.Local)
	return t
}
