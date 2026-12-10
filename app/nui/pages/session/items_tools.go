package session

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/approvals"
)

// toolState is a tool call's state as a dot's: done, error, waiting,
// running.
func toolState(status string) string {
	switch status {
	case "completed":
		return "done"
	case "failed":
		return "error"
	case "pending":
		return "waiting"
	}
	return "running"
}

func tdot(c *ui.Context, state string) ui.Element {
	k := nui.Tok(c)
	col := k.Accent
	label := "Running"
	switch state {
	case "done":
		col, label = k.Green, "Done"
	case "error":
		col, label = k.Red, "Error"
	case "waiting":
		col, label = k.Orange, "Waiting"
	}
	return nui.Dot(c, col, 7).Tooltip(nui.T(label))
}

// card is a tool card's material (.toolcard).
func card(c *ui.Context) ui.Element {
	k := nui.Tok(c)
	return ui.Column(c).Radius(nui.RTile).Background(k.FrostBG).Border(1, k.FrostBorder)
}

// toolCard is a tool call (.toolcard): its title and target, its time and
// state; it opens to its input, diff and output.
func toolCard(c *ui.Context, p *nui.Page, st *state, it *client.Item) {
	card(c).Children(func() { toolRow(c, p, st, it.ID, it.Tool, it.Duration, 36) })
}

// toolRow is what a tool card holds: the row of the call (height high; key
// is where its open state is kept, dur its time in seconds) and, once it is
// open, its input, diff and output; the images of its result show either
// way. A sub-agent's steps are drawn with it too.
func toolRow(c *ui.Context, p *nui.Page, st *state, key string, tc *client.ToolCall, dur float64, height float32) {
	k := nui.Tok(c)
	open := st.open[key]
	title := toolTitle(st.dir, tc)
	h := ui.ButtonBase(c).Height(height).Padding(0, 12).Gap(8).Justify(ui.Start).MinWidth(0).Expanded(open).Label(tc.Title)
	if title != tc.Title {
		h.Tooltip(tc.Title)
	}
	if h.Clicked() {
		toggle(st, key)
	}
	h.Children(func() {
		nui.Icon(c, iconOr(toolIcon, tc.Kind, "wrench"), 15).TextColor(k.Text3)
		ui.Text(c, title).FontSize(nui.FSSm).FontWeight(500).TextColor(k.Text).SingleLine().Shrink(1)
		// Where: from the session's directory, and not when the title has
		// said it.
		if loc := relPath(st.dir, tc.Locations); loc != "" && !strings.HasSuffix(tc.Title, loc) {
			ui.Text(c, loc).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().TruncateMiddle().
				Shrink(2).MaxWidth(260).Tooltip(tc.Locations[0])
		}
		ui.Spacer(c)
		apMarkView(c, st, key) // approvalmarks.go
		if dur > 0 {
			ui.Text(c, nui.DurationText(dur)).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
		}
		tdot(c, toolState(tc.Status))
		ui.Box(c).TextColor(k.Text3).Rotate(h.Animate("chev", b2f(open)*180, 150e6)).Children(func() { nui.Icon(c, "chevron.down", 14) })
	})
	if open {
		ui.Column(c).Padding(0, 12, 12, 12).Gap(8).Children(func() {
			if edits(tc) {
				for i, l := range tc.Locations {
					if i == 3 {
						break
					}
					path := l
					b := ui.ButtonBase(c.Key(i)).Padding(2, 6).Radius(nui.RBtn).AlignSelf(ui.Start).MinWidth(0).Label(nui.T("Show in Changes")).Tooltip(l)
					if b.Hovered() {
						b.Background(k.Hover)
					}
					if b.Clicked() {
						openInChanges(p, st, path)
					}
					b.Children(func() {
						ui.Text(c, l).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.AccentInk).SingleLine().TruncateMiddle()
					})
				}
			}
			if tc.Input != "" {
				pre(c, p, tc.Input, k.Text)
			}
			if tc.Diff != "" {
				path := ""
				if len(tc.Locations) > 0 {
					path = tc.Locations[0]
				}
				diffBlock(c, p, st, key+"\x00diff", tc.Diff, path)
			}
			switch {
			case tc.Output == "":
			case tc.Kind == "switch_mode":
				// ExitPlanMode's plan is Markdown.
				ui.Column(c).Padding(8, 10).Radius(nui.RBtn).Background(k.Well).Children(func() { markdown.View(c, tc.Output, &st.mdSoft) })
			default:
				pre(c, p, tc.Output, k.Text2)
			}
		})
	} else if tc.Status == "in_progress" && tc.Output != "" {
		// A running tool shows where its output is without being opened.
		ui.Column(c).Padding(0, 12, 12, 12).Children(func() { pre(c, p, tail(tc.Output, 6), k.Text2) })
	}
	// The images of its result show whether it is open or not.
	if len(tc.Images) > 0 {
		ui.Column(c).Padding(0, 12, 12, 12).Children(func() { thumbs(c, p, st, tc.Images) })
	}
}

