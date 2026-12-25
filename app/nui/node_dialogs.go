package nui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The dialogs a node's menu opens (rename, split out, move, attach,
// export, archive, delete).

// nodeOp is the source of the node operations.
func nodeOp(fn func(ctx context.Context, cv client.WorkspaceAPI) error) func(context.Context, client.Source) error {
	return func(ctx context.Context, s client.Source) error {
		cv, ok := s.(client.WorkspaceAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return fn(ctx, cv)
	}
}

// OpenNodeDialog opens one of a node's dialogs ("rename", "split", "move",
// "attach", "export", "archive", "delete").
func (a *App) OpenNodeDialog(n TreeNode, step string) {
	a.OpenDialog(func(open *ui.Signal[bool]) { a.nodeDialog(open, n, step) })
}

// Para is a dialog's sentence.
func Para[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.TextColor(tokens.Text))
}

// dialogFoot is DialogFoot of what act runs.
func dialogFoot(ok string, kind BtnKind, act *Action, off func() bool, do func()) func(done func()) {
	return DialogFoot(ok, kind, func() bool { return act.Busy.Get() || off != nil && off() }, do)
}

func (a *App) nodeDialog(open *ui.Signal[bool], n TreeNode, step string) {
	act := NewAction(a)
	done := func() { open.Set(false) }
	run := func(fn func(ctx context.Context, cv client.WorkspaceAPI) error) { act.Run(nodeOp(fn), done) }
	// The branch as the workspace has it now: ids are the node's and those
	// under it.
	ids := func() []string {
		if w := a.Workspace(); w != nil {
			if _, ok := agentIn(w, n.ID); ok {
				return subtree(w.Agents, n.ID)
			}
		}
		return []string{n.ID}
	}
	below := func() int { return max(n.Children, len(ids())-1) }
	what := func() string {
		if b := below(); b > 0 {
			return T("“{0}” and the {1} conversations under it", NodeLabel(n), b)
		}
		return T("“{0}”", NodeLabel(n))
	}
	say := func(s string) func() string { return func() string { return T(s, what()) } }
	projects := func() []Option {
		var opts []Option
		if w := a.Workspace(); w != nil {
			for _, p := range w.Projects {
				hint := p.Path
				if p.ID == n.Project {
					hint = T("Current")
				}
				opts = append(opts, Option{Value: p.ID, Label: p.Name, Icon: "folder", Hint: hint})
			}
		}
		return opts
	}
	project := ui.NewSignal("")
	pick := func() {
		Dropdown(project, projects, DropdownOpts{Placeholder: T("Choose a project"), Width: 300}, nil)
	}
	switch step {
	case "rename":
		name := ui.NewSignal(n.Name)
		rename := func() {
			v := strings.TrimSpace(name.Peek())
			if v == "" || v == n.Name {
				done()
				return
			}
			act.Run(func(ctx context.Context, s client.Source) error {
				r, ok := s.(client.SessionAPI)
				if !ok {
					return client.ErrUnsupported
				}
				return r.Rename(ctx, n.ID, v)
			}, done)
		}
		Modal(open, T("Rename"), 400, func(func()) {
			TextBox(name, T("What it does, e.g. Backend or Tests")).OnSubmit(rename).AutoFocus()
			act.ErrorLine()
		}, dialogFoot(T("Rename"), BtnPrimary, act, func() bool { return strings.TrimSpace(name.Get()) == "" }, rename))
	case "split":
		project = ui.NewSignal(n.Project)
		Modal(open, T("Split out as its own tree"), 480, func(func()) {
			Para(say("{0} becomes a tree of its own. A link stays at the old place."))
			SectLabel(T("Into project"))
			pick()
			act.ErrorLine()
		}, dialogFoot(T("Split out"), BtnPrimary, act, nil, func() {
			to := project.Peek()
			if to == n.Project {
				to = ""
			}
			run(func(ctx context.Context, cv client.WorkspaceAPI) error { return cv.Split(ctx, n.ID, to) })
		}))
	case "move":
		Modal(open, T("Move to project"), 480, func(func()) {
			Para(say("Move {0} to:"))
			pick()
			if !n.Root() {
				Note(T("It is split out into its own tree first. A link stays at the old place."))
			}
			act.ErrorLine()
		}, dialogFoot(T("Move"), BtnPrimary, act, func() bool { v := project.Get(); return v == "" || v == n.Project }, func() {
			to := project.Peek()
			run(func(ctx context.Context, cv client.WorkspaceAPI) error { return cv.Move(ctx, n.ID, to) })
		}))
	case "attach":
		parent := ui.NewSignal("")
		Modal(open, T("Attach under…"), 480, func(func()) {
			Para(say("Put {0} under another conversation, in that tree."))
			Dropdown(parent, func() []Option { return attachOptions(a.Workspace(), n, ids()) }, DropdownOpts{Placeholder: T("Find a conversation"), Width: 360}, nil)
			act.ErrorLine()
		}, dialogFoot(T("Attach here"), BtnPrimary, act, func() bool { v := parent.Get(); return v == "" || v == n.up() }, func() {
			to := parent.Peek()
			run(func(ctx context.Context, cv client.WorkspaceAPI) error { return cv.Attach(ctx, n.ID, to) })
		}))
	case "export":
		a.exportDialog(open, n, below)
	case "archive":
		Modal(open, T("Archive"), 460, func(func()) {
			Para(say("Archive {0}?"))
			Note(T("It leaves the board and sidebar. You can restore it from Conversations."))
			act.ErrorLine()
		}, dialogFoot(T("Archive"), BtnPrimary, act, nil, func() {
			run(func(ctx context.Context, cv client.WorkspaceAPI) error { return cv.Archive(ctx, n.ID, true) })
		}))
	case "delete":
		running := func() int { // of them, at work or waiting now (they are stopped first)
			c, all := 0, ids()
			if w := a.Workspace(); w != nil {
				for _, ag := range w.Agents {
					if slices.Contains(all, ag.ID) && Working(ag) && ag.Status != client.StatusQueued {
						c++
					}
				}
			}
			return c
		}
		Modal(open, T("Delete"), 460, func(func()) {
			Para(say("Delete {0}?"))
			if n.Role == client.RoleLead {
				ui.Show(func() bool { return below() > 0 }, func() { Note(T("It is a team's lead: its members are deleted too.")) })
			}
			ui.Show(func() bool { return running() > 0 }, func() {
				Note(func() string { return T("{0} running now will be stopped first.", running()) })
			})
			Note(T("Attachments and deliverables go too. This cannot be undone. Archive keeps them."))
			act.ErrorLine()
		}, dialogFoot(T("Delete"), BtnDestroy, act, nil, func() {
			head, rest := splitPath(a.Router.Path())
			shown := head == "session" && slices.Contains(ids(), rest)
			act.Run(nodeOp(func(ctx context.Context, cv client.WorkspaceAPI) error { return cv.Delete(ctx, n.ID) }), func() {
				done()
				if shown {
					a.Router.Replace("/sessions")
				}
			})
		}))
	}
}

