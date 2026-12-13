package nui

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"slices"
	"strings"
	"time"
)

// ── Dialogs ─────────────────────────────────────────────────

// Modal is a centered glass dialog (treeops.tsx Modal): a title with a
// close button, the body, and a row of buttons at its foot (nil for
// none). Escape and a click outside close it, except the click that brings
// the window to the front, and any with the Busy option.
func Modal(c *ui.Context, open *bool, title string, width float32, body, foot func(), opts ...DialogOpt) {
	k := Tok(c)
	GuardDialog(c, open, opts, func(backdrop, panel ui.Element, closed *bool) {
		backdrop.Background(k.Scrim)
		bg := k.SheetBG.Alpha(.97)
		panel.Width(width).MaxWidthPercent(94).MaxHeightPercent(90).Radius(16).Background(bg).Border(1, k.GlassBorder).
			Shadow(0, 20, 60, 0, ui.RGBA(0, 0, 0, .22)).Label(title)
		if ww, wh := c.Size(); IsPhoneWidth(ww) {
			// A phone's dialogs come up from the bottom (SPEC §9).
			PhoneSheet(c, backdrop, panel)
			panel.MaxWidthPercent(100).MaxHeight(wh * .88)
		}
		ui.Row(c).Padding(12, 12, 6, 18).Gap(8).Children(func() {
			ui.Text(c, title).FontWeight(600).FontSize(FSH2).TextColor(k.Text).Grow(1).SingleLine()
			if IconBtn(c, "xmark", T("Close"), 12).Clicked() {
				*closed = true
			}
		})
		Scroll(c).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Padding(6, 18-ScrollGutter, 14, 18).Gap(10).Children(body)
		})
		if foot != nil {
			ui.Row(c).Padding(12, 18).Gap(8).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline).Children(foot)
		}
	})
}

// listOverlays builds the dialogs of the lists over the frame.
func (a *App) listOverlays(c *ui.Context) {
	a.projectOverlay(c)
	a.memoryOverlay(c)
	a.projSheetOverlay(c) // projectsheet.go
	a.versionsOverlay(c)  // versionsheet.go
	d := &a.lists.dlg
	if !d.open {
		return
	}
	a.nodeDialogView(c, d)
}

