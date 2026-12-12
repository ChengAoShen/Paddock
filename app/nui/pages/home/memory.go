package home

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

type memoryEditor struct {
	project                client.Project
	content                string
	err                    string
	loading, ready, saving bool
}

func openMemory(p *nui.Page, st *state, project client.Project) {
	edit := &memoryEditor{project: project, loading: true}
	st.memory = edit
	var result *client.ProjectMemory
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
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
			edit.err = nui.ErrText(err)
		} else if result != nil {
			edit.content, edit.ready = result.Content, true
		}
	})
}

func memory(c *ui.Context, p *nui.Page, st *state) {
	edit, open := st.memory, true
	nui.Modal(c, &open, nui.T("Project memory"), 650, func() {
		nui.Note(c, edit.project.Name+" · .paddock/MEMORY.md")
		if edit.loading {
			nui.Loading(c)
		}
		if edit.ready {
			nui.TextAreaBox(c, &edit.content, ".paddock/MEMORY.md").Lines(8, 16).Font(nui.Mono).Disabled(edit.saving)
		}
		if edit.err != "" {
			nui.ErrorText(c, edit.err)
		}
	}, func() {
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			open = false
		}
		if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Disabled(!edit.ready || edit.saving).Clicked() {
			edit.saving, edit.err = true, ""
			content := edit.content
			p.App.DoErr(func(ctx context.Context, src client.Source) error {
				api, ok := src.(client.WorkspaceAPI)
				if !ok {
					return client.ErrUnsupported
				}
				_, err := api.SaveProjectMemory(ctx, edit.project.ID, content)
				return err
			}, func(err error) {
				edit.saving = false
				if err != nil {
					edit.err = nui.ErrText(err)
				} else if st.memory == edit {
					st.memory = nil
				}
			})
		}
	})
	if !open {
		st.memory = nil
	}
}
