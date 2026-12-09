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

// tileCard is look A: the name (after its vendor's logo, for an MCP
// server that has one) and tags, where it comes from in small grey, one
// line of description, and the stars with the button under it. kind adds
// what the item is (in search results, where skills and servers mix).
func tileCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem, kind bool) ui.Element {
	k := nui.Tok(c)
	e := card(c, st, it).Width(tileW).Height(tileH).Padding(12, 14)
	return e.Children(func() {
		nameLine(c, it, nui.FS)
		repoLine(c, it).Margin(1, 0, 0, 0)
		ui.Text(c, it.Summary.In(nui.Lang())).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Tooltip(it.Summary.In(nui.Lang())).Margin(6, 0, 0, 0)
		ui.Box(c).Grow(1)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			metaLine(c, it, kind)
			ui.Box(c).Grow(1)
			cardButton(c, p, st, w, it, false)
		})
	})
}

// bandCard is look B: a band tinted by the item's category across the
// top with the name and where it comes from on it, then two lines of
// description, and the stars with the button at the foot.
func bandCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem, tintBy string) ui.Element {
	k := nui.Tok(c)
	tint := hueOf(tintBy)
	e := card(c, st, it).Width(bandW)
	return e.Children(func() {
		a, b := tint.Alpha(.22), tint.Alpha(.05)
		if k.Dark {
			a, b = tint.Alpha(.24), tint.Alpha(.05)
		}
		ui.Column(c).Padding(12, 14, 10, 14).Gap(2).LinearGradient(ui.LinearGradient{From: a, To: b, Angle: 120}).Children(func() {
			nameLine(c, it, nui.FS)
			repoLine(c, it)
		})
		ui.Column(c).Padding(10, 14, 12, 14).Gap(2).Children(func() {
			ui.Text(c, it.Summary.In(nui.Lang())).FontSize(nui.FSSm).TextColor(k.Text2).Lines(2, 2).MinHeight(34).Tooltip(it.Summary.In(nui.Lang()))
			ui.Row(c).Gap(8).Margin(10, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				metaLine(c, it, false)
				ui.Box(c).Grow(1)
				cardButton(c, p, st, w, it, false)
			})
		})
	})
}

// heroCard is look C's first card of a row: as tall as two tiles, on the
// card's own surface with a rim of the accent, the name large, two lines
// of description, when it was updated, its licence and where it goes.
func heroCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem) ui.Element {
	k := nui.Tok(c)
	e := card(c, st, it).Width(heroW).Height(2*tileH+12).Padding(16, 18).BorderColor(k.AccentLine)
	return e.Children(func() {
		nameLine(c, it, nui.FSH2+2)
		repoLine(c, it).Margin(2, 0, 0, 0)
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
			cardButton(c, p, st, w, it, true)
		})
	})
}

// repoLine is where an item comes from, small and grey.
func repoLine(c *ui.Context, it client.CatalogItem) ui.Element {
	return ui.Text(c, repoText(it)).FontSize(nui.FSXs).TextColor(nui.Tok(c).Text3).SingleLine()
}

// tileH is a tile's height, for look C's featured card to match two.
const tileH = 104

// nameLine is an item's name with its Official tag, after its vendor's
// logo for an MCP server whose vendor the app has one of.
func nameLine(c *ui.Context, it client.CatalogItem, size float32) {
	k := nui.Tok(c)
	ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
		if logo := vendorLogo(it); logo != "" {
			nui.Logo(c, logo, it.Vendor, size+2)
		}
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

// cardButton is a card's one button, a store's pill: Install (which
// opens the detail, to see what will happen first), Update, Installing…,
// Installed, or Unavailable when no program here takes it. big is the
// featured card's, a size larger.
func cardButton(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem, big bool) {
	var s pillState
	switch {
	case st.busy[it.ID]:
		s = pillBusy
	case it.Update():
		s = pillUpdate
	case it.Installed != "":
		s = pillDone
	case len(it.Reach(w)) == 0:
		s = pillOff
	}
	if installPill(c, s, big).Clicked() && (s == pillInstall || s == pillUpdate) {
		st.open = it.ID
	}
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
func installPill(c *ui.Context, s pillState, big bool) ui.Element {
	k := nui.Tok(c)
	h, px, fs := float32(24), float32(12), float32(nui.FSXs)
	if big {
		h, px, fs = 30, 16, nui.FSSm
	}
	b := ui.ButtonBase(c).Height(h).MinWidth(pillMinW).Padding(0, px).Gap(5).Radius(h / 2).Shrink(0).Justify(ui.Center).AlignItems(ui.Center)
	label, fg, bg := nui.T("Install"), k.AccentInk, k.AccentSoft
	switch s {
	case pillUpdate:
		label, fg, bg = nui.T("Update"), k.AccentFG, k.Accent
	case pillBusy:
		label, fg, bg = nui.T("Installing…"), k.Text2, k.Well
	case pillDone:
		label, fg, bg = nui.T("Installed"), k.GreenFG, ui.Transparent
	case pillOff:
		label, fg, bg = nui.T("Unavailable"), k.Text3, k.Well
		b.Disabled(true).Tooltip(nui.T("No agent program here takes it"))
	}
	if (s == pillInstall || s == pillUpdate) && (b.Hovered() || b.Pressed()) {
		fg, bg = k.AccentFG, k.Accent
		if b.Pressed() {
			b.Opacity(.85)
		}
	}
	if s == pillBusy || s == pillDone {
		b.Disabled(true)
	}
	b.Background(bg).TextColor(fg).Label(label)
	return b.Children(func() {
		switch s {
		case pillBusy:
			ui.Spinner(c).Size(fs, fs)
		case pillDone:
			nui.Icon(c, "check", fs+1)
		}
		ui.Text(c, label).FontSize(fs).FontWeight(600).SingleLine().Shrink(0)
	})
}

// vendorLogos are the vendors with a logo among the app's, by the
// repository's owner.
var vendorLogos = map[string]string{"openai": "openai", "vercel": "vercel", "vercel-labs": "vercel"}

// vendorLogo is the logo key of an official MCP server's vendor when the
// app ships one, else "": skills have no icon, and a server without its
// vendor's own logo has none rather than a stand-in.
func vendorLogo(it client.CatalogItem) string {
	if it.Kind != "mcp" || !it.Official {
		return ""
	}
	owner, _, _ := strings.Cut(it.Repo, "/")
	return vendorLogos[strings.ToLower(owner)]
}

// hues are the tints of look B's bands: soft, apart from each other.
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
