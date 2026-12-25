package session

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/approvals"
)

// toolState is a tool call's state as a dot's: done, error, waiting,
// running.
func toolState(status string) string {
	return callState(&client.ToolCall{Status: status})
}

// callState is toolState of a call, which is "ended" when it never told
// its end and is over all the same (client.ToolCall.Ended): a neutral dot,
// neither done nor still waiting.
func callState(tc *client.ToolCall) string {
	if tc.Ended != "" {
		return "ended"
	}
	status := tc.Status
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

// tdot is a call's state.
func tdot(state func() string) ui.Element {
	k := nui.Tok()
	look := map[string]struct {
		col   s.Color
		label string
	}{"done": {k.Green, "Done"}, "error": {k.Red, "Error"}, "waiting": {k.Orange, "Waiting"}, "ended": {k.Text3, "Ended"}, "running": {k.Accent, "Running"}}
	return kit.Fill(ui.Box().Style(s.Width(7), s.Height(7), s.NoShrink(true)), func() s.Color { return look[state()].col }, 4).Tooltip(func() string { return nui.T(look[state()].label) })
}

// card is a tool card's material (.toolcard).
func card() ui.Element {
	return kit.Frost(ui.Column(), nui.RTile)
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
func pre(p *nui.Page, text *ui.Memo[string], col s.Color) {
	ui.Column().Style(s.Gap(2)).Children(func() {
		kit.Well(nui.Scroll().Style(s.MaxHeight(320)), nui.RBtn).Children(func() {
			ui.Text(func() string { return strings.TrimRight(text.Get(), "\n") }).Style(s.Font(nui.Mono), s.FontSize(11.5), s.LineHeight(1.5), s.TextColor(col), s.Padding(8, 10)).PreserveSpaces()
		})
		ui.Row().Style(s.Justify(s.End)).Children(func() { copyBtn(p, text.Peek) })
	})
}

// copyBtn is a block's small Copy, in the line under it (over the block it
// lay on the end of the block's first line).
func copyBtn(p *nui.Page, text func() string) {
	k := nui.Tok()
	nui.Frost(ui.ButtonBase()).Style(s.Height(22), s.Padding(0, 8), s.Radius(6), s.NoShrink(true), s.Hover(s.Background(k.Hover))).Label(nui.T("Copy")).
		OnClick(func() { copyText(p, text()) }).Children(func() {
		ui.Text(nui.T("Copy")).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text2))
	})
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

// toolItem is a tool call's card (.toolcard) as an item of the conversation.
func (cv *convo) toolItem(it *ui.Memo[*client.Item], height float32, imagesInRun bool) {
	id := ui.Untrack(it.Get).ID
	last := &client.ToolCall{}
	tc := func() *client.ToolCall {
		if t := it.Get().Tool; t != nil {
			last = t
		}
		return last
	}
	cv.toolRow(id, tc, func() float64 { return it.Get().Duration }, height, imagesInRun)
}

// toolRow is what a tool card holds: the row of the call (height high; key
// is where its open state is kept, dur its time in seconds) and, once it is
// open, its input, diff and output; the images of its result show either
// way. A sub-agent's steps are drawn with it too. It follows the call: an
// output growing does not close it nor move what is read in it.
func (cv *convo) toolRow(key string, call func() *client.ToolCall, dur func() float64, height float32, imagesInRun bool) {
	k := nui.Tok()
	open := cv.opened(key)
	text := func(fn func(tc *client.ToolCall) string) *ui.Memo[string] {
		return ui.NewMemo(func() string { return fn(call()) })
	}
	title := text(func(tc *client.ToolCall) string { return toolTitle(cv.dir(), cv.home(), tc) })
	whole := text(func(tc *client.ToolCall) string { return tc.Title })
	// Where: from the session's directory, and not when the title has said
	// it.
	loc := text(func(tc *client.ToolCall) string {
		if l := relPath(cv.dir(), tc.Locations); !strings.HasSuffix(tc.Title, l) {
			return l
		}
		return ""
	})
	path := text(func(tc *client.ToolCall) string {
		if len(tc.Locations) > 0 {
			return tc.Locations[0]
		}
		return ""
	})
	input, diff, output := text(func(tc *client.ToolCall) string { return tc.Input }), text(func(tc *client.ToolCall) string { return tc.Diff }), text(func(tc *client.ToolCall) string { return tc.Output })
	kind, status := text(func(tc *client.ToolCall) string { return tc.Kind }), text(callState)
	ui.ButtonBase().Style(s.Height(height), s.Padding(0, 12), s.Gap(8), s.Justify(s.Start), s.MinWidth(0)).Expanded(open).Label(whole).Tooltip(func() string {
		if title.Get() != whole.Get() {
			return whole.Get()
		}
		return ""
	}).OnClick(func() { cv.toggle(key) }).Children(func() {
		nui.Icon(func() string { return iconOr(toolIcon, kind.Get(), "wrench") }, 15).Style(s.TextColor(k.Text3))
		ui.Text(title).Style(s.FontSize(nui.FSSm), s.FontWeight(500), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1))
		ui.Show(func() bool { return loc.Get() != "" }, func() {
			ui.Text(loc).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.Shrink(2), s.MaxWidth(260)).TruncateMiddle().Tooltip(path)
		})
		ui.Spacer()
		cv.apMarkView(key) // approvalmarks.go
		nui.ShownLine(func() string {
			if d := dur(); d > 0 {
				return nui.DurationText(d)
			}
			return ""
		}, nil, s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.NoShrink(true))
		tdot(status.Get)
		chevron("chevron.down", 14, 180, open)
	})
	some := func(m *ui.Memo[string]) func() bool { return func() bool { return m.Get() != "" } }
	ui.Show(open, func() {
		ui.Column().Style(s.Padding(0, 12, 12, 12), s.Gap(8)).Children(func() {
			files := ui.NewMemoFunc(func() []string {
				if tc := call(); edits(tc) {
					return tc.Locations[:min(3, len(tc.Locations))]
				}
				return nil
			}, slices.Equal[[]string])
			ui.For(files, func(l string) string { return l }, func(l string) {
				ui.ButtonBase().Style(s.Padding(2, 6), s.Radius(nui.RBtn), s.AlignSelf(s.Start), s.MinWidth(0), s.Hover(s.Background(k.Hover))).Label(nui.T("Show in Changes")).Tooltip(l).
					OnClick(func() { cv.openInChanges(l) }).Children(func() {
					ui.Text(l).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(k.AccentInk), s.SingleLine(true)).TruncateMiddle()
				})
			})
			ui.Show(some(input), func() { pre(cv.p, input, k.Text) })
			ui.Show(some(diff), func() { cv.diffBlock(key+"\x00diff", diff, path) })
			ui.Show(some(output), func() {
				ui.Show(func() bool { return kind.Get() == "switch_mode" }, func() {
					// ExitPlanMode's plan is Markdown.
					kit.Well(ui.Column().Style(s.Padding(8, 10)), nui.RBtn).Children(func() { markdown.View(output, cv.st.mdSoft) })
				}, func() { pre(cv.p, output, k.Text2) })
			})
		})
	})
	// A running tool shows where its output is without being opened.
	ui.Show(func() bool { return !open() && call().Status == "in_progress" && output.Get() != "" }, func() {
		ui.Column().Style(s.Padding(0, 12, 12, 12)).Children(func() {
			pre(cv.p, ui.NewMemo(func() string { return tail(output.Get(), 6) }), k.Text2)
		})
	})
	// The images of its result show whether it is open or not.
	if !imagesInRun {
		images := ui.NewMemoFunc(func() []string { return imageRefs(nil, call().Images) }, slices.Equal[[]string])
		ui.Show(func() bool { return len(images.Get()) > 0 }, func() {
			ui.Column().Style(s.Padding(0, 12, 12, 12)).Children(func() { cv.thumbs(key, images) })
		})
	}
}

