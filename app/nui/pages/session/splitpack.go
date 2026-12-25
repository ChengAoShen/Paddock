package session

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

var spaces = regexp.MustCompile(`\s+`)

// packView is a line's context pack, editable: its excerpts (removable, more
// added from the conversation), its decisions, files and open questions.
func (lc *lineCard) packView(d *client.SessionDetail) {
	k := nui.Tok()
	edit := func(fn func(pk *client.ContextPack)) {
		lc.pack.Update(func(pk client.ContextPack) client.ContextPack { fn(&pk); return pk })
	}
	kit.Well(ui.Column().Style(s.Gap(6), s.Padding(8, 12, 12, 12)), nui.RTile).Children(func() {
		sect(nui.T("Excerpts"))
		type excerpt struct {
			client.Excerpt
			i int
		}
		ui.For(func() []excerpt {
			var l []excerpt
			for i, e := range lc.pack.Get().Excerpts {
				l = append(l, excerpt{e, i})
			}
			return l
		}, func(e excerpt) string { return fmt.Sprint(e.i, e.Item) }, func(e excerpt) {
			ui.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
				nui.Icon("quote", 12).Style(s.TextColor(k.Text3), s.MarginTop(1), s.AlignSelf(s.Start))
				role := nui.T("Note")
				switch e.Role {
				case "user":
					role = nui.T("You")
				case "agent":
					role = nui.T("Agent")
				}
				ui.RichText(func() {
					ui.Text(role+"  ").Style(s.FontWeight(600), s.TextColor(k.Text))
					ui.Text(e.Text).Style(s.TextColor(k.Text2))
				}).Style(s.FontSize(nui.FSSm), s.LineHeight(1.45), s.Grow(1), s.Shrink(1))
				nui.IconBtn("xmark", nui.T("Remove"), 11).OnClick(func() {
					edit(func(pk *client.ContextPack) { pk.Excerpts = slices.Delete(slices.Clone(pk.Excerpts), e.i, e.i+1) })
				})
			})
		})
		ui.Show(func() bool { return len(lc.pack.Get().Excerpts) == 0 }, func() {
			nui.Faint(nui.T("No excerpts. The line starts from its goal."))
		})
		addable := ui.NewMemoFunc(func() []nui.Option { return excerptsLeft(d.Items, lc.pack.Get().Excerpts) }, slices.Equal[[]nui.Option])
		ui.Show(func() bool { return len(addable.Get()) > 0 }, func() {
			nui.Dropdown("", addable, nui.DropdownOpts{Small: true, Placeholder: nui.T("Add an excerpt…")}, func(id string) {
				for _, it := range d.Items {
					if it.ID == id {
						text := []rune(it.Text)
						edit(func(pk *client.ContextPack) {
							pk.Excerpts = append(slices.Clone(pk.Excerpts), client.Excerpt{Item: it.ID, Role: it.Kind, Text: string(text[:min(len(text), 280)])})
						})
					}
				}
			})
		})
		list := func(title, add string, mono bool, of func(pk *client.ContextPack) *[]string) {
			listEdit(title, add, mono, func() []string { pk := lc.pack.Get(); return *of(&pk) }, func(l []string) { edit(func(pk *client.ContextPack) { *of(pk) = l }) })
		}
		list(nui.T("Decisions and constraints"), nui.T("Add a decision…"), false, func(pk *client.ContextPack) *[]string { return &pk.Decisions })
		list(nui.T("Files"), nui.T("Add a file…"), true, func(pk *client.ContextPack) *[]string { return &pk.Files })
		list(nui.T("Open questions"), nui.T("Add a question…"), false, func(pk *client.ContextPack) *[]string { return &pk.Open })
	})
}

// excerptsLeft are the messages of items not among a pack's excerpts, to
// choose from.
func excerptsLeft(items []client.Item, have []client.Excerpt) []nui.Option {
	var out []nui.Option
	for _, it := range items {
		if (it.Kind != "user" && it.Kind != "agent") || it.Text == "" || slices.ContainsFunc(have, func(e client.Excerpt) bool { return e.Item == it.ID }) {
			continue
		}
		label := []rune(spaces.ReplaceAllString(it.Text, " "))
		text := string(label[:min(len(label), 70)])
		if it.Kind == "user" {
			text = nui.T("You") + ": " + text
		}
		out = append(out, nui.Option{Value: it.ID, Label: text})
	}
	return out
}

func sect(s string) {
	ui.Text(s).Style(style.FontSize(nui.FSXs), style.FontWeight(600), style.TextColor(nui.Tok().Text3), style.Padding(4, 0, 0, 0))
}

// listEdit is a list of short texts, each removable, and a field adding one
// with Enter.
func listEdit(title, placeholder string, mono bool, list func() []string, set func([]string)) {
	k := nui.Tok()
	look := s.Of(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.Grow(1), s.Shrink(1))
	if mono {
		look = s.Of(look, s.Font(nui.Mono), s.FontSize(nui.FSXs))
	}
	type entry struct {
		text string
		i    int
	}
	sect(title)
	ui.For(func() []entry {
		var l []entry
		for i, t := range list() {
			l = append(l, entry{t, i})
		}
		return l
	}, func(e entry) int { return e.i }, func(e entry) {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(e.text).Style(look)
			nui.IconBtn("xmark", nui.T("Remove"), 11).OnClick(func() { set(slices.Delete(slices.Clone(list()), e.i, e.i+1)) })
		})
	})
	add := ui.NewSignal("")
	nui.TextBox(add, placeholder).OnSubmit(func() {
		if t := strings.TrimSpace(add.Peek()); t != "" {
			set(append(slices.Clone(list()), t))
			add.Set("")
		}
	}).Style(s.FontSize(nui.FSSm)).Label(placeholder)
}
