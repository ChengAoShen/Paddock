package library

// The catalog's cards, in the three looks the owner chooses from (Look):
// a compact tile with the icon at the left (tileCard), a taller card
// under a band tinted by category (bandCard), and a featured card at the
// head of each row (heroCard) followed by tiles. Every card opens the
// item's detail; its one button installs, says it is installed, or
// updates.

import (
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The cards' widths.
const (
	tileW = 300
	bandW = 236
	heroW = 384
)

// card is a card's frame, the same in every look: the frost material,
// the cards' radius, lifting a little under the pointer; it opens the
// item's detail.
func card(c *ui.Context, st *state, it client.CatalogItem) ui.Element {
	k := nui.Tok(c)
	e := nui.Card(c).Shrink(0).Cursor(ui.CursorPointer).Label(it.Name)
	lift := e.Animate("lift", b2f(e.Hovered()), 140*time.Millisecond)
	e.Translate(0, -2*lift)
	if e.Hovered() {
		e.Shadow(0, 6, 18, 0, k.GlassShadow)
	}
	if e.Clicked() {
		st.open = it.ID
	}
	return e
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// tileCard is look A: the icon at the left; the name and its tags, one
// line of description, and the stars with the button under it. kind adds
// what the item is (in search results, where skills and servers mix).
func tileCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem, kind bool) ui.Element {
	k := nui.Tok(c)
	e := card(c, st, it).Width(tileW).Height(tileH).Padding(12, 14, 12, 12)
	return e.Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
			itemIcon(c, it, 40)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				nameLine(c, it, nui.FS)
				ui.Text(c, it.Summary.In(nui.Lang())).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Tooltip(it.Summary.In(nui.Lang()))
			})
		})
		ui.Row(c).Gap(8).Margin(10, 0, 0, 52).AlignItems(ui.Center).Children(func() {
			metaLine(c, it, kind)
			ui.Box(c).Grow(1)
			cardButton(c, p, st, w, it)
		})
	})
}

// bandCard is look B: a band tinted by the item's category across the
// top with the icon on it, then the name, one line of description, and
// the stars with the button at the foot.
func bandCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem, tintBy string) ui.Element {
	k := nui.Tok(c)
	tint := hueOf(tintBy)
	e := card(c, st, it).Width(bandW)
	return e.Children(func() {
		band := ui.Row(c).Height(64).Padding(0, 14).AlignItems(ui.Center).Gap(8)
		a, b := tint.Alpha(.30), tint.Alpha(.08)
		if k.Dark {
			a, b = tint.Alpha(.26), tint.Alpha(.06)
		}
		band.LinearGradient(ui.LinearGradient{From: a, To: b, Angle: 120}).Children(func() {
			// On a tile of the sheet's color, so the icon's own tint
			// stands off the band.
			ui.Box(c).Radius(13).Background(k.SheetBG).Shrink(0).Children(func() { itemIcon(c, it, 40) })
			ui.Box(c).Grow(1)
			if it.NonCommercial() {
				nui.Pill(c, nui.T("Non-commercial only"), nui.ToneWarn).Tooltip(licenseWords(it))
			}
			if it.Official {
				officialTag(c)
			}
		})
		ui.Column(c).Padding(10, 14, 12, 14).Gap(2).Children(func() {
			ui.Text(c, it.Name).FontSize(nui.FS).FontWeight(650).TextColor(k.Text).SingleLine().Tooltip(it.Name)
			ui.Text(c, it.Summary.In(nui.Lang())).FontSize(nui.FSSm).TextColor(k.Text2).Lines(2, 2).MinHeight(34).Tooltip(it.Summary.In(nui.Lang()))
			ui.Row(c).Gap(8).Margin(10, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				stars(c, it)
				ui.Box(c).Grow(1)
				cardButton(c, p, st, w, it)
			})
		})
	})
}

// heroCard is look C's first card of a row: as tall as two tiles, the
// icon large, two lines of description, what it needs and where it goes.
func heroCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem) ui.Element {
	k := nui.Tok(c)
	tint := hueOf(it.Category)
	e := card(c, st, it).Width(heroW).Height(2*tileH+12).Padding(16, 18)
	a := tint.Alpha(.16)
	if k.Dark {
		a = tint.Alpha(.24)
	}
	e.LinearGradient(ui.LinearGradient{From: a, To: ui.Transparent, Angle: 160, End: .7})
	return e.Children(func() {
		ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
			itemIcon(c, it, 52)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				nameLine(c, it, nui.FSH2+2)
				ui.Text(c, repoText(it)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
			})
		})
		ui.Text(c, it.Summary.In(nui.Lang())).FontSize(nui.FS).TextColor(k.Text2).Lines(2, 2).Margin(12, 0, 0, 0)
		ui.Box(c).Grow(1)
		if t := pushedTime(it); !t.IsZero() {
			nui.Faint(c, nui.T("Updated {0}", dayText(t))+" · "+licenseWords(it)).SingleLine().Margin(0, 0, 4, 0)
		}
		if line := reachSummary(w, it); line != "" {
			nui.Faint(c, line).SingleLine().Tooltip(line).Margin(0, 0, 8, 0)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			metaLine(c, it, false)
			ui.Box(c).Grow(1)
			cardButton(c, p, st, w, it)
		})
	})
}

// tileH is a tile's height, for look C's featured card to match two.
const tileH = 104

