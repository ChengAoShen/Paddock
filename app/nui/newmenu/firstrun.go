package newmenu

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// FirstTask is the form of a first task, shared by the onboarding step
// "Start your first task" and the empty Overview's start card: the
// programs that can run (a way to add one when none can), a project (open
// or make a folder right there when there is none), a first prompt, Start.
// The state is the page's; Draw each frame.
type FirstTask struct {
	Proj, Prog, Prompt string
	fp                 nui.FolderPicker
	busy               bool
	err                string
	inited             bool
}

// Busy says a start is under way.
func (f *FirstTask) Busy() bool { return f.busy }

// Draw draws the form; started gets the conversation's id once it began.
func (f *FirstTask) Draw(c *ui.Context, p *nui.Page, w *client.Workspace, key string, started func(id string)) {
	f.fp.Dialog(c, p, w)
	progs := Installed(w)
	if !f.inited && w != nil {
		f.inited = true
		f.Proj = DefaultProject(w)
		f.Prog = DefaultMember(w, "").Program
	}
	ui.Column(c.Key(key)).Gap(6).MinWidth(0).Children(func() {
		nui.SectLabel(c, nui.T("Agent program"))
		if len(progs) == 0 {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				nui.Faint(c, nui.T("No agent program is installed and signed in yet.")).Grow(1).MinWidth(0)
				if nui.Btn(c, nui.T("Agent programs"), "", nui.BtnDefault, nui.BtnSm).Shrink(0).Clicked() {
					p.Go("/agents")
				}
			})
		} else {
			var opts []nui.Option
			for _, pr := range progs {
				opts = append(opts, nui.Option{Value: pr.ID, Label: pr.Name, Logo: pr.ID})
			}
			nui.Dropdown(c.Key(key+"-prog"), &f.Prog, opts, nui.DropdownOpts{Field: true})
		}
		nui.SectLabel(c, nui.T("Project"))
		ProjectField(c, p, w, key+"-proj", &f.Proj, &f.fp)
		nui.SectLabel(c, nui.T("Prompt"))
		nui.TextAreaBox(c.Key(key+"-prompt"), &f.Prompt, nui.T("What should the agent do? You can leave it empty")).MinHeight(64)
		if f.err != "" {
			ui.Text(c, f.err).FontSize(nui.FSSm).TextColor(nui.Tok(c).RedFG).Wrap()
		}
		ui.Row(c).Gap(8).MarginTop(4).Children(func() {
			ui.Spacer(c)
			off := f.busy || f.Proj == "" || f.Prog == "" || len(progs) == 0
			if nui.Btn(c, nui.T("Start"), "play", nui.BtnPrimary, nui.BtnMd).Disabled(off).Clicked() {
				f.start(p, started)
			}
		})
	})
}

func (f *FirstTask) start(p *nui.Page, started func(id string)) {
	f.busy, f.err = true, ""
	StartConversation(p.App, f.Proj, f.Prog, strings.TrimSpace(f.Prompt), func(id string, err error) {
		f.busy = false
		if err != nil {
			f.err = nui.ErrText(err)
			return
		}
		started(id)
	})
}
