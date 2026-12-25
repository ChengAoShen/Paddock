package nui

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A versions team's versions side by side (one task given to several
// agents, each in its own worktree and branch): each version's agent, its
// report, its commits and the files it changes. "Keep this one" merges its
// branch into the lead's and archives the other versions' folders; their
// branches and conversations stay (internal/team versions.go).

// OpenVersions opens the compare sheet of a versions team.
func (a *App) OpenVersions(team, title string) {
	a.Reload(versionsKey(team))
	a.OpenDialog(func(open *ui.Signal[bool]) {
		k := Tok()
		act, kept := NewAction(a), ui.NewSignal("")
		d := Load(a, versionsKey(team), worktreeAPI(func(ctx context.Context, api client.ProjectWorktreeAPI) (client.VersionsState, error) {
			return api.Versions(ctx, team)
		}))
		Modal(open, T("Compare versions")+" · "+title, 860, func(done func()) {
			ui.Column().Style(style.Gap(12)).Children(func() {
				LoadedView(d, func() {
					into := func() string { return d.Value().LeadBranch }
					ui.Show(func() bool { return into() != "" }, func() {
						ui.Text(func() string { return T("Keeping one merges it into {0}", into()) }).Style(style.FontSize(FSXs), style.TextColor(k.Text3)).
							Tooltip(T("The other versions' folders are archived; their branches and conversations stay."))
					})
					ui.Row().Style(style.Gap(10), style.Align(style.Stretch), style.Wrap(true)).Children(func() {
						ui.For(func() []client.Version { return d.Value().Versions }, func(v client.Version) string { return v.Session }, func(v client.Version) {
							versionColumn(v, act.Busy, func() {
								done()
								a.Go("/session/" + v.Session)
							}, func() { a.keepVersion(team, v, act, kept) })
						})
					})
				})
				shownText(kept.Get, func() ui.Element { return Note(kept) })
				act.ErrorLine()
			})
		}, nil, Busy(act.Busy))
	})
}

func versionsKey(team string) string { return "versions:" + team }

// CanCompareVersions: the source compares versions and this device may
// merge.
func (a *App) CanCompareVersions() bool {
	_, ok := a.Backend().Source().(client.ProjectWorktreeAPI)
	return ok && Can(a.Workspace(), "full")
}

// IsVersionsTask says whether task is one of versions.
func IsVersionsTask(w *client.Workspace, task string) bool {
	if w == nil {
		return false
	}
	for _, t := range w.Tasks {
		if t.ID == task {
			return t.Template == "variants"
		}
	}
	return false
}

// KeepText is what keeping a version did, in words.
func KeepText(r client.KeepResult, name string) string {
	s := T("Kept {0}", name)
	if n := len(r.Archived); n > 0 {
		s += " · " + T("{0} archived", n)
	}
	if n := len(r.Left); n > 0 {
		s += " · " + T("{0} left: uncommitted work", n)
	}
	return s
}

func versionColumn(v client.Version, busy *ui.Signal[bool], open, keep func()) {
	k := Tok()
	ui.Column().Style(style.Gap(6), style.Grow(1), style.Basis(240), style.MinWidth(220), style.Padding(12), style.Radius(RCard), style.BorderWidth(1), style.BorderColor(k.GlassBorder)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			Logo(v.Agent, v.Agent, 16)
			ui.Text(v.Name).Style(style.FontWeight(600), style.TextColor(k.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			switch {
			case v.Kept:
				Pill(T("Kept"), ToneOK)
			case !v.Exists:
				Pill(T("Archived"), ToneGray)
			case v.ReportStatus == "done":
				Pill(T("Done"), ToneAccent)
			}
		})
		if v.Model != "" {
			ui.Text(v.Model).Style(style.FontSize(FSXs), style.TextColor(k.Text3), style.SingleLine(true))
		}
		if v.Branch != "" {
			ui.Text(v.Branch).Style(style.Font(Mono), style.FontSize(FSXs), style.TextColor(k.Text2), style.SingleLine(true), style.MinWidth(0)).Tooltip(v.Branch)
		}
		add, del := v.Lines()
		facts := T("{0} commits", v.Ahead) + " · " + T("{0} files", len(v.Files)) + fmt.Sprintf(" · +%d −%d", add, del)
		if v.Changes > 0 {
			facts += " · " + T("{0} uncommitted", v.Changes)
		}
		ui.Text(facts).Style(style.FontSize(FSXs), style.TextColor(k.Text3))
		if v.Summary != "" {
			ui.Text(v.Summary).Style(style.FontSize(FSSm), style.TextColor(k.Text))
		}
		ui.Column().Style(style.Gap(2)).Children(func() {
			for i, f := range v.Files {
				if i == 8 {
					ui.Text(T("{0} more", len(v.Files)-8)).Style(style.FontSize(FSXs), style.TextColor(k.Text3))
					break
				}
				ui.Row().Style(style.Gap(6), style.MinWidth(0)).Children(func() {
					ui.Text(f.Path).Style(style.Font(Mono), style.FontSize(FSXs), style.TextColor(k.Text2), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(f.Path)
					if !f.Binary {
						ui.Textf("+%d −%d", f.Added, f.Deleted).Style(style.FontSize(FSXs), style.TextColor(k.Text3), style.NoShrink(true))
					}
				})
			}
		})
		if v.Error != "" {
			ui.Text(v.Error).Style(style.FontSize(FSXs), style.TextColor(k.RedFG))
		}
		ui.Spacer()
		ui.Row().Style(style.Gap(6)).Children(func() {
			Btn(T("Open"), "", BtnDefault, BtnSm).OnClick(open)
			if !v.Kept {
				Btn(T("Keep this one"), "", BtnPrimary, BtnSm).Disabled(func() bool { return busy.Get() || v.Error != "" }).OnClick(keep)
			}
		})
	})
}

func (a *App) keepVersion(team string, v client.Version, act *Action, kept *ui.Signal[string]) {
	kept.Set("")
	var res client.KeepResult
	act.Run(func(ctx context.Context, src client.Source) (err error) {
		res, err = worktreeAPI(func(ctx context.Context, api client.ProjectWorktreeAPI) (client.KeepResult, error) {
			return api.KeepVersion(ctx, team, v.Session)
		})(ctx, src)
		return err
	}, func() {
		kept.Set(KeepText(res, v.Name))
		a.Reload(versionsKey(team))
	})
}
