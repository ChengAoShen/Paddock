package deliverview

import (
	"cmp"
	"context"
	"fmt"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"paddock/app/client"
	"paddock/app/nui"
)

type annotationLine struct {
	file, text string
	number     int
	side       byte
}

// annotationDraft is the notes on a review's lines, until they are sent.
type annotationDraft struct {
	notes   *ui.Signal[map[annotationLine]string]
	sending *ui.Signal[bool]
}

func (d *annotationDraft) clear() { d.notes.Set(map[annotationLine]string{}) }

func draftFor(p *nui.Page, key string) *annotationDraft {
	drafts := pageStateOf(p.App).annotations
	if drafts[key] == nil {
		drafts[key] = &annotationDraft{notes: ui.NewSignalFunc(map[annotationLine]string{}, nil), sending: ui.NewSignal(false)}
	}
	return drafts[key]
}

// AnnotationBar sends one message for all draft notes in this review.
func AnnotationBar(p *nui.Page, key, sessionID string, copyFallback bool) {
	draft := draftFor(p, key)
	full := nui.Pick(p, func(w *client.Workspace) bool { return nui.Can(w, "full") })
	copyNotes := func() bool { return sessionID == "" || !full.Get() }
	send := func() {
		message := annotationMessage(draft.notes.Peek())
		if copyNotes() {
			ui.Current().WriteClipboard(message)
			p.App.Toast(nui.T("Annotations copied"))
			return
		}
		draft.sending.Set(true)
		p.App.DoErr(func(ctx context.Context, src client.Source) error {
			return src.Prompt(ctx, sessionID, client.PromptInput{Text: message})
		}, func(err error) {
			draft.sending.Set(false)
			if err == nil {
				draft.clear()
				p.App.Toast(nui.T("Annotations sent"))
			}
		})
	}
	ui.Show(func() bool { return len(draft.notes.Get()) > 0 }, func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			nui.Faint(func() string { return nui.T("{0} annotations", len(draft.notes.Get())) })
			ui.Row().Style(s.Gap(6)).Children(func() {
				nui.Btn(nui.T("Send all to agent"), "", nui.BtnPrimary, nui.BtnSm).
					Disabled(func() bool { return draft.sending.Get() || copyNotes() && !copyFallback }).OnClick(send)
				nui.Btn(nui.T("Clear"), "", nui.BtnDefault, nui.BtnSm).Disabled(draft.sending).OnClick(draft.clear)
			})
		})
	})
}

func annotationMessage(notes map[annotationLine]string) string {
	lines := make([]annotationLine, 0, len(notes))
	for line := range notes {
		lines = append(lines, line)
	}
	sort.Slice(lines, func(i, j int) bool {
		a, b := lines[i], lines[j]
		if a.file != b.file {
			return a.file < b.file
		}
		if a.number != b.number {
			return a.number < b.number
		}
		if a.side != b.side {
			return a.side < b.side
		}
		return a.text < b.text
	})
	var message strings.Builder
	message.WriteString("Review annotations:\n")
	for i, line := range lines {
		if i == 0 || lines[i-1].file != line.file {
			fmt.Fprintf(&message, "\n%s\n", line.file)
		}
		side := "new"
		if line.side == '-' {
			side = "old"
		}
		fmt.Fprintf(&message, "- %s line %d\n  > %s\n  %s\n", side, line.number, line.text, notes[line])
	}
	return message.String()
}

func annotationLines(patch, fallback string) []annotationLine {
	files, err := editor.ParsePatch(patch)
	if err != nil {
		return nil
	}
	var lines []annotationLine
	for _, file := range files {
		for _, hunk := range file.Hunks {
			oldLine, newLine := hunk.OldStart, hunk.NewStart
			for _, text := range hunk.Lines {
				if len(text) == 0 {
					continue
				}
				side := text[0]
				if side == '\\' {
					continue
				}
				path, number := cmp.Or(file.NewName, file.OldName, fallback), newLine
				if side == '-' {
					path, number = cmp.Or(file.OldName, path), oldLine
				}
				if side != '+' {
					oldLine++
				}
				if side != '-' {
					newLine++
				}
				if path != "" {
					lines = append(lines, annotationLine{file: path, text: strings.TrimSuffix(text[1:], "\r"), number: number, side: side})
				}
			}
		}
	}
	return lines
}

