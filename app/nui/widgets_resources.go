package nui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// Widgets of the resource pages (quotas, routing, agent programs, devices,
// the library), shareable by others: grids of cards, sheets, fields, bars,
// the model picker. The web's class names are noted beside each.

// CardGrid is a grid of cards whose columns follow its width, as CSS's
// repeat(auto-fill, minmax(minW, 1fr)) (.qgrid: 290; .quotagrid: 260, at
// most 4). maxCols 0 sets no most. Give it Children.
func CardGrid(c *ui.Context, minW float32, maxCols int, gap float32) ui.Element {
	return CardGridIn(c, minW, maxCols, gap, 0)
}

// CardGridIn is CardGrid for a grid narrower than its page's content by
// inset (it stands in a card, or beside a side column): its first frame
// then has the right columns too (Room).
func CardGridIn(c *ui.Context, minW float32, maxCols int, gap, inset float32) ui.Element {
	g := ui.Grid(c).Gap(gap)
	// Its width at once (Room): a guess from the window's width drew three
	// columns for a frame where four fit (the sidebar on its rail).
	w := Room(g, fmt.Sprintf("grid/%.0f/%d", minW, maxCols), inset)
	n := 1
	if w > 0 {
		n = int(math.Floor(float64((w + gap) / (minW + gap))))
	}
	if maxCols > 0 && n > maxCols {
		n = maxCols
	}
	if n < 1 {
		n = 1
	}
	return g.Columns(n)
}

// phoneSheetW is the widest window SheetDialog is a sheet from the bottom in.
const phoneSheetW = 500

// SheetDialog is a dialog over the window (treeops.tsx's Modal, .nm-modal):
// a glass sheet with its title and a close button, its body, and a row of
// buttons at its foot (foot may be nil). It shows while *open; Escape or
// a click outside closes it, except the one that brings the window to the
// front, and any with the Busy option; a Locked one has no Close button.
// At a phone's width it is a sheet from the bottom.
func SheetDialog(c *ui.Context, open *bool, title string, width float32, body func(), foot func(), opts ...DialogOpt) ui.Element {
	k := Tok(c)
	locked := dialogOpts(opts).locked
	return GuardDialog(c, open, opts, func(backdrop, panel ui.Element, closed *bool) {
		backdrop.Background(k.Scrim)
		ww, wh := c.Size()
		w := width
		if w > ww-32 {
			w = ww - 32
		}
		panel.Width(w).MaxHeight(wh-80).Radius(RPanel).Clip().Background(k.FrostBG.Over(k.SheetBG)).
			Border(1, k.FrostBorder).Shadow(0, 18, 50, 0, ui.RGBA(0, 0, 0, .25)).Label(title)
		if ww <= phoneSheetW {
			// A phone's width: a sheet from the bottom, as the phone's other
			// panels are, not a dialog in the middle.
			// Its foot stays above what the system draws over the window's
			// bottom: the tab bar, the home indicator, the keyboard.
			PhoneSheet(c, backdrop, panel)
			panel.MaxHeight(wh * .88)
		}
		ui.Row(c).Padding(14, 14, 6, 20).Gap(8).Children(func() {
			ui.Text(c, title).FontSize(FSH2).Bold().TextColor(k.Text).Grow(1).MinWidth(0).SingleLine()
			if !locked && IconBtn(c, "xmark", T("Close"), 12).Clicked() {
				*closed = true
			}
		})
		Scroll(c).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Padding(4, 20-ScrollGutter, 6, 20).Children(body)
		})
		if foot != nil {
			ui.Row(c).Padding(12, 20, 16, 20).Gap(8).Justify(ui.End).Children(foot)
		}
	})
}

// CodeBox is a command or a path to copy (.cmd): monospaced, on the well,
// wrapping anywhere.
func CodeBox(c *ui.Context, text string) ui.Element {
	k := Tok(c)
	return ui.Text(c, text).Font(Mono).FontSize(FSSm).TextColor(k.Text).Background(k.Well).
		Padding(6, 8).Radius(RTab).Selectable()
}