// thumbs are images the agent showed, in a message or a tool's result:
// small, as a user's are; a click opens one larger (imageDialog).
func thumbs(c *ui.Context, p *nui.Page, st *state, images []client.Attachment) {
	k := nui.Tok(c)
	ui.Row(c).Gap(8).Wrap().Children(func() {
		for i, im := range images {
			ref := imageRef(im)
			b := ui.ButtonBase(c.Key(i)).MaxWidth(220).Radius(10).Clip().Border(1, k.Hairline).Label(nui.T("Image")).Tooltip(nui.T("Open larger"))
			if b.Clicked() {
				st.zoom = ref
			}
			b.Children(func() { picView(c, p, ref, 220, 140) })
		}
	})
}

// imageDialog is the image opened from the conversation, whole.
func imageDialog(c *ui.Context, p *nui.Page, st *state) {
	k := nui.Tok(c)
	open := true
	nui.Modal(c, &open, nui.T("Image"), 960, func() {
		pic := pictureOf(p, st.zoom)
		if pic.bmp == nil {
			picView(c, p, st.zoom, 0, 240)
			return
		}
		ui.Column(c).AlignItems(ui.Center).Children(func() {
			e := ui.Image(c, pic.bmp).Fit(ui.Contain).Radius(8).Border(1, k.Hairline).MaxWidthPercent(100)
			if w, h := ui.ImageSize(pic.bmp); w > 0 && h > 0 {
				e.AspectRatio(w / h).Width(w)
			}
		})
	}, nil)
	if !open {
		st.zoom = ""
	}
}

// tail is the last n lines of s.
func tail(s string, n int) string {
	s = strings.TrimRight(s, "\n")
	for i := len(s); n > 0; n-- {
		if i = strings.LastIndexByte(s[:i], '\n'); i < 0 {
			return s
		}
		if n == 1 {
			return s[i+1:]
		}
	}
	return s
}

// pre is a tool's input or output (.toolcard .body pre): monospaced in a
// well, 320 high at most.
func pre(c *ui.Context, p *nui.Page, s string, col ui.Color) {
	k := nui.Tok(c)
	ui.Column(c).Gap(2).Children(func() {
		nui.Scroll(c).MaxHeight(320).Radius(nui.RBtn).Background(k.Well).Children(func() {
			ui.Text(c, strings.TrimRight(s, "\n")).Font(nui.Mono).FontSize(11.5).LineHeight(1.5).TextColor(col).Padding(8, 10).PreserveSpaces()
		})
		ui.Row(c).Justify(ui.End).Children(func() { copyBtn(c, p, s) })
	})
}

// copyBtn is a block's small Copy, in the line under it (over the block
// it lay on the end of the block's first line).
func copyBtn(c *ui.Context, p *nui.Page, text string) {
	k := nui.Tok(c)
	b := nui.Frost(c, ui.ButtonBase(c)).Height(22).Padding(0, 8).Radius(6).Shrink(0).Label(nui.T("Copy"))
	if b.Hovered() {
		b.Background(k.Hover)
	}
	if b.Clicked() {
		copyText(c, p, text)
	}
	b.Children(func() { ui.Text(c, nui.T("Copy")).FontSize(nui.FSXs).TextColor(k.Text2) })
}

// edits is a tool call that changed files, whose paths open in Changes.
func edits(tc *client.ToolCall) bool {
	return tc.Diff != "" || tc.Kind == "edit" || tc.Kind == "delete" || tc.Kind == "move"
}

// Diffs show their first diffHead lines in a tool card, all of them (to
// diffCap, the list's rows stay few) on request; past that, Changes has
// the file.
const (
	diffHead = 40
	diffCap  = 3000
)

// diffBlock is a diff with Copy, its first lines and "Show all N lines"
// (opened in place, kept in st.open under key); of path, when known, whose
// Changes can show the rest.
func diffBlock(c *ui.Context, p *nui.Page, st *state, key, diff, path string) {
	n := strings.Count(strings.TrimSuffix(diff, "\n"), "\n") + 1
	all := st.open[key]
	max := diffHead
	if all {
		max = diffCap
	}
	ui.Column(c).Gap(4).Children(func() {
		approvals.Diff(c, diff, max)
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			switch {
			case n > diffCap && all:
				if nui.Btn(c, nui.T("Open in Changes"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
					openInChanges(p, st, path)
				}
			case n > diffHead && !all:
				if nui.Btn(c, nui.T("Show all {0} lines", n), "", nui.BtnGhost, nui.BtnXs).Clicked() {
					toggle(st, key)
				}
			case all:
				if nui.Btn(c, nui.T("Show less"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
					toggle(st, key)
				}
			}
			ui.Spacer(c)
			copyBtn(c, p, diff)
		})
	})
}
