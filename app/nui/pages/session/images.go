package session

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// imageRunEnd returns the end of consecutive finished, image-focused calls.
func imageRunEnd(items []client.Item, start int, anchored map[string]bool, hidden hiddenSet) int {
	i := start
	for ; i < len(items); i++ {
		it := &items[i]
		tc := it.Tool
		if hidden.has(i) || anchored[it.ID] || it.Kind != "tool" || tc == nil || it.Approval != "" ||
			consultTool(it) || tc.Status != "completed" || len(tc.Images) == 0 || edits(tc) ||
			(tc.Kind != "read" && strings.TrimSpace(tc.Output) != "") {
			break
		}
	}
	return i
}

// imageRefs keeps the first occurrence of each hash in display order.
func imageRefs(run []*client.Item, images []client.Attachment) []string {
	seen := map[string]bool{}
	var refs []string
	add := func(images []client.Attachment) {
		for _, im := range images {
			ref := imageRef(im)
			key := ref
			if im.Hash != "" {
				key = "att:" + im.Hash
			}
			if ref != "" && !seen[key] {
				seen[key] = true
				refs = append(refs, ref)
			}
		}
	}
	add(images)
	for _, it := range run {
		add(it.Tool.Images)
	}
	return refs
}

func imageRunTitle(run []*client.Item, count int) string {
	one, many := "Showed 1 image", "Showed {0} images"
	allRead := true
	for _, it := range run {
		allRead = allRead && it.Tool.Kind == "read"
	}
	if allRead {
		one, many = "Read 1 image", "Read {0} images"
	}
	if count == 1 {
		return nui.T(one)
	}
	return nui.T(many, count)
}

// imageRunCard is a run of calls that showed images: one card with its
// gallery, whose head opens it to the calls.
func (cv *convo) imageRunCard(key string) {
	k := nui.Tok()
	run := cv.runOf(key)
	refs := ui.NewMemoFunc(func() []string { return imageRefs(run.Get(), nil) }, slices.Equal[[]string])
	title := ui.NewMemo(func() string { return imageRunTitle(run.Get(), len(refs.Get())) })
	open := cv.opened(key)
	card().Children(func() {
		ui.ButtonBase().Style(s.Height(rowHeight(cv.p, 36)), s.Padding(0, 12), s.Gap(8), s.Justify(s.Start)).Expanded(open).Label(title).OnClick(func() { cv.toggle(key) }).Children(func() {
			nui.Icon("image", 15).Style(s.TextColor(k.Text3))
			ui.Text(title).Style(s.FontSize(nui.FSSm), s.FontWeight(500), s.TextColor(k.Text))
			ui.Spacer()
			chevron("chevron.down", 14, 180, open)
		})
		ui.Column().Style(s.Padding(0, 12, 12, 12)).Children(func() { cv.thumbs(key, refs) })
	})
}

// thumbs shows a compact, wrapping gallery. Opening an image can browse the
// whole gallery, including images behind the overflow tile.
func (cv *convo) thumbs(key string, refs *ui.Memo[[]string]) {
	k := nui.Tok()
	const size = 76
	const limit = 6
	moreKey := key + "\x00moreImages"
	shown := func() []string {
		l := refs.Get()
		if len(l) > limit && !cv.st.open.Has(moreKey) {
			return l[:limit-1]
		}
		return l
	}
	tile := s.Of(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(8), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(k.Hairline))
	more := func() int { return len(refs.Get()) - len(shown()) }
	ui.Show(func() bool { return len(refs.Get()) > 0 }, func() {
		ui.Row().Style(s.Gap(8), s.GapY(8), s.Wrap(true)).Children(func() {
			ui.For(shown, func(ref string) string { return ref }, func(ref string) {
				ui.ButtonBase().Style(tile).Label(nui.T("Image")).Tooltip(nui.T("Open larger")).
					OnClick(func() { cv.st.viewer.Show(ref) }).Children(func() { picView(cv.p, ref, size, size) })
			})
			ui.Show(func() bool { return more() > 0 }, func() {
				ui.ButtonBase().Style(tile, s.Background(k.Well), s.Align(s.Center), s.Justify(s.Center)).Label(func() string { return nui.T("Show {0} more images", more()) }).
					OnClick(func() { cv.toggle(moreKey) }).Children(func() {
					ui.Text(func() string { return nui.T("+{0}", more()) }).Style(s.TextColor(k.Text2))
				})
			})
		})
	})
}
