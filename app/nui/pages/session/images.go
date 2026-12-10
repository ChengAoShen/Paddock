package session

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// imageRunEnd returns the end of consecutive finished, image-focused calls.
func imageRunEnd(items []client.Item, start int, anchored map[string]bool, hidden map[int]bool) int {
	i := start
	for ; i < len(items); i++ {
		it := &items[i]
		tc := it.Tool
		if hidden[i] || anchored[it.ID] || it.Kind != "tool" || tc == nil || it.Approval != "" ||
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

func imageRunCard(c *ui.Context, p *nui.Page, st *state, key string, run []*client.Item) {
	k := nui.Tok(c)
	refs := imageRefs(run, nil)
	title := imageRunTitle(run, len(refs))
	card(c).Children(func() {
		open := st.open[key]
		h := ui.ButtonBase(c).Height(rowHeight(p, 36)).Padding(0, 12).Gap(8).Justify(ui.Start).Expanded(open).Label(title)
		if h.Clicked() {
			toggle(st, key)
		}
		h.Children(func() {
			nui.Icon(c, "image", 15).TextColor(k.Text3)
			ui.Text(c, title).FontSize(nui.FSSm).FontWeight(500).TextColor(k.Text)
			ui.Spacer(c)
			ui.Box(c).TextColor(k.Text3).Rotate(h.Animate("chev", b2f(open)*180, 150e6)).Children(func() { nui.Icon(c, "chevron.down", 14) })
		})
		ui.Column(c).Padding(0, 12, 12, 12).Children(func() { thumbs(c, p, st, key, refs) })
	})
}

// thumbs shows a compact, wrapping gallery. Opening an image can browse
// the whole gallery, including images behind the overflow tile.
func thumbs(c *ui.Context, p *nui.Page, st *state, key string, refs []string) {
	k := nui.Tok(c)
	const size = 76
	const limit = 6
	moreKey := key + "\x00moreImages"
	n := len(refs)
	if n > limit && !st.open[moreKey] {
		n = limit - 1
	}
	ui.Row(c).Gap(8).GapY(8).Wrap().Children(func() {
		for i, ref := range refs[:n] {
			b := ui.ButtonBase(c.Key(i)).Size(size, size).Shrink(0).Radius(8).Clip().Border(1, k.Hairline).
				Label(nui.T("Image")).Tooltip(nui.T("Open larger"))
			if b.Clicked() {
				st.zoom, st.zoomRefs, st.zoomIndex = ref, refs, i
			}
			b.Children(func() { picView(c, p, ref, size, size) })
		}
		if n < len(refs) {
			b := ui.ButtonBase(c).Size(size, size).Shrink(0).Radius(8).Background(k.Well).
				Border(1, k.Hairline).Center().Label(nui.T("Show {0} more images", len(refs)-n))
			if b.Clicked() {
				toggle(st, moreKey)
			}
			b.Children(func() { ui.Text(c, nui.T("+{0}", len(refs)-n)).TextColor(k.Text2) })
		}
	})
}

// imageDialog is the image opened from the conversation, whole.
func imageDialog(c *ui.Context, p *nui.Page, st *state) {
	k := nui.Tok(c)
	open := true
	move := func(delta int) {
		next := st.zoomIndex + delta
		if next >= 0 && next < len(st.zoomRefs) {
			st.zoomIndex, st.zoom = next, st.zoomRefs[next]
		}
	}
	var foot func()
	if len(st.zoomRefs) > 1 {
		foot = func() {
			if nui.Btn(c, nui.T("Previous image"), "", nui.BtnGhost, nui.BtnSm).Height(rowHeight(p, 36)).Disabled(st.zoomIndex == 0).Clicked() {
				move(-1)
			}
			ui.Spacer(c)
			if nui.Btn(c, nui.T("Next image"), "", nui.BtnGhost, nui.BtnSm).Height(rowHeight(p, 36)).Disabled(st.zoomIndex == len(st.zoomRefs)-1).Clicked() {
				move(1)
			}
		}
	}
	nui.Modal(c, &open, nui.T("Image"), 960, func() {
		if len(st.zoomRefs) > 1 {
			if c.Shortcut(0, ui.KeyLeft) {
				move(-1)
			}
			if c.Shortcut(0, ui.KeyRight) {
				move(1)
			}
		}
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
	}, foot)
	if !open {
		st.zoom, st.zoomRefs, st.zoomIndex = "", nil, 0
	}
}