func (a *App) nodeDialogView(c *ui.Context, d *nodeDialog) {
	k := Tok(c)
	w := a.Workspace()
	n := d.node
	ids := []string{n.ID}
	below := n.Children
	if w != nil {
		for _, ag := range w.Agents {
			if ag.ID == n.ID {
				ids = subtree(w.Agents, n.ID)
				below = max(below, len(ids)-1)
			}
		}
	}
	running := 0 // of them, working or waiting now (a delete stops them first)
	if w != nil {
		for _, ag := range w.Agents {
			if slices.Contains(ids, ag.ID) && (ag.Status == client.StatusRunning || ag.Status == client.StatusStarting || ag.Status == client.StatusWaiting) {
				running++
			}
		}
	}
	name := NodeLabel(n)
	what := T("“{0}”", name)
	if below > 0 {
		what = T("“{0}” and the {1} conversations under it", name, below)
	}
	run := func(fn func(ctx context.Context, cv client.WorkspaceAPI) error, after func()) {
		a.dlgRun(d, func(ctx context.Context, s client.Source) error {
			cv, ok := s.(client.WorkspaceAPI)
			if !ok {
				return client.ErrUnsupported
			}
			return fn(ctx, cv)
		}, after)
	}
	cancel := func() {
		if Btn(c, T("Cancel"), "", BtnDefault, BtnMd).Clicked() {
			d.open = false
		}
	}
	errLine := func() {
		if d.err != "" {
			ErrorText(c, d.err)
		}
	}
	para := func(s string) { ui.Text(c, s).TextColor(k.Text).Wrap() }
	muted := func(s string) { ui.Text(c, s).FontSize(FSSm).TextColor(k.Text2).Wrap() }
	projectPick := func(value *string, cur string) {
		var opts []Option
		if w != nil {
			for _, p := range w.Projects {
				hint := p.Path
				if p.ID == cur {
					hint = T("Current")
				}
				opts = append(opts, Option{Value: p.ID, Label: p.Name, Icon: "folder", Hint: hint})
			}
		}
		Dropdown(c, value, opts, DropdownOpts{Placeholder: T("Choose a project"), Width: 300})
	}

	switch d.step {
	case "rename":
		Modal(c, &d.open, T("Rename"), 400, func() {
			in := ui.TextInput(c, &d.value).Placeholder(T("What it does, e.g. Backend or Tests")).AutoFocus()
			if in.Submitted() {
				a.renameNode(d)
			}
			errLine()
		}, func() {
			cancel()
			ui.Spacer(c)
			if Btn(c, T("Rename"), "", BtnPrimary, BtnMd).Disabled(d.busy || strings.TrimSpace(d.value) == "").Clicked() {
				a.renameNode(d)
			}
		})
	case "split":
		Modal(c, &d.open, T("Split out as its own tree"), 480, func() {
			para(T("{0} becomes a tree of its own. A link stays at the old place.", what))
			SectLabel(c, T("Into project"))
			projectPick(&d.value, n.Project)
			errLine()
		}, func() {
			cancel()
			ui.Spacer(c)
			if Btn(c, T("Split out"), "", BtnPrimary, BtnMd).Disabled(d.busy).Clicked() {
				p, id := d.value, n.ID
				if p == n.Project {
					p = ""
				}
				run(func(ctx context.Context, cv client.WorkspaceAPI) error { return cv.Split(ctx, id, p) }, nil)
			}
		})
	case "move":
		Modal(c, &d.open, T("Move to project"), 480, func() {
			para(T("Move {0} to:", what))
			projectPick(&d.value, n.Project)
			if !n.Root() {
				muted(T("It is split out into its own tree first. A link stays at the old place."))
			}
			errLine()
		}, func() {
			cancel()
			ui.Spacer(c)
			if Btn(c, T("Move"), "", BtnPrimary, BtnMd).Disabled(d.busy || d.value == "" || d.value == n.Project).Clicked() {
				p, id := d.value, n.ID
				run(func(ctx context.Context, cv client.WorkspaceAPI) error { return cv.Move(ctx, id, p) }, nil)
			}
		})
	case "attach":
		Modal(c, &d.open, T("Attach under…"), 480, func() {
			para(T("Put {0} under another conversation, in that tree.", what))
			Dropdown(c, &d.value, attachOptions(w, n, ids), DropdownOpts{Placeholder: T("Find a conversation"), Width: 360})
			errLine()
		}, func() {
			cancel()
			ui.Spacer(c)
			if Btn(c, T("Attach here"), "", BtnPrimary, BtnMd).Disabled(d.busy || d.value == "" || d.value == n.up()).Clicked() {
				p, id := d.value, n.ID
				run(func(ctx context.Context, cv client.WorkspaceAPI) error { return cv.Attach(ctx, id, p) }, nil)
			}
		})
	case "export":
		a.exportDialog(c, d, below)
	case "archive":
		Modal(c, &d.open, T("Archive"), 460, func() {
			para(T("Archive {0}?", what))
			muted(T("It leaves the board and sidebar. You can restore it from Conversations."))
			errLine()
		}, func() {
			cancel()
			ui.Spacer(c)
			if Btn(c, T("Archive"), "", BtnPrimary, BtnMd).Disabled(d.busy).Clicked() {
				id := n.ID
				run(func(ctx context.Context, cv client.WorkspaceAPI) error { return cv.Archive(ctx, id, true) }, nil)
			}
		})
	case "delete":
		Modal(c, &d.open, T("Delete"), 460, func() {
			para(T("Delete {0}?", what))
			if n.Role == client.RoleLead && below > 0 {
				muted(T("It is a team's lead: its members are deleted too."))
			}
			if running > 0 {
				muted(T("{0} running now will be stopped first.", running))
			}
			muted(T("Attachments and deliverables go too. This cannot be undone. Archive keeps them."))
			errLine()
		}, func() {
			cancel()
			ui.Spacer(c)
			b := Btn(c, T("Delete"), "", BtnPrimary, BtnMd).Disabled(d.busy).Background(k.Red)
			if b.Clicked() {
				id := n.ID
				head, rest := splitPath(a.Router.Path())
				open := false
				for _, x := range ids {
					if head == "session" && rest == x {
						open = true
					}
				}
				run(func(ctx context.Context, cv client.WorkspaceAPI) error { return cv.Delete(ctx, id) }, func() {
					if open {
						a.Router.Replace("/sessions")
					}
				})
			}
		})
	}
}

func (a *App) renameNode(d *nodeDialog) {
	v := strings.TrimSpace(d.value)
	if v == "" || v == d.node.Name {
		d.open = false
		return
	}
	id := d.node.ID
	a.dlgRun(d, func(ctx context.Context, s client.Source) error {
		r, ok := s.(client.SessionAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return r.Rename(ctx, id, v)
	}, nil)
}

// dlgRun runs a dialog's action off the main thread: busy meanwhile, its
// error in the dialog, which closes when it succeeds.
func (a *App) dlgRun(d *nodeDialog, fn func(ctx context.Context, s client.Source) error, after func()) {
	d.busy, d.err = true, ""
	src := a.b.Source()
	exec := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		err := fn(ctx, src)
		cancel()
		a.Update(func() {
			d.busy = false
			if err != nil {
				d.err = failText(err)
				return
			}
			d.open = false
			a.reloadWorkspace()
			if after != nil {
				after()
			}
		})
	}
	if a.opts.Sync {
		exec()
		return
	}
	go exec()
}

