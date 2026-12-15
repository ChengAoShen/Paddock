package nui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A project's worktrees (the project menu's 工作目录, as Orca lists a
// repository's workspaces): every worktree of the project, Paddock's and
// Claude Code's, with its branch, conversation, state, ahead/behind and
// uncommitted files, and the actions of docs/WORKTREES.md (open, archive,
// delete, pin). Above them, the project's setup command and its last run,
// and whether agents of other teams may message its agents.

// projSheet is the open sheet of one project.
type projSheet struct {
	open    bool
	project client.Project
	// cmd is the setup command being edited; cmdFrom what the Hub had
	// when it was read (Save is on while they differ).
	cmd, cmdFrom string
	cmdRead      bool
	saving       bool
	// others is whether other teams may message its agents, as shown
	// (othersRead once the Hub's answer is in).
	others, othersRead bool
	err                string
	ask                *sheetAsk
}

// sheetAsk is an action that asks first: archive or delete would lose work.
type sheetAsk struct {
	open     bool
	text, ok string
	run      func()
}

// CanProjectWorktrees: the source lists a project's worktrees and this
// device may change them.
func (a *App) CanProjectWorktrees() bool {
	_, ok := a.Backend().Source().(client.ProjectWorktreeAPI)
	return ok && Can(a.Workspace(), "full")
}

// OpenProjectWorktrees opens the worktrees sheet of p.
func (a *App) OpenProjectWorktrees(p client.Project) {
	a.projSheet = projSheet{open: true, project: p}
	a.Reload(projWTKey(p.ID))
	a.Reload(projSetupKey(p.ID))
	a.Reload(projSettingsKey(p.ID))
}

func projWTKey(id string) string    { return "projwt:" + id }
func projSetupKey(id string) string { return "projsetup:" + id }
func projSettingsKey(id string) string {
	return "projsettings:" + id
}

// WorktreeStateText is a worktree's state in words.
func WorktreeStateText(state string) string {
	switch state {
	case client.WTRunning:
		return T("Running")
	case client.WTAsleep:
		return T("Asleep")
	case client.WTArchived:
		return T("Archived")
	case client.WTGone:
		return T("Folder and branch deleted")
	case client.WTBusy:
		return T("In use")
	}
	return T("Idle")
}

// worktreeTone is a state's pill tone.
func worktreeTone(state string) Tone {
	switch state {
	case client.WTRunning, client.WTBusy:
		return ToneOK
	case client.WTArchived, client.WTGone:
		return ToneGray
	}
	return ToneAccent
}

// WorktreeFacts is a worktree's line of figures: ahead/behind its base,
// uncommitted files, how long ago it was last active.
func WorktreeFacts(w client.ProjectWorktree, now time.Time) string {
	var parts []string
	if w.Ahead > 0 || w.Behind > 0 {
		parts = append(parts, fmt.Sprintf("↑%d ↓%d", w.Ahead, w.Behind))
	}
	if w.Changes > 0 {
		parts = append(parts, T("{0} uncommitted", w.Changes))
	}
	if !w.LastActive.IsZero() {
		parts = append(parts, Ago(w.LastActive))
	}
	return strings.Join(parts, " · ")
}

