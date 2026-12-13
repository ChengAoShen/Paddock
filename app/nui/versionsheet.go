package nui

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A versions team's versions side by side (one task given to several
// agents, each in its own worktree and branch): each version's agent, its
// report, its commits and the files it changes. "Keep this one" merges its
// branch into the lead's and archives the other versions' folders; their
// branches and conversations stay (internal/team versions.go).

// versionsSheet is the open compare sheet of one team.
type versionsSheet struct {
	open        bool
	team, title string
	busy        bool
	err, done   string
}

// OpenVersions opens the compare sheet of a versions team.
func (a *App) OpenVersions(team, title string) {
	a.versions = versionsSheet{open: true, team: team, title: title}
	a.Reload(versionsKey(team))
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

func (a *App) versionsOverlay(c *ui.Context) {
	s := &a.versions
	if !s.open {
		return
	}
	k := Tok(c)
	team := s.team
	d := Load(a, versionsKey(team), func(ctx context.Context, src client.Source) (client.VersionsState, error) {
		api, ok := src.(client.ProjectWorktreeAPI)
		if !ok {
			return client.VersionsState{}, client.ErrUnsupported
		}
		return api.Versions(ctx, team)
	})
	SheetDialog(c, &s.open, T("Compare versions")+" · "+s.title, 860, func() {
		ui.Column(c).Gap(12).Children(func() {
			switch {
			case !d.Ready:
				Loading(c)
				return
			case d.Err != nil:
				ErrorText(c, ErrText(d.Err))
				return
			}
			if d.Value.LeadBranch != "" {
				ui.Text(c, T("Keeping one merges it into {0}", d.Value.LeadBranch)).FontSize(FSXs).TextColor(k.Text3).
					Tooltip(T("The other versions' folders are archived; their branches and conversations stay."))
			}
			ui.Row(c).Gap(10).AlignItems(ui.Stretch).Wrap().Children(func() {
				for _, v := range d.Value.Versions {
					a.versionColumn(c, k, s, d.Value, v)
				}
			})
			if s.done != "" {
				ui.Text(c, s.done).FontSize(FSSm).TextColor(k.Text2)
			}
			if s.err != "" {
				ErrorText(c, s.err)
			}
		})
	}, nil, Busy(s.busy))
}

func (a *App) versionColumn(c *ui.Context, k *Tokens, s *versionsSheet, st client.VersionsState, v client.Version) {
	ui.Column(c.Key("v:"+v.Session)).Gap(6).Grow(1).Basis(240).MinWidth(220).Padding(12).Radius(RCard).
		Border(1, k.GlassBorder).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
			Logo(c, v.Agent, v.Agent, 16)
			ui.Text(c, v.Name).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
			switch {
			case v.Kept:
				Pill(c, T("Kept"), ToneOK)
			case !v.Exists:
				Pill(c, T("Archived"), ToneGray)
			case v.ReportStatus == "done":
				Pill(c, T("Done"), ToneAccent)
			}
		})
		if v.Model != "" {
			ui.Text(c, v.Model).FontSize(FSXs).TextColor(k.Text3).SingleLine()
		}
		if v.Branch != "" {
			ui.Text(c, v.Branch).Font(Mono).FontSize(FSXs).TextColor(k.Text2).SingleLine().MinWidth(0).Tooltip(v.Branch)
		}
		add, del := v.Lines()
		facts := T("{0} commits", v.Ahead) + " · " + T("{0} files", len(v.Files)) + fmt.Sprintf(" · +%d −%d", add, del)
		if v.Changes > 0 {
			facts += " · " + T("{0} uncommitted", v.Changes)
		}
		ui.Text(c, facts).FontSize(FSXs).TextColor(k.Text3)
		if v.Summary != "" {
			ui.Text(c, v.Summary).FontSize(FSSm).TextColor(k.Text).Wrap()
		}
		ui.Column(c).Gap(2).Children(func() {
			for i, f := range v.Files {
				if i == 8 {
					ui.Text(c, T("{0} more", len(v.Files)-8)).FontSize(FSXs).TextColor(k.Text3)
					break
				}
				ui.Row(c.Key(f.Path)).Gap(6).MinWidth(0).Children(func() {
					ui.Text(c, f.Path).Font(Mono).FontSize(FSXs).TextColor(k.Text2).SingleLine().Grow(1).MinWidth(0).Tooltip(f.Path)
					if !f.Binary {
						ui.Text(c, fmt.Sprintf("+%d −%d", f.Added, f.Deleted)).FontSize(FSXs).TextColor(k.Text3).Shrink(0)
					}
				})
			}
		})
		if v.Error != "" {
			ui.Text(c, v.Error).FontSize(FSXs).TextColor(k.RedFG).Wrap()
		}
		ui.Spacer(c)
		ui.Row(c).Gap(6).Children(func() {
			if Btn(c, T("Open"), "", BtnDefault, BtnSm).Clicked() {
				s.open = false
				a.Go("/session/" + v.Session)
			}
			if !v.Kept && Btn(c, T("Keep this one"), "", BtnPrimary, BtnSm).Disabled(s.busy || v.Error != "").Clicked() {
				a.keepVersion(s, v)
			}
		})
	})
}

func (a *App) keepVersion(s *versionsSheet, v client.Version) {
	team := s.team
	s.busy, s.err, s.done = true, "", ""
	var res client.KeepResult
	a.DoErr(func(ctx context.Context, src client.Source) error {
		api, ok := src.(client.ProjectWorktreeAPI)
		if !ok {
			return client.ErrUnsupported
		}
		var err error
		res, err = api.KeepVersion(ctx, team, v.Session)
		return err
	}, func(err error) {
		s.busy = false
		if err != nil {
			s.err = ErrText(err)
			return
		}
		s.done = KeepText(res, v.Name)
		a.Reload(versionsKey(team))
	})
}