func (a *App) exportDialog(c *ui.Context, d *nodeDialog, below int) {
	k := Tok(c)
	n := d.node
	var preview Data[*client.ExportResult]
	if d.format != "link" {
		id, format, tree := n.ID, d.format, d.tree
		preview = Load(a, fmt.Sprintf("export:%s:%s:%v", id, format, tree), func(ctx context.Context, s client.Source) (*client.ExportResult, error) {
			cv, ok := s.(client.WorkspaceAPI)
			if !ok {
				return nil, client.ErrUnsupported
			}
			return cv.Export(ctx, id, format, tree)
		})
	}
	Modal(c, &d.open, T("Export"), 560, func() {
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if Seg(c, &d.format, Opts("markdown", "Markdown", "json", "JSON", "link", T("Share link"))).Changed() {
				d.msg, d.err, d.link = "", "", ""
			}
			if below > 0 {
				v := "one"
				if d.tree {
					v = "tree"
				}
				if Seg(c, &v, Opts("one", T("This conversation"), "tree", T("With its {0} branches", below))).Changed() {
					d.tree = v == "tree"
					d.msg, d.err, d.link = "", "", ""
				}
			}
		})
		if d.format != "link" {
			ui.Column(c).Gap(6).Padding(10, 12).Radius(RTile).Background(k.Well).Children(func() {
				switch {
				case preview.Ready && preview.Err == nil && preview.Value != nil:
					lines := strings.Split(preview.Value.Text, "\n")
					ui.Row(c).Gap(8).Children(func() {
						Faint(c, preview.Value.Name).Font(Mono).SingleLine().Grow(1)
						Faint(c, T("{0} lines", len(lines)))
					})
					shown := lines
					if len(shown) > 18 {
						shown = append(append([]string{}, shown[:18]...), "…")
					}
					ui.Text(c, strings.Join(shown, "\n")).Font(Mono).FontSize(FSXs).TextColor(k.Text2)
				case preview.Ready && preview.Err != nil:
					ErrorText(c, failText(preview.Err))
				default:
					Faint(c, T("Preparing…"))
				}
			})
		} else {
			label := T("“{0}”", NodeLabel(n))
			if d.tree && below > 0 {
				label = T("“{0}” and its branches", NodeLabel(n))
			}
			ui.Text(c, T("An end-to-end encrypted link to {0}. Private until you share it.", label)).
				FontSize(FSSm).TextColor(k.Text2).Wrap()
			if d.link != "" {
				ui.Row(c).Height(32).Padding(0, 10).Gap(8).Radius(RBtn).Background(k.Well).Children(func() {
					Icon(c, "link", 13).TextColor(k.Text3)
					ui.Text(c, d.link).Font(Mono).FontSize(FSSm).SingleLine().Grow(1).Selectable()
				})
			}
		}
		if d.msg != "" {
			Faint(c, d.msg)
		}
		if d.err != "" {
			ErrorText(c, d.err)
		}
	}, func() {
		if Btn(c, T("Close"), "", BtnDefault, BtnMd).Clicked() {
			d.open = false
		}
		ui.Spacer(c)
		ready := preview.Ready && preview.Err == nil && preview.Value != nil
		if d.format != "link" {
			if Btn(c, T("Copy"), "", BtnDefault, BtnMd).Disabled(!ready).Clicked() && ready {
				c.Services().WriteClipboard(preview.Value.Text)
				d.msg = T("Copied")
			}
			saver, can := a.b.(FileSaver)
			label := T("Save as…")
			if a.platform.Phone {
				label = T("Save…")
			}
			if Btn(c, label, "", BtnPrimary, BtnMd).Disabled(!ready || !can || d.busy).Clicked() && ready && can {
				r := preview.Value
				d.busy, d.err, d.msg = true, "", ""
				dd := d
				go func() {
					to, err := saver.SaveFile(r.Name, []byte(r.Text))
					a.Update(func() {
						dd.busy = false
						if err != nil {
							dd.err = failText(err)
						} else if to != "" {
							dd.msg = T("Saved to {0}", to)
						}
					})
				}()
			}
			return
		}
		if d.link != "" {
			if Btn(c, T("Copy link"), "", BtnPrimary, BtnMd).Clicked() {
				c.Services().WriteClipboard(d.link)
				d.msg = T("Copied")
			}
			return
		}
		if Btn(c, T("Create link"), "", BtnPrimary, BtnMd).Disabled(d.busy).Clicked() {
			id, tree := n.ID, d.tree
			d.busy, d.err = true, ""
			dd := d
			src := a.b.Source()
			go func() {
				var r *client.ExportResult
				err := client.ErrUnsupported
				if cv, ok := src.(client.WorkspaceAPI); ok {
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					r, err = cv.Export(ctx, id, "link", tree)
					cancel()
				}
				a.Update(func() {
					dd.busy = false
					if err != nil {
						dd.err = failText(err)
					} else if r != nil {
						dd.link = r.Link
					}
				})
			}()
		}
	})
}
