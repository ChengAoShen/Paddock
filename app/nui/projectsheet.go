package nui

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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
	a       *App
	project client.Project
	done    func() // closes the sheet
	act     *Action
	// cmd is the setup command being edited.
	cmd *ui.Signal[string]
}

// CanProjectWorktrees: the source lists a project's worktrees and this
// device may change them.
func (a *App) CanProjectWorktrees() bool {
	_, ok := a.Backend().Source().(client.ProjectWorktreeAPI)
	return ok && Can(a.Workspace(), "full")
}

// OpenProjectWorktrees opens the worktrees sheet of p.
func (a *App) OpenProjectWorktrees(p client.Project) {
	for _, key := range []string{projWTKey(p.ID), projSetupKey(p.ID), projSettingsKey(p.ID)} {
		a.Reload(key)
	}
	a.OpenDialog(func(open *ui.Signal[bool]) {
		s := &projSheet{a: a, project: p, done: func() { open.Set(false) }, act: NewAction(a), cmd: ui.NewSignal("")}
		Modal(open, T("Project worktrees")+" · "+p.Name, 640, func(func()) {
			ui.Column().Style(style.Gap(14)).Children(func() {
				s.setupSection()
				s.othersSection()
				s.worktreeSection()
				s.act.ErrorLine()
			})
		}, nil)
	})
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

// worktreeAPI runs fn on the source's worktree operations.
func worktreeAPI[T any](fn func(ctx context.Context, api client.ProjectWorktreeAPI) (T, error)) Fetch[T] {
	return func(ctx context.Context, src client.Source) (T, error) {
		api, ok := src.(client.ProjectWorktreeAPI)
		if !ok {
			var zero T
			return zero, client.ErrUnsupported
		}
		return fn(ctx, api)
	}
}

// sheetSection is a sheet section's title; its explanation shows on hover.
func sheetSection(title, tip string, n func() int) {
	k := Tok()
	ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
		ui.Text(title).Style(style.FontSize(FSSm), style.FontWeight(600), style.TextColor(k.Text2)).Tooltip(tip)
		if n != nil {
			Count(n)
		}
	})
}

func (s *projSheet) setupSection() {
	id := s.project.ID
	setup := Load(s.a, projSetupKey(id), worktreeAPI(func(ctx context.Context, api client.ProjectWorktreeAPI) (client.ProjectSetup, error) {
		return api.ProjectSetup(ctx, id)
	}))
	// What the Hub has: Save is on while the box differs from it.
	from := ui.NewMemo(func() string { return setup.Value().Command })
	ui.Watch(from.Get, func(v, was string) {
		if s.cmd.Peek() == was {
			s.cmd.Set(v)
		}
	})
	ui.Column().Style(style.Gap(6)).Children(func() {
		sheetSection(T("Setup command"),
			T("Runs once in each new worktree of this project, after the files .worktreeinclude names are copied in. At most 10 minutes; a failure is only logged."), nil)
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			TextBox(s.cmd, T("e.g. npm install")).Style(style.Font(Mono), style.Grow(1), style.MinWidth(0)).Disabled(func() bool { return !setup.Ready() || s.act.Busy.Get() })
			Btn(T("Save"), "", BtnPrimary, BtnSm).Disabled(func() bool {
				return !setup.Ready() || s.act.Busy.Get() || strings.TrimSpace(s.cmd.Get()) == strings.TrimSpace(from.Get())
			}).OnClick(func() {
				cmd := s.cmd.Peek()
				s.act.Run(func(ctx context.Context, src client.Source) error {
					_, err := worktreeAPI(func(ctx context.Context, api client.ProjectWorktreeAPI) (client.ProjectSetup, error) {
						return api.SetProjectSetup(ctx, id, cmd)
					})(ctx, src)
					return err
				}, func() { s.a.Reload(projSetupKey(id)) })
			})
		})
		ui.DynamicOnFunc(func() *client.SetupRun { return setup.Value().Last }, func(r *client.SetupRun) {
			if r != nil {
				lastRun(*r)
			}
		}, func(x, y *client.SetupRun) bool { return reflect.DeepEqual(x, y) })
	})
}