// projSheetOverlay is the sheet while it is open.
func (a *App) projSheetOverlay(c *ui.Context) {
	s := &a.projSheet
	if !s.open {
		return
	}
	k := Tok(c)
	p := s.project
	wts := Load(a, projWTKey(p.ID), func(ctx context.Context, src client.Source) (client.ProjectWorktrees, error) {
		api, ok := src.(client.ProjectWorktreeAPI)
		if !ok {
			return client.ProjectWorktrees{}, client.ErrUnsupported
		}
		return api.ProjectWorktrees(ctx, p.ID)
	})
	setup := Load(a, projSetupKey(p.ID), func(ctx context.Context, src client.Source) (client.ProjectSetup, error) {
		api, ok := src.(client.ProjectWorktreeAPI)
		if !ok {
			return client.ProjectSetup{}, client.ErrUnsupported
		}
		return api.ProjectSetup(ctx, p.ID)
	})
	set := Load(a, projSettingsKey(p.ID), func(ctx context.Context, src client.Source) (client.ProjectSettings, error) {
		api, ok := src.(client.ProjectSettingsAPI)
		if !ok {
			return client.ProjectSettings{}, client.ErrUnsupported
		}
		return api.ProjectSettings(ctx, p.ID)
	})
	if set.Ready && set.Err == nil && !s.othersRead {
		s.others, s.othersRead = set.Value.AllowOtherTeams, true
	}
	if setup.Ready && setup.Err == nil && !s.cmdRead {
		s.cmd, s.cmdFrom, s.cmdRead = setup.Value.Command, setup.Value.Command, true
	}
	SheetDialog(c, &s.open, T("Project worktrees")+" · "+p.Name, 640, func() {
		ui.Column(c).Gap(14).Children(func() {
			a.setupSection(c, k, s, setup)
			if s.othersRead {
				a.othersSection(c, k, s)
			}
			a.worktreeSection(c, k, s, wts)
			if s.err != "" {
				ErrorText(c, s.err)
			}
		})
	}, nil)
	if s.ask != nil {
		a.sheetAskView(c, k, s)
	}
}

// sectionHead is a sheet section's title; its explanation shows on hover.
func sectionHead(c *ui.Context, k *Tokens, title, tip string, n int) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		t := ui.Text(c, title).FontSize(FSSm).FontWeight(600).TextColor(k.Text2)
		if tip != "" {
			t.Tooltip(tip)
		}
		if n > 0 {
			ui.Text(c, fmt.Sprint(n)).FontSize(FSXs).TextColor(k.Text3)
		}
	})
}

func (a *App) setupSection(c *ui.Context, k *Tokens, s *projSheet, setup Data[client.ProjectSetup]) {
	ui.Column(c.Key("setup")).Gap(6).Children(func() {
		sectionHead(c, k, T("Setup command"),
			T("Runs once in each new worktree of this project, after the files .worktreeinclude names are copied in. At most 10 minutes; a failure is only logged."), 0)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			TextBox(c, &s.cmd, T("e.g. npm install")).Font(Mono).Grow(1).MinWidth(0).Disabled(!setup.Ready || s.saving)
			if Btn(c, T("Save"), "", BtnPrimary, BtnSm).Disabled(!s.cmdRead || s.saving || strings.TrimSpace(s.cmd) == strings.TrimSpace(s.cmdFrom)).Clicked() {
				a.saveSetup(s)
			}
		})
		if setup.Ready && setup.Err == nil && setup.Value.Last != nil {
			lastRun(c, k, *setup.Value.Last)
		}
	})
}

// othersSection is the switch for messages between this project's agents
// and agents of other teams.
func (a *App) othersSection(c *ui.Context, k *Tokens, s *projSheet) {
	ui.Column(c.Key("others")).Gap(6).Children(func() {
		sectionHead(c, k, T("Other teams"),
			T("Agents of other teams and projects can send messages to this project's agents, and its agents to them. Only messages: they cannot give each other tasks or answer each other's approvals."), 0)
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			label := T("Messages between this project's agents and other teams")
			if Toggle(c, &s.others).Label(label).Changed() {
				a.saveOthers(s)
			}
			ui.Text(c, label).FontSize(FSSm).TextColor(k.Text).Wrap().Grow(1).MinWidth(0)
		})
	})
}

func (a *App) saveOthers(s *projSheet) {
	s.err = ""
	id, on := s.project.ID, s.others
	a.DoErr(func(ctx context.Context, src client.Source) error {
		api, ok := src.(client.ProjectSettingsAPI)
		if !ok {
			return client.ErrUnsupported
		}
		_, err := api.SetProjectSettings(ctx, id, client.ProjectSettings{AllowOtherTeams: on})
		return err
	}, func(err error) {
		if err != nil {
			s.others = !on
			s.err = ErrText(err)
			return
		}
		a.Reload(projSettingsKey(id))
	})
}