// diffBlock is a diff with Copy, its first lines and "Show all N lines"
// (opened in place, kept in the folds under key); of path, when known, whose
// Changes can show the rest.
func (cv *convo) diffBlock(key string, diff, path *ui.Memo[string]) {
	all := cv.opened(key)
	n := ui.NewMemo(func() int { return strings.Count(strings.TrimSuffix(diff.Get(), "\n"), "\n") + 1 })
	type look struct {
		diff string
		max  int
	}
	small := func(label func() string, do func()) func() {
		return func() { nui.Btn(label, "", nui.BtnGhost, nui.BtnXs).OnClick(do) }
	}
	ui.Column().Style(s.Gap(4)).Children(func() {
		ui.DynamicOn(func() look {
			if all() {
				return look{diff.Get(), diffCap}
			}
			return look{diff.Get(), diffHead}
		}, func(l look) { approvals.Diff(l.diff, l.max) })
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return n.Get() > diffCap && all() }, small(func() string { return nui.T("Open in Changes") }, func() { cv.openInChanges(path.Peek()) }), func() {
				ui.Show(all, small(func() string { return nui.T("Show less") }, func() { cv.toggle(key) }), func() {
					ui.Show(func() bool { return n.Get() > diffHead }, small(func() string { return nui.T("Show all {0} lines", n.Get()) }, func() { cv.toggle(key) }))
				})
			})
			ui.Spacer()
			copyBtn(cv.p, diff.Peek)
		})
	})
}
