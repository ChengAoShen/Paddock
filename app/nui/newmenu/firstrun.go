package newmenu

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// FirstTask is the form of a first task, onboarding's step "Start your
// first task": the programs that can run (a way to add one when none can),
// a project (open or make a folder right there when there is none), a
// first prompt, Start. The page keeps it (NewFirstTask) and draws it once.
type FirstTask struct {
	p                  *nui.Page
	proj, prog, prompt *ui.Signal[string] // proj and prog: "" the defaults
	busy               *ui.Signal[bool]
	err                *ui.Signal[string]
}

// NewFirstTask makes an empty form.
func NewFirstTask(p *nui.Page) *FirstTask {
	return &FirstTask{p: p, proj: ui.NewSignal(""), prog: ui.NewSignal(""), prompt: ui.NewSignal(""), busy: ui.NewSignal(false), err: ui.NewSignal("")}
}

// Busy says, followed, whether a start is under way.
func (f *FirstTask) Busy() bool { return f.busy.Get() }

func (f *FirstTask) project() string {
	if v := f.proj.Get(); v != "" {
		return v
	}
	return DefaultProject(f.p.Workspace())
}

func (f *FirstTask) program() string {
	if v := f.prog.Get(); v != "" {
		return v
	}
	return firstProgram(f.p.Workspace())
}

// Draw draws the form; started gets the conversation's id once it began.
func (f *FirstTask) Draw(started func(id string)) {
	p := f.p
	set := func(dir string) { f.proj.Set(dir) }
	np := newNewProject(p, set)
	progs := nui.PickList(p, Installed)
	none := func() bool { return len(progs.Get()) == 0 }
	ui.Column().Style(s.Gap(6), s.MinWidth(0)).Children(func() {
		nui.SectLabel(nui.T("Agent program"))
		ui.Show(none, func() {
			noProgram(p)
		}, func() {
			nui.Dropdown(f.program, func() []nui.Option { return programOptions(progs.Get()) }, nui.DropdownOpts{Field: true}, func(v string) { f.prog.Set(v) })
		})
		nui.SectLabel(nui.T("Project"))
		ProjectField(p, f.project, np, set)
		nui.SectLabel(nui.T("Prompt"))
		nui.TextAreaBox(f.prompt, nui.T("What should the agent do? You can leave it empty")).Style(s.MinHeight(64))
		errLine(f.err)
		startRow(func() bool { return f.busy.Get() || np.busy.Get() || f.project() == "" || f.program() == "" || none() }, func() { f.start(started) })
	})
}

func (f *FirstTask) start(started func(id string)) {
	f.busy.Set(true)
	f.err.Set("")
	StartConversation(f.p.App, f.project(), f.program(), strings.TrimSpace(f.prompt.Peek()), func(id string, err error) {
		f.busy.Set(false)
		if err != nil {
			f.err.Set(nui.ErrText(err))
			return
		}
		started(id)
	})
}

// noProgram says that nothing can run yet, and where to change that.
func noProgram(p *nui.Page) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		nui.Faint(nui.T("No agent program is installed and signed in yet.")).Style(s.Grow(1), s.MinWidth(0))
		nui.Btn(nui.T("Agent programs"), "", nui.BtnDefault, nui.BtnSm).Style(s.NoShrink(true)).OnClick(func() { p.Go("/agents") })
	})
}

// programOptions are programs as a dropdown's choices, with their logos.
func programOptions(l []client.Program) []nui.Option {
	var out []nui.Option
	for _, p := range l {
		out = append(out, nui.Option{Value: p.ID, Label: p.Name, Logo: p.Icon})
	}
	return out
}

// errLine shows err while there is one.
func errLine(err *ui.Signal[string]) {
	ui.Show(func() bool { return err.Get() != "" }, func() {
		ui.Text(err).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().RedFG))
	})
}

// startRow is a form's Start, at its right.
func startRow(off func() bool, start func()) {
	ui.Row().Style(s.Gap(8), s.Margin(4, 0, 0, 0), s.Justify(s.End)).Children(func() {
		nui.Btn(nui.T("Start"), "play", nui.BtnPrimary, nui.BtnMd).Disabled(off).OnClick(start)
	})
}
