package nui

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A project's memory (.paddock/MEMORY.md in its folder): what every agent
// of the project reads first. It belongs to the project, so it opens from
// the project's own menu (ProjectMenu: the sidebar's project row, the
// Overview's organization widget), never from a widget alone.

// memoryEditor is the open editor of one project's memory.
type memoryEditor struct {
	project                client.Project
	content                string
	err                    string
	loading, ready, saving bool
}

// OpenProjectMemory opens the editor of project's memory over the page,
// reading what it holds now.
func (a *App) OpenProjectMemory(project client.Project) {
	edit := &memoryEditor{project: project, loading: true}
	a.memory = edit
	var result *client.ProjectMemory
	a.DoErr(func(ctx context.Context, src client.Source) error {
		api, ok := src.(client.WorkspaceAPI)
		if !ok {
			return client.ErrUnsupported
		}
		var err error
		result, err = api.ProjectMemory(ctx, project.ID)
		return err
	}, func(err error) {
		edit.loading = false
		if err != nil {
			edit.err = ErrText(err)
		} else if result != nil {
			edit.content, edit.ready = result.Content, true
		}
	})
}

// canMemory: the source keeps project memories and this device may write.
func (a *App) canMemory() bool {
	_, ok := a.Backend().Source().(client.WorkspaceAPI)
	return ok && Can(a.Workspace(), "full")
}

// memoryOverlay is the editor while one is open.
func (a *App) memoryOverlay(c *ui.Context) {
	edit := a.memory
	if edit == nil {
		return
	}
	open := true
	Modal(c, &open, T("Project memory"), 650, func() {
		Note(c, edit.project.Name+" · .paddock/MEMORY.md")
		if edit.loading {
			Loading(c)
		}
		if edit.ready {
			TextAreaBox(c, &edit.content, ".paddock/MEMORY.md").Lines(8, 16).Font(Mono).Disabled(edit.saving)
		}
		if edit.err != "" {
			ErrorText(c, edit.err)
		}
	}, func() {
		ui.Spacer(c)
		if Btn(c, T("Cancel"), "", BtnDefault, BtnSm).Clicked() {
			open = false
		}
		if Btn(c, T("Save"), "", BtnPrimary, BtnSm).Disabled(!edit.ready || edit.saving).Clicked() {
			edit.saving, edit.err = true, ""
			content := edit.content
			a.DoErr(func(ctx context.Context, src client.Source) error {
				api, ok := src.(client.WorkspaceAPI)
				if !ok {
					return client.ErrUnsupported
				}
				_, err := api.SaveProjectMemory(ctx, edit.project.ID, content)
				return err
			}, func(err error) {
				edit.saving = false
				if err != nil {
					edit.err = ErrText(err)
				} else if a.memory == edit {
					a.memory = nil
				}
			})
		}
	})
	if !open && a.memory == edit {
		a.memory = nil
	}
}

// Note is a small line in the second label color: a card's quiet line.
func Note(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(FSSm).TextColor(Tok(c).Text2)
}

// CardTitle is a card's title.
func CardTitle(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(FSH2).Bold().TextColor(Tok(c).Text)
}