// nameLine is an item's name with its Official tag.
func nameLine(c *ui.Context, it client.CatalogItem, size float32) {
	k := nui.Tok(c)
	ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
		ui.Text(c, it.Name).FontSize(size).FontWeight(650).TextColor(k.Text).SingleLine().Shrink(1).Tooltip(it.Name)
		if it.Official {
			officialTag(c)
		}
	})
}

func officialTag(c *ui.Context) ui.Element {
	return nui.Pill(c, nui.T("Official"), nui.ToneAccent).Tooltip(nui.T("From the vendor of the product it works with"))
}

// metaLine is the stars, then a tag for a licence that limits use, or
// for what the item is in mixed results.
func metaLine(c *ui.Context, it client.CatalogItem, kind bool) {
	stars(c, it)
	if kind {
		if it.Kind == "mcp" {
			nui.Chip(c, "", "MCP")
		} else {
			nui.Chip(c, "", nui.T("Skill"))
		}
	}
	if it.NonCommercial() {
		nui.Pill(c, nui.T("Non-commercial only"), nui.ToneWarn).Tooltip(licenseWords(it))
	}
}

// stars is an item's GitHub stars, short.
func stars(c *ui.Context, it client.CatalogItem) {
	k := nui.Tok(c)
	if it.Stars > 0 {
		ui.Row(c).Gap(3).AlignItems(ui.Center).Shrink(0).Tooltip(nui.T("{0} stars on GitHub", it.Stars)).Children(func() {
			ui.Text(c, "★").FontSize(nui.FSXs).TextColor(k.GoldFG)
			ui.Text(c, compact(it.Stars)).FontSize(nui.FSXs).FontWeight(550).TextColor(k.Text2).SingleLine()
		})
	}
}

// cardButton is a card's one button: Install (which opens the detail, to
// see what will happen first), Installed, Update, or the work under way.
func cardButton(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem) {
	k := nui.Tok(c)
	switch {
	case st.busy[it.ID]:
		ui.Row(c).Height(24).Gap(6).Padding(0, 4).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Spinner(c).Size(11, 11)
			ui.Text(c, nui.T("Installing…")).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine()
		})
	case it.Update():
		if nui.Btn(c, nui.T("Update"), "", nui.BtnPrimary, nui.BtnXs).Clicked() {
			st.open = it.ID
		}
	case it.Installed != "":
		ui.Row(c).Height(24).Gap(4).Padding(0, 4).AlignItems(ui.Center).Shrink(0).TextColor(k.GreenFG).Children(func() {
			nui.Icon(c, "check", 12)
			ui.Text(c, nui.T("Installed")).FontSize(nui.FSXs).FontWeight(550).SingleLine()
		})
	case len(it.Reach(w)) == 0:
		nui.Btn(c, nui.T("Install"), "", nui.BtnDefault, nui.BtnXs).Disabled(true).Tooltip(nui.T("No agent program here takes it"))
	default:
		if nui.Btn(c, nui.T("Install"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
			st.open = it.ID
		}
	}
}

// vendorLogos are the vendors with a mark among the app's logos, by the
// repository's owner.
var vendorLogos = map[string]string{"anthropics": "claude", "openai": "openai", "vercel": "vercel", "vercel-labs": "vercel"}

// itemIcon is an item's icon: its vendor's mark when the app has it,
// else the owner's initial on a tile tinted by the owner.
func itemIcon(c *ui.Context, it client.CatalogItem, size float32) {
	owner, _, _ := strings.Cut(it.Repo, "/")
	if owner == "" {
		owner = it.Name
	}
	if logo, ok := vendorLogos[strings.ToLower(owner)]; ok && it.Official {
		nui.Mark(c, logo, it.Vendor, size)
		return
	}
	k := nui.Tok(c)
	h := hueOf(strings.ToLower(owner))
	bg, fg := h.Alpha(.16), h.Mix(ui.RGB(0, 0, 0), .35)
	if k.Dark {
		bg, fg = h.Alpha(.28), h.Mix(ui.RGB(255, 255, 255), .45)
	}
	letter := strings.ToUpper(string([]rune(owner)[:1]))
	ui.Box(c).Size(size, size).Shrink(0).Radius(size*0.28).Background(bg).Border(1, h.Alpha(.22)).Center().Children(func() {
		ui.Text(c, letter).FontSize(size * 0.44).FontWeight(700).TextColor(fg)
	}).Label(owner)
}

// hues are the tints of icons and bands: soft, apart from each other.
var hues = []ui.Color{
	ui.Hex("#3b82f6"), ui.Hex("#8b5cf6"), ui.Hex("#ec4899"), ui.Hex("#f97316"),
	ui.Hex("#14b8a6"), ui.Hex("#22c55e"), ui.Hex("#eab308"), ui.Hex("#06b6d4"),
	ui.Hex("#6366f1"), ui.Hex("#ef4444"),
}

func hueOf(s string) ui.Color {
	h := fnv.New32a()
	h.Write([]byte(s))
	return hues[h.Sum32()%uint32(len(hues))]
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

// dayText is a date as t's location has it, short: "12月9日" in Chinese, "Dec 9" in English, with
// the year when it is not this one.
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

// reachSummary says in a line which programs here it would reach.
func reachSummary(w *client.Workspace, it client.CatalogItem) string {
	r := it.Reach(w)
	if len(r) == 0 {
		return nui.T("No agent program here takes it")
	}
	names := make([]string, len(r))
	for i, p := range r {
		names[i] = p.Name
	}
	if len(names) > 3 {
		return nui.T("For {0} and {1} more", strings.Join(names[:3], nui.T(", ")), len(names)-3)
	}
	return nui.T("For {0}", strings.Join(names, nui.T(", ")))
}