// othersSection is the switch for messages between this project's agents
// and agents of other teams.
func (s *projSheet) othersSection() {
	a, id, key := s.a, s.project.ID, projSettingsKey(s.project.ID)
	set := Load(a, key, func(ctx context.Context, src client.Source) (client.ProjectSettings, error) {
		api, ok := src.(client.ProjectSettingsAPI)
		if !ok {
			return client.ProjectSettings{}, client.ErrUnsupported
		}
		return api.ProjectSettings(ctx, id)
	})
	remote := func() bool { return set.Value().AllowOtherTeams }
	ui.Show(func() bool { d := set.Get(); return d.Ready && d.Err == nil }, func() {
		ui.Column().Style(style.Gap(6)).Children(func() {
			sheetSection(T("Other teams"),
				T("Agents of other teams and projects can send messages to this project's agents, and its agents to them. Only messages: they cannot give each other tasks or answer each other's approvals."), nil)
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				label := T("Messages between this project's agents and other teams")
				Toggle(func() bool { return Chosen(a, key, remote()) }, func(on bool) {
					saved := Choose(a, key, remote(), on)
					a.DoErr(func(ctx context.Context, src client.Source) error {
						api, ok := src.(client.ProjectSettingsAPI)
						if !ok {
							return client.ErrUnsupported
						}
						_, err := api.SetProjectSettings(ctx, id, client.ProjectSettings{AllowOtherTeams: on})
						return err
					}, func(err error) {
						saved(err)
						a.Reload(key)
					})
				}).Label(label)
				ui.Text(label).Style(style.FontSize(FSSm), style.TextColor(tokens.Text), style.Grow(1), style.MinWidth(0))
			})
		})
	})
}

// lastRun is the setup command's last run: how it ended, when, how long it
// took, and the end of what it printed.
func lastRun(r client.SetupRun) {
	k := Tok()
	ui.Column().Style(style.Gap(4)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			switch {
			case r.Running:
				Pill(T("Running"), ToneAccent)
			case r.OK:
				Pill(T("Succeeded"), ToneOK)
			default:
				Pill(T("Failed"), ToneError).Tooltip(r.Error)
			}
			var facts []string
			if !r.Running {
				facts = append(facts, fmt.Sprintf("%.1f s", r.Took.Seconds()))
			}
			if !r.Started.IsZero() {
				facts = append(facts, Ago(r.Started))
			}
			ui.Text(strings.Join(facts, " · ")).Style(style.FontSize(FSXs), style.TextColor(k.Text3))
		})
		if out := strings.TrimSpace(r.Output); out != "" {
			lines := strings.Split(out, "\n")
			if len(lines) > 8 {
				lines = lines[len(lines)-8:]
			}
			ui.Text(strings.Join(lines, "\n")).Style(style.Font(Mono), style.FontSize(FSXs), style.TextColor(k.Text2), style.Padding(8, 10), style.Radius(RBtn), style.Background(k.Hover))
		}
	})
}

func (s *projSheet) worktreeSection() {
	id := s.project.ID
	wts := Load(s.a, projWTKey(id), worktreeAPI(func(ctx context.Context, api client.ProjectWorktreeAPI) (client.ProjectWorktrees, error) {
		return api.ProjectWorktrees(ctx, id)
	}))
	list := func() []client.ProjectWorktree { return wts.Value().Worktrees }
	ui.Column().Style(style.Gap(4)).Children(func() {
		sheetSection(T("All worktrees"),
			T("Each conversation that edits the project works in its own folder on its own branch. Archive removes the folder and keeps the branch; opening the conversation makes it again. Delete removes folder and branch. A pinned one is never cleaned up."),
			func() int { return len(list()) })
		LoadedView(wts, func() {
			ui.Show(func() bool { return len(list()) == 0 }, func() {
				ui.Text(T("No worktrees yet")).Style(style.FontSize(FSSm), style.TextColor(tokens.Text3))
			}, func() {
				ui.For(list, func(w client.ProjectWorktree) string { return firstOf(w.Session, w.Path) }, s.worktreeRow)
			})
		})
	})
}