func (a *App) exportDialog(open *ui.Signal[bool], n TreeNode, below func() int) {
	k := Tok()
	c := ui.Current()
	act := NewAction(a)
	format, scope := ui.NewSignal("markdown"), ui.NewSignal("one")
	link, msg := ui.NewSignal(""), ui.NewSignal("")
	ui.Watch(func() [2]string { return [2]string{format.Get(), scope.Get()} }, func([2]string, [2]string) {
		link.Set("")
		msg.Set("")
		act.Err.Set("")
	})
	export := func(ctx context.Context, s client.Source, format string, tree bool) (*client.ExportResult, error) {
		cv, ok := s.(client.WorkspaceAPI)
		if !ok {
			return nil, client.ErrUnsupported
		}
		return cv.Export(ctx, n.ID, format, tree)
	}
	preview := LoadLatest(a, func() (string, Fetch[*client.ExportResult]) {
		f, tree := format.Get(), scope.Get() == "tree"
		if f == "link" {
			return "", nil
		}
		return fmt.Sprintf("export:%s:%s:%v", n.ID, f, tree), func(ctx context.Context, s client.Source) (*client.ExportResult, error) {
			return export(ctx, s, f, tree)
		}
	})
	ready := func() bool { d := preview.Get(); return d.Ready && d.Err == nil && d.Value != nil }
	asLink := func() bool { return format.Get() == "link" }
	copied := func(text string) {
		c.WriteClipboard(text)
		msg.Set(T("Copied"))
	}
	Modal(open, T("Export"), 560, func(func()) {
		ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
			Seg(format, Opts("markdown", "Markdown", "json", "JSON", "link", T("Share link")), nil)
			ui.DynamicOn(below, func(b int) {
				if b > 0 {
					Seg(scope, Opts("one", T("This conversation"), "tree", T("With its {0} branches", b)), nil)
				}
			})
		})
		ui.Show(asLink, func() {
			ui.Text(func() string {
				label := T("“{0}”", NodeLabel(n))
				if scope.Get() == "tree" && below() > 0 {
					label = T("“{0}” and its branches", NodeLabel(n))
				}
				return T("An end-to-end encrypted link to {0}. Private until you share it.", label)
			}).Style(style.FontSize(FSSm), style.TextColor(k.Text2))
			ui.Show(func() bool { return link.Get() != "" }, func() {
				ui.Row().Style(style.Height(32), style.Padding(0, 10), style.Gap(8), style.Radius(RBtn), style.Background(k.Well)).Children(func() {
					Icon("link", 13).Style(style.TextColor(k.Text3))
					ui.Text(link).Style(style.Font(Mono), style.FontSize(FSSm), style.SingleLine(true), style.Grow(1)).Selectable()
				})
			})
		}, func() {
			ui.Column().Style(style.Gap(6), style.Padding(10, 12), style.Radius(RTile), style.Background(k.Well)).Children(func() {
				lines := func() []string {
					if !ready() {
						return nil
					}
					return strings.Split(preview.Value().Text, "\n")
				}
				ui.Show(ready, func() {
					ui.Row().Style(style.Gap(8)).Children(func() {
						Faint(func() string {
							if v := preview.Value(); v != nil {
								return v.Name
							}
							return ""
						}).Style(style.Font(Mono), style.SingleLine(true), style.Grow(1))
						Faint(func() string { return T("{0} lines", len(lines())) })
					})
					ui.Text(func() string {
						shown := lines()
						if len(shown) > 18 {
							shown = append(shown[:18:18], "…")
						}
						return strings.Join(shown, "\n")
					}).Style(style.Font(Mono), style.FontSize(FSXs), style.TextColor(k.Text2))
				}, func() {
					ui.Show(func() bool { return preview.Get().Err != nil }, func() {
						ErrorText(func() string { return failText(preview.Get().Err) })
					}, func() { Faint(T("Preparing…")) })
				})
			})
		})
		shownText(msg.Get, func() ui.Element { return Faint(msg) })
		act.ErrorLine()
	}, func(done func()) {
		Btn(T("Close"), "", BtnDefault, BtnMd).OnClick(done)
		ui.Show(asLink, func() {
			ui.Show(func() bool { return link.Get() != "" }, func() {
				Btn(T("Copy link"), "", BtnPrimary, BtnMd).OnClick(func() { copied(link.Peek()) })
			}, func() {
				Btn(T("Create link"), "", BtnPrimary, BtnMd).Disabled(act.Busy).OnClick(func() {
					var r *client.ExportResult
					tree := scope.Peek() == "tree"
					act.Run(func(ctx context.Context, s client.Source) (err error) {
						r, err = export(ctx, s, "link", tree)
						return err
					}, func() {
						if r != nil {
							link.Set(r.Link)
						}
					})
				})
			})
		}, func() {
			Btn(T("Copy"), "", BtnDefault, BtnMd).Disabled(func() bool { return !ready() }).OnClick(func() { copied(preview.Value().Text) })
			saver, can := a.b.(FileSaver)
			label := T("Save as…")
			if a.platform.Phone {
				label = T("Save…")
			}
			Btn(label, "", BtnPrimary, BtnMd).Disabled(func() bool { return !ready() || !can || act.Busy.Get() }).OnClick(func() {
				r, to := preview.Value(), ""
				act.Run(func(context.Context, client.Source) (err error) {
					to, err = saver.SaveFile(r.Name, []byte(r.Text))
					return err
				}, func() {
					if to != "" {
						msg.Set(T("Saved to {0}", to))
					}
				})
			})
		})
	})
}
