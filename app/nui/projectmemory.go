package nui

import (
	"context"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A project's memory (.paddock/MEMORY.md in its folder): what every agent
// of the project reads first. It belongs to the project, so it opens from
// the project's own menu (ProjectMenu: the sidebar's project row, the
// Overview's organization widget), never from a widget alone.

// OpenProjectMemory opens the editor of project's memory over the page,
// reading what it holds now.
func (a *App) OpenProjectMemory(project client.Project) {
	content := ui.NewSignal("")
	ready := ui.NewSignal(false)
	read, save := NewAction(a), NewAction(a)
	read.Busy.Set(true)
	a.OpenDialog(func(open *ui.Signal[bool]) {
		Modal(open, T("Project memory"), 650, func(func()) {
			Note(project.Name + " · .paddock/MEMORY.md")
			ui.Show(read.Busy, func() { Loading() })
			ui.Show(ready, func() {
				TextAreaBox(content, ".paddock/MEMORY.md").Lines(8, 16).Style(style.Font(Mono)).Disabled(save.Busy)
			})
			read.ErrorLine()
			save.ErrorLine()
		}, func(done func()) {
			Btn(T("Cancel"), "", BtnDefault, BtnSm).OnClick(done)
			Btn(T("Save"), "", BtnPrimary, BtnSm).Disabled(func() bool { return !ready.Get() || save.Busy.Get() }).OnClick(func() {
				text := content.Peek()
				save.Run(nodeOp(func(ctx context.Context, api client.WorkspaceAPI) error {
					_, err := api.SaveProjectMemory(ctx, project.ID, text)
					return err
				}), done)
			})
		})
	})
	var result *client.ProjectMemory
	read.Run(nodeOp(func(ctx context.Context, api client.WorkspaceAPI) (err error) {
		result, err = api.ProjectMemory(ctx, project.ID)
		return err
	}), func() {
		if result != nil {
			content.Set(result.Content)
			ready.Set(true)
		}
	})
}

// canMemory: the source keeps project memories and this device may write.
func (a *App) canMemory() bool {
	_, ok := a.Backend().Source().(client.WorkspaceAPI)
	return ok && Can(a.Workspace(), "full")
}

// Note is a small line in the second label color: a card's quiet line.
func Note[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.FontSize(FSSm), style.TextColor(tokens.Text2))
}

// CardTitle is a card's title.
func CardTitle[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.FontSize(FSH2), style.FontWeight(style.Bold), style.TextColor(tokens.Text))
}
