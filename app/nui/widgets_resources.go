package nui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// Widgets of the resource pages (quotas, routing, agent programs, devices,
// the library), shareable by others: grids of cards, sheets, fields, bars,
// the model picker. The web's class names are noted beside each.

// CardGrid is a grid of cards whose columns follow its width, as CSS's
// repeat(auto-fill, minmax(minW, 1fr)) (.qgrid: 290; .quotagrid: 260, at
// most 4). maxCols 0 sets no most; with one, room is the grid's width as
// the page knows it before the grid is laid out (its first frame), followed.
// Give it Children.
func CardGrid(minW float32, maxCols int, gap float32, room ...func() float32) ui.Element {
	g := ui.Box().Style(s.Gap(gap), s.Columns(s.RepeatAutoFill(s.Fr(1).Min(minW))))
	if maxCols > 0 {
		// Wider than its most columns need, they share the room.
		size := g.Size()
		width := func() float32 {
			w := size.Get().Width
			if w == 0 && len(room) > 0 {
				w = room[0]() // the first frame
			}
			return w
		}
		most := func() bool { return width() >= float32(maxCols+1)*(minW+gap)-gap }
		g.Style(s.When(most, s.Columns(s.Repeat(maxCols, s.Fr(1)))))
	}
	return g
}

// FillBar is a progress bar of a height in a color (.prog): frac, 0…1, is a
// number or a func() float64; the color may be followed too.
func FillBar[F ui.FloatValue, C s.ColorValue](frac F, color C, h float32) ui.Element {
	at := func() float64 { return 0 }
	switch f := any(frac).(type) {
	case func() float64:
		at = f
	case interface{ Get() float64 }:
		at = f.Get
	case float32:
		at = func() float64 { return float64(f) }
	case float64:
		at = func() float64 { return f }
	case int:
		at = func() float64 { return float64(f) }
	}
	part := func() float64 { return max(0, min(1, at())) }
	return ui.Row().Style(s.Height(h), s.Radius(h/2), s.Background(tokens.Track), s.Overflow(s.Clip), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Width(func() s.Length { return s.Percent(float32(part() * 100)) }), s.Height(s.Fill), s.Radius(h/2), s.Background(color))
	})
}

// LoadBar is a level of use (ui.tsx's Bar, .bar): the accent, orange from
// 80%, red from 95%. pct gives 0…100.
func LoadBar(pct func() float64) ui.Element {
	return FillBar(func() float64 { return pct() / 100 }, func() s.Color {
		switch p := pct(); {
		case p >= 95:
			return tokens.Red
		case p >= 80:
			return tokens.Orange
		}
		return tokens.Accent
	}, 6)
}

// Notice says what a source cannot show (ui.tsx's Notices, .notice).
func Notice[V ui.StringValue](text V) ui.Element {
	k := Tok()
	return Frost(ui.Row().Style(s.Align(s.Start), s.Gap(8), s.Padding(10, 12), s.Radius(RTile))).Style(s.TextColor(k.Text2)).Children(func() {
		Icon("bolt", 13)
		ui.Text(text).Style(s.FontSize(FSXs), s.TextColor(k.Text2), s.Grow(1), s.MinWidth(0))
	})
}

// GoldChip is a chip in gold (.chip.gold): a new version, a note.
func GoldChip[V ui.StringValue](text V) ui.Element {
	k := Tok()
	return ui.Row().Style(s.Height(20), s.Padding(0, 7), s.Radius(RTag), s.Background(k.Gold.Alpha(.09)), s.BorderWidth(1), s.BorderColor(k.Gold.Alpha(.45)), s.NoShrink(true)).Children(func() {
		ui.Text(text).Style(s.FontSize(FS2xs), s.FontWeight(500), s.TextColor(k.GoldFG), s.SingleLine(true))
	})
}

// ModelPicker chooses a model of the gateway, or none (ui.tsx's
// ModelPicker): a field showing the choice, opening a searchable list of
// the models, groups first; a typed name not in the list can be used as
// it is. none names the empty choice ("Agent's own default" when ""). set
// runs with the model chosen (nil: value is a *ui.Signal[string]).
func ModelPicker[V ui.StringValue, L ui.ListValue[client.ModelInfo]](value V, models L, none string, width float32, set func(string)) ui.Element {
	if own, ok := any(value).(*ui.Signal[string]); ok && set == nil {
		set = own.Set
	}
	return modelPicker(StringOf(value), ListOf[client.ModelInfo](models), none, width, "", ui.Element{}, nil, ui.Element{}, set)
}

// ModelPickerRow is ModelPicker on a phone: row opens the list, on a sheet.
func ModelPickerRow[L ui.ListValue[client.ModelInfo]](row ui.Element, value func() string, models L, set func(string)) ui.Element {
	return modelPicker(value, ListOf[client.ModelInfo](models), "", 0, "", ui.Element{}, nil, row, set)
}

// TierModelPicker lists concrete models by provider, and shows its list
// under rows, the tiers', not over them. label names the tier, and opened,
// one for all the tiers, holds the one whose list was opened last.
func TierModelPicker[V ui.StringValue, L ui.ListValue[client.ModelInfo]](value V, models L, label string, rows ui.Element, opened *ui.Signal[string], set func(string)) ui.Element {
	return modelPicker(StringOf(value), ListOf[client.ModelInfo](models), T("Automatic"), 220, label, rows, opened, ui.Element{}, set)
}

