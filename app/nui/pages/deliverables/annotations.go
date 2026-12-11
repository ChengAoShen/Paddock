package deliverables

import (
	"context"
	"fmt"
	"sort"
	"strings"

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

type annotationDraft struct {
	notes   map[annotationLine]string
	sending bool
}

func draftFor(p *nui.Page, key string) *annotationDraft {
	drafts := pageStateOf(p.App).annotations
	if drafts[key] == nil {
		drafts[key] = &annotationDraft{notes: map[annotationLine]string{}}
	}
	return drafts[key]
}

// AnnotationBar sends one message for all draft notes in this review.
func AnnotationBar(c *ui.Context, p *nui.Page, key, sessionID string, copyFallback bool) {
	draft := draftFor(p, key)
	if len(draft.notes) == 0 {
		return
	}
	copyNotes := sessionID == "" || !nui.Can(p.Workspace(), "full")
	ui.Column(c).Gap(4).Children(func() {
		nui.Faint(c, nui.T("{0} annotations", len(draft.notes)))
		ui.Row(c).Gap(6).Children(func() {
			if nui.Btn(c, nui.T("Send all to agent"), "", nui.BtnPrimary, nui.BtnSm).Disabled(draft.sending || (copyNotes && !copyFallback)).Clicked() {
				message := annotationMessage(draft.notes)
				if copyNotes {
					c.Services().WriteClipboard(message)
					p.App.Toast(nui.T("Annotations copied"))
				} else {
					draft.sending = true
					p.App.DoErr(func(ctx context.Context, s client.Source) error {
						return s.Prompt(ctx, sessionID, client.PromptInput{Text: message})
					}, func(err error) {
						draft.sending = false
						if err == nil {
							clear(draft.notes)
							p.App.Toast(nui.T("Annotations sent"))
						}
					})
				}
			}
			if nui.Btn(c, nui.T("Clear"), "", nui.BtnDefault, nui.BtnSm).Disabled(draft.sending).Clicked() {
				clear(draft.notes)
			}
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

type annotationPanel struct {
	open, editing bool
	page          int
	selected      annotationLine
	note          string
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
				path, number := nonEmptyStr(file.NewName, file.OldName, fallback), newLine
				if side == '-' {
					path, number = nonEmptyStr(file.OldName, path), oldLine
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

// AnnotationPanel adds a paged line picker alongside the regular diff.
func AnnotationPanel(c *ui.Context, p *nui.Page, key, patch, fallback string) {
	ui.Column(c).Children(func() { annotationPanelBody(c, p, key, patch, fallback) })
}

func annotationPanelBody(c *ui.Context, p *nui.Page, key, patch, fallback string) {
	draft := draftFor(p, key)
	anchor := ui.Box(c).Size(0, 0)
	panel := ui.Local(anchor, "annotate", func() annotationPanel { return annotationPanel{} })
	if nui.Btn(c, nui.T("Annotate lines"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
		panel.open = !panel.open
	}
	if !panel.open {
		return
	}
	lines := annotationLines(patch, fallback)
	if len(lines) == 0 {
		nui.Faint(c, nui.T("No lines to annotate."))
		return
	}
	const pageSize = 60
	pages := (len(lines) + pageSize - 1) / pageSize
	panel.page = min(panel.page, pages-1)
	if pages > 1 {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if nui.Btn(c, nui.T("Previous page"), "", nui.BtnDefault, nui.BtnSm).Disabled(panel.page == 0).Clicked() {
				panel.page--
			}
			nui.Faint(c, fmt.Sprintf("%d / %d", panel.page+1, pages))
			if nui.Btn(c, nui.T("Next page"), "", nui.BtnDefault, nui.BtnSm).Disabled(panel.page+1 == pages).Clicked() {
				panel.page++
			}
		})
	}
	k := nui.Tok(c)
	start := panel.page * pageSize
	for i, line := range lines[start:min(start+pageSize, len(lines))] {
		if i == 0 || lines[start+i-1].file != line.file {
			nui.Faint(c, line.file).Font(nui.Mono).Wrap()
		}
		label := fmt.Sprintf("%c%d %s", line.side, line.number, line.text)
		row := ui.ButtonBase(c.Key(start+i)).MinHeight(24).Padding(2, 6).Justify(ui.Start).Label(label).Disabled(draft.sending)
		if row.Hovered() || draft.notes[line] != "" {
			row.Background(k.AccentSoft)
		}
		row.Children(func() {
			ui.Text(c, label).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).Wrap().Grow(1).MinWidth(0)
			if note := draft.notes[line]; note != "" {
				nui.Faint(c, note).SingleLine().MaxWidth(100)
			}
		})
		if row.Clicked() {
			panel.selected, panel.note, panel.editing = line, draft.notes[line], true
		}
	}
	if !panel.editing {
		return
	}
	nui.Modal(c, &panel.editing, nui.T("Line annotation"), 460, func() {
		ui.Text(c, panel.selected.text).Font(nui.Mono).Wrap()
		nui.TextBox(c, &panel.note, nui.T("Add a note")).AutoFocus().MaxLength(500)
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			panel.editing = false
		}
		ui.Spacer(c)
		if draft.notes[panel.selected] != "" && nui.Btn(c, nui.T("Delete"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			delete(draft.notes, panel.selected)
			panel.editing = false
		}
		note := strings.TrimSpace(panel.note)
		if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnMd).Disabled(note == "").Clicked() {
			draft.notes[panel.selected] = note
			panel.editing = false
		}
	})
}