// lastRun is the setup command's last run: how it ended, when, how long it
// took, and the end of what it printed.
func lastRun(c *ui.Context, k *Tokens, r client.SetupRun) {
	ui.Column(c.Key("last")).Gap(4).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			switch {
			case r.Running:
				Pill(c, T("Running"), ToneAccent)
			case r.OK:
				Pill(c, T("Succeeded"), ToneOK)
			default:
				Pill(c, T("Failed"), ToneError).Tooltip(r.Error)
			}
			var facts []string
			if !r.Running {
				facts = append(facts, fmt.Sprintf("%.1f s", r.Took.Seconds()))
			}
			if !r.Started.IsZero() {
				facts = append(facts, Ago(r.Started))
			}
			ui.Text(c, strings.Join(facts, " · ")).FontSize(FSXs).TextColor(k.Text3)
		})
		if out := strings.TrimSpace(r.Output); out != "" {
			lines := strings.Split(out, "\n")
			if len(lines) > 8 {
				lines = lines[len(lines)-8:]
			}
			ui.Text(c, strings.Join(lines, "\n")).Font(Mono).FontSize(FSXs).TextColor(k.Text2).Wrap().
				Padding(8, 10).Radius(RBtn).Background(k.Hover)
		}
	})
}

func (a *App) saveSetup(s *projSheet) {
	s.saving, s.err = true, ""
	id, cmd := s.project.ID, s.cmd
	a.DoErr(func(ctx context.Context, src client.Source) error {
		api, ok := src.(client.ProjectWorktreeAPI)
		if !ok {
			return client.ErrUnsupported
		}
		_, err := api.SetProjectSetup(ctx, id, cmd)
		return err
	}, func(err error) {
		s.saving = false
		if err != nil {
			s.err = ErrText(err)
			return
		}
		s.cmdFrom = s.cmd
		a.Reload(projSetupKey(id))
	})
}

func (a *App) worktreeSection(c *ui.Context, k *Tokens, s *projSheet, wts Data[client.ProjectWorktrees]) {
	n := 0
	if wts.Ready && wts.Err == nil {
		n = len(wts.Value.Worktrees)
	}
	ui.Column(c.Key("worktrees")).Gap(4).Children(func() {
		sectionHead(c, k, T("All worktrees"),
			T("Each conversation that edits the project works in its own folder on its own branch. Archive removes the folder and keeps the branch; opening the conversation makes it again. Delete removes folder and branch. A pinned one is never cleaned up."), n)
		switch {
		case !wts.Ready:
			Loading(c)
		case wts.Err != nil:
			ErrorText(c, ErrText(wts.Err))
		case n == 0:
			ui.Text(c, T("No worktrees yet")).FontSize(FSSm).TextColor(k.Text3)
		}
		if n == 0 {
			return
		}
		now := time.Now()
		for _, w := range wts.Value.Worktrees {
			a.worktreeRow(c, k, s, w, now)
		}
	})
}

func (a *App) worktreeRow(c *ui.Context, k *Tokens, s *projSheet, w client.ProjectWorktree, now time.Time) {
	key := firstOf(w.Session, w.Path)
	ui.Row(c.Key("wt:"+key)).Gap(10).Padding(8, 4).AlignItems(ui.Center).MinWidth(0).Children(func() {
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
				ui.Text(c, w.Name).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0)
				Pill(c, WorktreeStateText(w.State), worktreeTone(w.State)).Shrink(0)
				if w.Kind == "claude" {
					Pill(c, "Claude Code", ToneGray).Shrink(0).Tooltip(T("A worktree Claude Code made for its own sub-agents"))
				}
				if w.Pinned {
					Icon(c, "pin", 12).TextColor(k.Text3).Tooltip(T("Pinned: no rule cleans it up"))
				}
			})
			if w.Branch != "" {
				ui.Text(c, w.Branch).Font(Mono).FontSize(FSXs).TextColor(k.Text2).SingleLine().MinWidth(0).Tooltip(w.Path)
			}
			if f := WorktreeFacts(w, now); f != "" {
				t := ui.Text(c, f).FontSize(FSXs).TextColor(k.Text3).SingleLine()
				if w.Base != "" {
					t.Tooltip(T("Compared with {0}", w.Base))
				}
			}
			if w.Error != "" {
				ui.Text(c, w.Error).FontSize(FSXs).TextColor(k.RedFG).Wrap()
			}
		})
		a.worktreeActions(c, s, w)
	})
}