// modelRow is a row of the models' list: a heading (Head), or a model.
type modelRow struct {
	client.ModelInfo
	Head string // "none", "use", "auto", "rest", or "provider"
}

func (r modelRow) key() string { return r.Head + ":" + r.ID }

func modelRows(models []client.ModelInfo, query string, tiers bool) []modelRow {
	q := strings.ToLower(strings.TrimSpace(query))
	rows := []modelRow{{Head: "none"}}
	exact, headed, last := false, 0, "" // headed: 1 under "Automatic", 2 after it
	for _, m := range models {
		if q != "" && !strings.Contains(strings.ToLower(m.ID), q) {
			continue
		}
		exact = exact || strings.ToLower(m.ID) == q
		// The automatic groups first, under their heading, each with what
		// it picks.
		if tiers {
			if provider, _, _ := strings.Cut(m.ID, "/"); provider != last {
				last = provider
				rows = append(rows, modelRow{Head: "provider", ModelInfo: client.ModelInfo{ID: provider, Icon: m.Icon}})
			}
		} else if m.Automatic && headed == 0 {
			headed = 1
			rows = append(rows, modelRow{Head: "auto"})
		} else if !m.Automatic && headed == 1 {
			headed = 2
			rows = append(rows, modelRow{Head: "rest"})
		}
		rows = append(rows, modelRow{ModelInfo: m})
	}
	if !tiers && q != "" && !exact {
		rows = append(rows, modelRow{Head: "use", ModelInfo: client.ModelInfo{ID: strings.TrimSpace(query)}})
	}
	return rows
}

func modelPicker(get func() string, models func() []client.ModelInfo, none string, width float32, tier string, under ui.Element, opened *ui.Signal[string], trig ui.Element, set func(string)) ui.Element {
	k := Tok()
	if none == "" {
		none = T("Agent's own default")
	}
	label := T("Model")
	if tier != "" {
		label = tier + " · " + label
	}
	mono := s.Of(s.Font(Mono), s.SingleLine(true))
	pick := searchPick{Trig: trig, Label: label, Width: width, Least: 260, Hint: T("Search models"), Face: func() {
		ui.DynamicOn(func() [2]string {
			v, icon := get(), ""
			for _, m := range models() {
				if m.ID == v {
					icon = m.Icon
				}
			}
			return [2]string{v, icon}
		}, func(v [2]string) {
			text, col := v[0], k.Text
			switch {
			case strings.HasPrefix(v[0], "group/"):
				Icon("arrow.triangle.branch", 13).Style(s.TextColor(k.Text2))
			case v[0] != "":
				Logo(v[1], v[0], 14)
			default:
				text, col = none, k.Text3
			}
			ui.Text(text).Style(mono, s.FontSize(FSSm), s.TextColor(col), s.Grow(1), s.MinWidth(0))
		})
	}, Rows: func(q *ui.Signal[string], done func()) {
		choose := func(id string) func() {
			return func() {
				done()
				set(id)
			}
		}
		ui.For(func() []modelRow { return modelRows(models(), q.Get(), tier != "") }, modelRow.key, func(r modelRow) {
			switch r.Head {
			case "none":
				b := pickRow(func() bool { return false }, choose("")).Children(func() { ui.Text(none).Style(s.TextColor(k.Text3)) })
				if tier != "" {
					b.Label(tier + " · " + none)
				}
			case "use":
				pickRow(func() bool { return false }, choose(r.ID)).Children(func() { ui.Text(T("Use {0}", r.ID)).Style(s.SingleLine(true)) })
			case "auto":
				ui.Text(T("Automatic")).Style(s.FontSize(FS2xs), s.FontWeight(600), s.TextColor(k.Text3), s.Padding(4, 8, 2, 8))
			case "rest":
				ui.Box().Style(s.Height(1), s.NoShrink(true), s.Background(k.Hairline), s.Margin(3, 6))
			case "provider":
				ui.Row().Style(s.Padding(4, 8, 2, 8), s.Gap(6), s.Align(s.Center)).Children(func() {
					Logo(r.Icon, r.ID, 13)
					ui.Text(r.ID).Style(s.FontSize(FSXs), s.FontWeight(600), s.TextColor(k.Text2))
				})
			default:
				b := pickRow(func() bool { return get() == r.ID }, choose(r.ID)).Children(func() {
					if r.Group {
						Icon("arrow.triangle.branch", 13).Style(s.TextColor(k.Text2))
					} else {
						Logo(r.Icon, r.ID, 14)
					}
					ui.Column().Style(s.MinWidth(0)).Children(func() {
						ui.Text(r.ID).Style(mono)
						if r.Hint != "" {
							ui.Text(T(r.Hint)).Style(s.FontSize(FS2xs), s.TextColor(k.Text3), s.SingleLine(true))
						}
					})
				})
				if tier != "" {
					b.Label(tier + " · " + r.ID)
				}
			}
		})
	}}
	if tier != "" {
		pick.Anchor, pick.Place = under, ui.Placement{Align: s.End, Offset: 42}
		// The tiers' lists hang from the rows together, so a press on another
		// tier is not one outside: opening one closes the others.
		pick.Open = ui.NewSignal(false)
		ui.Watch(pick.Open.Get, func(on, _ bool) {
			if on {
				opened.Set(tier)
			} else if opened.Peek() == tier {
				opened.Set("")
			}
		})
		ui.Watch(opened.Get, func(v, _ string) {
			if v != tier {
				pick.Open.Set(false)
			}
		})
	}
	return pick.draw()
}