// MonoText is text in the monospaced family (.mono).
func MonoText(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).Font(Mono).TextColor(Tok(c).Text)
}

// TextBox is the pages' text field (.input): 32 high, the field's
// material, the accent's ring when focused. Read Changed and Submitted.
func TextBox(c *ui.Context, value *string, placeholder string) ui.Element {
	k := Tok(c)
	in := ui.TextInput(c, value).Placeholder(placeholder).Label(placeholder).MinHeight(32).Padding(0, 10).
		Radius(RBtn).Background(k.FieldBG).Border(1, k.FieldBorder).FontSize(FS).TextColor(k.Text).PlaceholderColor(k.Text3)
	if in.Focused() {
		in.BorderColor(k.Accent).Shadow(0, 0, 0, 3, k.AccentSoft)
	}
	return in
}

// TextAreaBox is a text area of the field's material (textarea.input).
func TextAreaBox(c *ui.Context, value *string, placeholder string) ui.Element {
	k := Tok(c)
	in := ui.TextArea(c, value).Placeholder(placeholder).Label(placeholder).Padding(8, 10).
		Radius(RBtn).Background(k.FieldBG).Border(1, k.FieldBorder).FontSize(FSSm).TextColor(k.Text).PlaceholderColor(k.Text3)
	if in.Focused() {
		in.BorderColor(k.Accent).Shadow(0, 0, 0, 3, k.AccentSoft)
	}
	return in
}

// FillBar is a progress bar of a height in a color (.prog): frac is 0…1.
func FillBar(c *ui.Context, frac float32, color ui.Color, h float32) ui.Element {
	k := Tok(c)
	frac = max(0, min(1, frac))
	return ui.Row(c).Height(h).Radius(h / 2).Background(k.Track).Clip().Shrink(0).Children(func() {
		if frac > 0 {
			ui.Box(c).WidthPercent(frac * 100).FillHeight().Radius(h / 2).Background(color)
		}
	})
}

// LoadBar is a level of use (ui.tsx's Bar, .bar): the accent, orange from
// 80%, red from 95%. pct is 0…100.
func LoadBar(c *ui.Context, pct float32) ui.Element {
	k := Tok(c)
	col := k.Accent
	switch {
	case pct >= 95:
		col = k.Red
	case pct >= 80:
		col = k.Orange
	}
	return FillBar(c, pct/100, col, 6)
}

// Notice says what a source cannot show (ui.tsx's Notices, .notice).
func Notice(c *ui.Context, text string) ui.Element {
	k := Tok(c)
	return Frost(c, ui.Row(c).AlignItems(ui.Start).Gap(8).Padding(10, 12).Radius(RTile)).TextColor(k.Text2).Children(func() {
		Icon(c, "bolt", 13)
		ui.Text(c, text).FontSize(FSXs).TextColor(k.Text2).Grow(1).MinWidth(0)
	})
}

// GoldChip is a chip in gold (.chip.gold): a new version, a note.
func GoldChip(c *ui.Context, text string) ui.Element {
	k := Tok(c)
	return ui.Row(c).Height(20).Padding(0, 7).Radius(RTag).Background(k.Gold.Alpha(.09)).
		Border(1, k.Gold.Alpha(.45)).Shrink(0).Children(func() {
		ui.Text(c, text).FontSize(FS2xs).FontWeight(500).TextColor(k.GoldFG).SingleLine()
	})
}

// ModelPicker chooses a model of the gateway, or none (ui.tsx's
// ModelPicker): a field showing the choice, opening a searchable list of
// the models, groups first; a typed name not in the list can be used as
// it is. none names the empty choice ("Agent's own default" when "").
// Changed reports a choice.
func ModelPicker(c *ui.Context, value *string, models []client.ModelInfo, none string, width float32) ui.Element {
	return modelPicker(c, value, models, none, width, "", ui.Element{}, nil)
}

// TierModelPicker lists concrete models by provider and positions the popup
// outside the tier rows.
func TierModelPicker(c *ui.Context, value *string, models []client.ModelInfo, label string, rows ui.Element, active *string) ui.Element {
	return modelPicker(c, value, models, T("Automatic"), 220, label, rows, active)
}