func (s *projSheet) worktreeRow(w client.ProjectWorktree) {
	k := Tok()
	ui.Row().Style(style.Gap(10), style.Padding(8, 4), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		ui.Column().Style(style.Gap(2), style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				ui.Text(w.Name).Style(style.FontWeight(600), style.TextColor(k.Text), style.SingleLine(true), style.MinWidth(0))
				Pill(WorktreeStateText(w.State), worktreeTone(w.State))
				if w.Kind == "claude" {
					Pill("Claude Code", ToneGray).Tooltip(T("A worktree Claude Code made for its own sub-agents"))
				}
				if w.Pinned {
					Icon("pin", 12).Style(style.TextColor(k.Text3)).Tooltip(T("Pinned: no rule cleans it up"))
				}
			})
			if w.Branch != "" {
				ui.Text(w.Branch).Style(style.Font(Mono), style.FontSize(FSXs), style.TextColor(k.Text2), style.SingleLine(true), style.MinWidth(0)).Tooltip(w.Path)
			}
			if f := WorktreeFacts(w, time.Now()); f != "" {
				t := ui.Text(f).Style(style.FontSize(FSXs), style.TextColor(k.Text3), style.SingleLine(true))
				if w.Base != "" {
					t.Tooltip(T("Compared with {0}", w.Base))
				}
			}
			if w.Error != "" {
				ui.Text(w.Error).Style(style.FontSize(FSXs), style.TextColor(k.RedFG))
			}
		})
		s.worktreeActions(w)
	})
}

// worktreeActions are a row's buttons: open, archive, delete, pin.
func (s *projSheet) worktreeActions(w client.ProjectWorktree) {
	ui.Row().Style(style.Gap(2), style.NoShrink(true)).Children(func() {
		if w.Session != "" {
			IconBtn("open", T("Open conversation"), 14).OnClick(func() {
				s.done()
				s.a.Go("/session/" + w.Session)
			})
		} else if rv, ok := s.a.Backend().(Revealer); ok && w.Exists {
			IconBtn("folder", T("Show in Finder"), 14).OnClick(func() { rv.Reveal(w.Path) })
		}
		if w.Session != "" && w.Exists {
			IconBtn("archive", T("Archive worktree"), 14).OnClick(func() {
				s.op(T("Archive worktree"), func(ctx context.Context, api client.WorktreeAPI, confirm bool) error {
					_, err := api.ArchiveWorktree(ctx, w.Session, confirm)
					return err
				})
			})
		}
		if w.Session != "" && w.State != client.WTGone {
			IconBtn("trash", T("Delete worktree"), 14).OnClick(func() {
				s.op(T("Delete worktree"), func(ctx context.Context, api client.WorktreeAPI, confirm bool) error {
					_, err := api.DeleteWorktree(ctx, w.Session, confirm)
					return err
				})
			})
		}
		pin := T("Pin worktree")
		if w.Pinned {
			pin = T("Unpin worktree")
		}
		IconBtn("pin", pin, 14).OnClick(func() { s.pin(w) })
	})
}

// op runs archive or delete; refused for what it would lose, it asks and
// runs it again confirmed.
func (s *projSheet) op(label string, op func(ctx context.Context, api client.WorktreeAPI, confirm bool) error) {
	a, key := s.a, projWTKey(s.project.ID)
	run := func(confirm bool, done func(error)) {
		a.DoErr(func(ctx context.Context, src client.Source) error {
			api, ok := src.(client.WorktreeAPI)
			if !ok {
				return client.ErrUnsupported
			}
			return op(ctx, api, confirm)
		}, done)
	}
	run(false, func(err error) {
		if err != nil && strings.Contains(err.Error(), "confirm") {
			a.Ask(T("This would lose work: {0}. Go on?", ErrText(err)), label, func() {
				run(true, func(error) { a.Reload(key) })
			})
			return
		}
		a.Reload(key)
	})
}

func (s *projSheet) pin(w client.ProjectWorktree) {
	s.a.Do(func(ctx context.Context, src client.Source) error {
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
	}, func() { s.a.Reload(projWTKey(s.project.ID)) })
}

// Ask is Confirm of one sentence, for something that loses work: text,
// Cancel, and the button ok, which runs do.
func (a *App) Ask(text, ok string, do func()) { a.Confirm(Question{Text: text, OK: ok, Do: do}) }

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