// notesPage is how many lines of a patch the line picker shows at once.
const notesPage = 60

// AnnotationPanel adds a paged line picker alongside the regular diff of
// patch.
func AnnotationPanel(p *nui.Page, key, patch, fallback string) {
	draft := draftFor(p, key)
	open := ui.NewSignal(false)
	ui.Column().Children(func() {
		nui.Btn(nui.T("Annotate lines"), "", nui.BtnDefault, nui.BtnSm).Expanded(open).OnClick(func() { open.Set(!open.Peek()) })
		ui.Show(open, func() { draft.lines(p, annotationLines(patch, fallback)) })
	})
}

func (d *annotationDraft) lines(p *nui.Page, lines []annotationLine) {
	if len(lines) == 0 {
		nui.Faint(nui.T("No lines to annotate."))
		return
	}
	page, pages := ui.NewSignal(0), (len(lines)+notesPage-1)/notesPage
	if pages > 1 {
		turn := func(label string, by int) {
			nui.Btn(label, "", nui.BtnDefault, nui.BtnSm).
				Disabled(func() bool { n := page.Get() + by; return n < 0 || n >= pages }).OnClick(func() { page.Set(page.Peek() + by) })
		}
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			turn(nui.T("Previous page"), -1)
			nui.Faint(func() string { return fmt.Sprintf("%d / %d", page.Get()+1, pages) })
			turn(nui.T("Next page"), 1)
		})
	}
	ui.DynamicOn(page.Get, func(n int) {
		start := n * notesPage
		for i, line := range lines[start:min(start+notesPage, len(lines))] {
			if i == 0 || lines[start+i-1].file != line.file {
				nui.Faint(line.file).Style(s.Font(nui.Mono))
			}
			d.line(p, line)
		}
	})
}

func (d *annotationDraft) line(p *nui.Page, line annotationLine) {
	k := nui.Tok()
	note := func() string { return d.notes.Get()[line] }
	lit := s.Background(k.AccentSoft)
	label := fmt.Sprintf("%c%d %s", line.side, line.number, line.text)
	ui.ButtonBase().Style(s.MinHeight(24), s.Padding(2, 6), s.Justify(s.Start), s.Hover(lit), s.When(func() bool { return note() != "" }, lit)).
		Label(label).Disabled(d.sending).Children(func() {
		ui.Text(label).Style(s.Font(nui.Mono), s.FontSize(nui.FSSm), s.TextColor(k.Text), s.Grow(1), s.MinWidth(0))
		nui.ShownLine(note, nil, s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.MaxWidth(100))
	}).OnClick(func() { d.edit(p, line) })
}

// edit opens the note on a line.
func (d *annotationDraft) edit(p *nui.Page, line annotationLine) {
	p.App.OpenDialog(func(open *ui.Signal[bool]) {
		was := d.notes.Peek()[line]
		note := ui.NewSignal(was)
		typed := func() string { return strings.TrimSpace(note.Get()) }
		nui.Modal(open, nui.T("Line annotation"), 460, func(func()) {
			ui.Text(line.text).Style(s.Font(nui.Mono))
			nui.TextBox(note, nui.T("Add a note")).MaxLength(500).AutoFocus()
		}, func(done func()) {
			if was != "" {
				nui.Btn(nui.T("Delete"), "", nui.BtnDanger, nui.BtnMd).OnClick(func() { put(d.notes, line, ""); done() })
				ui.Spacer()
			}
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(nui.T("Save"), "", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool { return typed() == "" }).
				OnClick(func() { put(d.notes, line, typed()); done() })
		})
	})
}