func modelPicker(c *ui.Context, value *string, models []client.ModelInfo, none string, width float32, tier string, rows ui.Element, active *string) ui.Element {
	k := Tok(c)
	if none == "" {
		none = T("Agent's own default")
	}
	trig := ui.ButtonBase(c).Height(32).Padding(0, 10).Gap(6).Radius(RBtn).Background(k.FieldBG).
		Border(1, k.FieldBorder).Width(width).Shrink(0).Justify(ui.Start).Label(T("Model"))
	if tier != "" {
		trig.Label(tier + " · " + T("Model"))
	}
	type pick struct {
		open bool
		q    string
	}
	st := ui.Local(trig, "modelpicker", func() pick { return pick{} })
	if active != nil {
		st.open = *active == tier
	}
	if st.open {
		trig.BorderColor(k.Accent).Shadow(0, 0, 0, 3, k.AccentSoft)
	}
	var icon string
	for _, m := range models {
		if m.ID == *value {
			icon = m.Icon
		}
	}
	trig.Children(func() {
		if strings.HasPrefix(*value, "group/") {
			Icon(c, "arrow.triangle.branch", 13).TextColor(k.Text2)
		} else if *value != "" {
			Logo(c, icon, *value, 14)
		}
		label, col := *value, k.Text
		if label == "" {
			label, col = none, k.Text3
		}
		ui.Text(c, label).Font(Mono).FontSize(FSSm).TextColor(col).SingleLine().Grow(1).MinWidth(0)
		Icon(c, "chevron.down", 11).TextColor(k.Text3)
	})
	if trig.Clicked() {
		st.open, st.q = !st.open, ""
		if active != nil && st.open {
			*active = tier
		}
	}
	chosen, changed := *value, false
	ui.PopoverBase(c, trig, &st.open, func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Padding(4).Gap(4).Width(max(width, 260))
		if tier != "" {
			panel.AttachTo(rows, ui.AnchorBottomEnd, ui.AnchorTopEnd).MarginTop(42)
		}
		MenuGlass(c, panel)
		TextBox(c, &st.q, T("Search models")).AutoFocus()
		q := strings.ToLower(strings.TrimSpace(st.q))
		row := func(key, label string, build func()) bool {
			b := ui.ButtonBase(c.Key(key)).MinHeight(28).Padding(0, 8).Gap(6).Radius(6).Justify(ui.Start)
			if active != nil {
				b.Label(tier + " · " + label)
			}
			if key == "m:"+*value {
				b.Background(k.AccentSoft)
			} else if b.Hovered() {
				b.Background(k.Hover)
			}
			b.Children(build)
			return b.Clicked()
		}
		Scroll(c).MaxHeight(260).Children(func() {
			ui.Column(c).Gap(1).Children(func() {
				if row("none", none, func() { ui.Text(c, none).FontSize(FSSm).TextColor(k.Text3) }) {
					chosen, changed = "", true
				}
				exact := false
				headed := 0 // 1: under "Automatic", 2: after it
				lastProvider := ""
				for _, m := range models {
					if q != "" && !strings.Contains(strings.ToLower(m.ID), q) {
						continue
					}
					if strings.ToLower(m.ID) == q {
						exact = true
					}
					// The automatic groups first, under their heading, each
					// with what it picks.
					if tier != "" {
						provider, _, _ := strings.Cut(m.ID, "/")
						if provider != lastProvider {
							lastProvider = provider
							ui.Row(c.Key("provider:"+provider)).Padding(4, 8, 2, 8).Gap(6).AlignItems(ui.Center).Children(func() {
								Logo(c, m.Icon, provider, 13)
								ui.Text(c, provider).FontSize(FSXs).FontWeight(600).TextColor(k.Text2)
							})
						}
					} else if m.Automatic && headed == 0 {
						headed = 1
						ui.Text(c.Key("h:auto"), T("Automatic")).FontSize(FS2xs).FontWeight(600).TextColor(k.Text3).Padding(4, 8, 2, 8)
					} else if !m.Automatic && headed == 1 {
						headed = 2
						ui.Box(c.Key("h:rest")).Height(1).Background(k.Hairline).Margin(3, 6)
					}
					if row("m:"+m.ID, m.ID, func() {
						if m.Group {
							Icon(c, "arrow.triangle.branch", 13).TextColor(k.Text2)
						} else {
							Logo(c, m.Icon, m.ID, 14)
						}
						if m.Hint != "" {
							ui.Column(c).MinWidth(0).Children(func() {
								ui.Text(c, m.ID).Font(Mono).FontSize(FSSm).TextColor(k.Text).SingleLine()
								ui.Text(c, T(m.Hint)).FontSize(FS2xs).TextColor(k.Text3).SingleLine()
							})
							return
						}
						ui.Text(c, m.ID).Font(Mono).FontSize(FSSm).TextColor(k.Text).SingleLine()
					}) {
						chosen, changed = m.ID, true
					}
				}
				if tier == "" && q != "" && !exact {
					typed := strings.TrimSpace(st.q)
					if row("use", "", func() {
						ui.Text(c, T("Use {0}", typed)).FontSize(FSSm).TextColor(k.Text).SingleLine()
					}) {
						chosen, changed = typed, true
					}
				}
			})
		})
	})
	if changed {
		st.open, st.q = false, ""
		if chosen != *value {
			*value = chosen
			trig.SetChanged()
		}
	}
	if active != nil && *active == tier && !st.open {
		*active = ""
	}
	return trig
}