// worktreeActions are a row's buttons: open, archive, delete, pin.
func (a *App) worktreeActions(c *ui.Context, s *projSheet, w client.ProjectWorktree) {
	ui.Row(c).Gap(2).Shrink(0).Children(func() {
		if w.Session != "" {
			if IconBtn(c, "open", T("Open conversation"), 14).Clicked() {
				s.open = false
				a.Go("/session/" + w.Session)
			}
		} else if rv, ok := a.Backend().(Revealer); ok && w.Exists {
			if IconBtn(c, "folder", T("Show in Finder"), 14).Clicked() {
				rv.Reveal(w.Path)
			}
		}
		if w.Session != "" && w.Exists {
			if IconBtn(c, "archive", T("Archive worktree"), 14).Clicked() {
				a.worktreeOp(s, w, T("Archive worktree"), func(ctx context.Context, api client.WorktreeAPI, confirm bool) error {
					_, err := api.ArchiveWorktree(ctx, w.Session, confirm)
					return err
				})
			}
		}
		if w.Session != "" && w.State != client.WTGone {
			if IconBtn(c, "trash", T("Delete worktree"), 14).Clicked() {
				a.worktreeOp(s, w, T("Delete worktree"), func(ctx context.Context, api client.WorktreeAPI, confirm bool) error {
					_, err := api.DeleteWorktree(ctx, w.Session, confirm)
					return err
				})
			}
		}
		pin := T("Pin worktree")
		if w.Pinned {
			pin = T("Unpin worktree")
		}
		if IconBtn(c, "pin", pin, 14).Clicked() {
			a.pinWorktree(s, w)
		}
	})
}

// worktreeOp runs archive or delete; refused for what it would lose, it
// asks and runs it again confirmed.
func (a *App) worktreeOp(s *projSheet, w client.ProjectWorktree, label string, op func(ctx context.Context, api client.WorktreeAPI, confirm bool) error) {
	id := s.project.ID
	run := func(confirm bool, done func(error)) {
		a.DoErr(func(ctx context.Context, src client.Source) error {
			api, ok := src.(client.WorktreeAPI)
			if !ok {
				return client.ErrUnsupported
			}
			return op(ctx, api, confirm)
		}, done)
	}
	s.err = ""
	run(false, func(err error) {
		if err != nil && strings.Contains(err.Error(), "confirm") {
			s.ask = &sheetAsk{open: true, ok: label, text: T("This would lose work: {0}. Go on?", ErrText(err)), run: func() {
				run(true, func(error) { a.Reload(projWTKey(id)) })
			}}
			return
		}
		a.Reload(projWTKey(id))
	})
}

func (a *App) pinWorktree(s *projSheet, w client.ProjectWorktree) {
	id := s.project.ID
	a.Do(func(ctx context.Context, src client.Source) error {
		if w.Session != "" {
			api, ok := src.(client.WorktreeAPI)
			if !ok {
				return client.ErrUnsupported
			}
			_, err := api.PinWorktree(ctx, w.Session, !w.Pinned)
			return err
		}
		api, ok := src.(client.ProjectWorktreeAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return api.PinWorktreePath(ctx, w.Path, !w.Pinned)
	}, func() { a.Reload(projWTKey(id)) })
}

// sheetAskView asks before an action that would lose work.
func (a *App) sheetAskView(c *ui.Context, k *Tokens, s *projSheet) {
	cf := s.ask
	GuardDialog(c, &cf.open, nil, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.Scrim)
		panel.Width(400).Padding(20).Gap(16).Radius(RCard).Background(k.SheetBG).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow)
		panel.Children(func() {
			ui.Text(c, cf.text).TextColor(k.Text).Wrap()
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if Btn(c, T("Cancel"), "", BtnDefault, BtnMd).Clicked() {
					cf.open = false
				}
				if Btn(c, cf.ok, "", BtnDanger, BtnMd).Clicked() {
					cf.open = false
					cf.run()
				}
			})
		})
	})
	if !cf.open && s.ask == cf {
		s.ask = nil
	}
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