// CheckBox is the pages' checkbox: 16 square, the accent when on.
// Changed reports a flip.
func CheckBox(c *ui.Context, on *bool, label string) ui.Element {
	k := Tok(c)
	b := ui.CheckboxBase(c, on).Size(16, 16).Radius(4).Shrink(0).Center().Label(label)
	if *on {
		b.Background(k.Accent)
	} else {
		b.Background(k.FieldBG).Border(1, k.BtnBorder)
	}
	if b.IsDisabled() {
		b.Opacity(.4)
	}
	return b.Children(func() {
		if *on {
			Icon(c, "check", 12).TextColor(k.AccentFG)
		}
	})
}

// TimeBox is a time of day typed as 24 hours ("03:00"), whatever the
// system's regional hour cycle: ui.TimeInput follows the system's, not the
// app's language, and showed "3:00 AM" in the Chinese UI. It keeps the
// date and location of *tm; Changed reports a new time.
func TimeBox(c *ui.Context, tm *time.Time, label string) ui.Element {
	box := ui.Row(c)
	text := ui.Local(box, "text", func() string { return tm.Format("15:04") })
	var in ui.Element
	box.Children(func() {
		in = TextBox(c, text, "00:00").Label(label).Font(Mono).Width(76)
		if !in.Focused() && *text != tm.Format("15:04") {
			*text = tm.Format("15:04")
		}
		if in.Changed() {
			if h, m, ok := parseClock(*text); ok && (h != tm.Hour() || m != tm.Minute()) {
				y, mo, d := tm.Date()
				*tm = time.Date(y, mo, d, h, m, 0, 0, tm.Location())
				box.SetChanged()
			}
		}
	})
	return box
}

// parseClock reads "3", "03", "3:05", "03:05", "0305" or "3.05".
func parseClock(s string) (h, m int, ok bool) {
	s = strings.TrimSpace(strings.NewReplacer("：", ":", ".", ":").Replace(s))
	hs, ms, colon := strings.Cut(s, ":")
	if !colon && len(s) > 2 {
		hs, ms = s[:len(s)-2], s[len(s)-2:]
	}
	var err error
	if h, err = strconv.Atoi(hs); err != nil || h < 0 || h > 23 {
		return 0, 0, false
	}
	if ms != "" {
		if m, err = strconv.Atoi(ms); err != nil || m < 0 || m > 59 {
			return 0, 0, false
		}
	}
	return h, m, true
}
