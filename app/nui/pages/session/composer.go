package session

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// composer is the composer's state: the draft, what is attached, the
// menus open.
type composer struct {
	text    string
	ats     []attachment
	sel     int // the slash or mention menu's highlighted row
	sending bool

	// Asked by a key between frames, done by the next frame: insert the
	// highlighted mention.
	pickMention bool
	// dismissed: Escape closed the slash or mention menu for this text.
	dismissed string
	// The agents matching the mention being typed, and where it starts.
	mentions     []client.Agent
	mentionStart int

	modelOpen bool
	modelQ    string
	err       string
}

// add attaches an image (six at most) or a file (ten at most).
func (cp *composer) add(at attachment) {
	n := 0
	for _, x := range cp.ats {
		if x.image() == at.image() {
			n++
		}
	}
	if (at.image() && n >= 6) || (!at.image() && n >= 10) {
		return
	}
	cp.ats = append(cp.ats, at)
}

func (cp *composer) empty() bool { return strings.TrimSpace(cp.text) == "" && len(cp.ats) == 0 }

// slashCommands are the agent's commands matching a draft that is only
// "/…", eight at most.
func slashCommands(text string, cmds []client.Command) []client.Command {
	if !strings.HasPrefix(text, "/") || strings.ContainsAny(text, " \n") {
		return nil
	}
	var out []client.Command
	for _, c := range cmds {
		if strings.HasPrefix("/"+c.Name, text) {
			out = append(out, c)
			if len(out) == 8 {
				break
			}
		}
	}
	return out
}

// mentionAt is the "@word" being typed before the caret: its start (in
// runes) and the word, or -1.
func mentionAt(text string, caret int) (int, string) {
	rs := []rune(text)
	if caret > len(rs) {
		caret = len(rs)
	}
	i := caret
	for i > 0 && !unicode.IsSpace(rs[i-1]) && rs[i-1] != '@' {
		i--
	}
	if i == 0 || rs[i-1] != '@' {
		return -1, ""
	}
	if i >= 2 && !unicode.IsSpace(rs[i-2]) {
		return -1, "" // an address, not a mention
	}
	return i - 1, string(rs[i:caret])
}

// mentionable are the agents of the task a message can mention.
func mentionable(d *client.SessionDetail, w *client.Workspace, q string) []client.Agent {
	var out []client.Agent
	q = strings.ToLower(q)
	team := d.Team
	if w != nil {
		team = nil
		for _, a := range w.Agents {
			if a.TaskID == d.Agent.TaskID {
				team = append(team, a)
			}
		}
	}
	for _, a := range team {
		if a.ID == d.Agent.ID || a.Role == client.RoleSubagent {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(nui.RoleName(a)), q) {
			out = append(out, a)
		}
		if len(out) == 8 {
			break
		}
	}
	return out
}

// composerView is the composer (session.tsx Composer): a large rounded
// glass card at the bottom. The input on top; under it attach, the agent
// and model pill and the permission-mode pill on the left, and a round
// send button on the right that is Stop while the agent works and its
// draft is empty.
func composerView(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	cp := &st.comp
	a := d.Agent
	outer := ui.Column(c).Shrink(0).Padding(8, 24, 20, 24).AlignItems(ui.Center)
	if p.Phone {
		outer.Padding(8, 12, 12, 12)
	}
	if !nui.Can(w, "full") {
		msg := nui.T("This device can only view; messages need full permission.")
		if nui.Can(w, "approve") {
			msg = nui.T("This device can view and approve; messages need full permission.")
		}
		outer.Padding(16).Children(func() { nui.Faint(c, msg).TextAlign(ui.Center) })
		return
	}
	disabled := a.Status == client.StatusStopped || a.Status == "exited"
	working := a.Status == client.StatusRunning || d.Busy
	outer.Children(func() {
		box := nui.Glass(c, ui.Column(c)).Radius(22).Padding(12, 12, 8, 16).Gap(8).FillWidth().MaxWidth(760)
		if !disabled {
			if files := box.DroppedFiles(); files != nil {
				readFiles(p, st, files)
			}
			if box.FileDragOver() {
				box.Border(2, k.Accent)
			}
		}
		box.Children(func() {
			menus(c, p, st, d, w)
			attachments(c, cp)
			input(c, p, st, d, disabled)
			ui.Row(c).Gap(8).MinWidth(0).Children(func() {
				if p.Phone {
					if nui.IconBtn(c, "picture", nui.T("Add photos"), 16).Clicked() {
						pick(p, st, true)
					}
				}
				attachLabel := nui.T("Attach images or files")
				if p.Phone {
					attachLabel = nui.T("Attach files")
				}
				if nui.IconBtn(c, "paperclip", attachLabel, 16).MarginLeft(-6).Clicked() {
					pick(p, st, false)
				}
				modelPill(c, p, st, d, w)
				modePill(c, p, a, nui.Can(w, "approve"))
				bypassPill(c, p, a)
				ui.Spacer(c)
				switch {
				case disabled:
					if nui.Btn(c, nui.T("Resume"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
						control(p, a.ID, "resume")
					}
				case working && cp.empty():
					if roundBtn(c, "stop", nui.T("Stop"), false).Clicked() {
						control(p, a.ID, "cancel")
					}
				default:
					b := roundBtn(c, "arrow.up", nui.T("Send"), cp.sending || cp.empty())
					b.Tooltip(nui.T("Send") + " (⏎)")
					if b.Clicked() && !cp.sending && !cp.empty() {
						send(p, st, d)
					}
				}
			})
		})
	})
}

// roundBtn is the send and stop button (.sendbtn): 32 round, the accent.
func roundBtn(c *ui.Context, icon, label string, off bool) ui.Element {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Size(32, 32).Radius(16).Background(k.Accent).TextColor(k.AccentFG).Center().Shrink(0).Label(label).Disabled(off)
	if off {
		b.Opacity(.35)
	} else if b.Hovered() {
		b.Opacity(.9)
	}
	return b.Children(func() {
		if icon == "stop" {
			nui.IconFill(c, "stop", 14)
		} else {
			nui.Icon(c, icon, 16)
		}
	})
}

// input is the draft: Enter sends (Shift+Enter breaks the line; on a
// phone Enter breaks it, the button sends); ↑↓ and Tab move in the slash
// and mention menus; a pasted image or file attaches.
func input(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, disabled bool) {
	k := nui.Tok(c)
	cp := &st.comp
	ph := nui.T("Send a message, paste or drop images and files, @ to mention another agent")
	if disabled {
		ph = nui.T("This session has stopped. Resume it to continue.")
	}
	svc := c.Services()
	in := ui.TextAreaBase(c.Key(st.id), &cp.text).Lines(2, 8).FontSize(nui.FS).LineHeight(1.5).TextColor(k.Text).
		Placeholder(ph).PlaceholderColor(k.Placeholder).Disabled(disabled).Label(nui.T("Send a message")).FillWidth()
	if in.Changed() {
		cp.sel = 0
	}
	// The mention being typed, and the one asked for by a key.
	caret, _ := in.TextSelection()
	ms, q := mentionAt(cp.text, caret)
	var who []client.Agent
	if ms >= 0 && cp.dismissed != cp.text {
		who = mentionable(d, nil, q)
	}
	st.comp.mentions = who
	st.comp.mentionStart = ms
	if cp.pickMention {
		cp.pickMention = false
		if len(who) > 0 {
			a := who[cp.sel%len(who)]
			in.ReplaceText(ms, caret, "@"+nui.RoleName(a)+" ")
		}
	}
	in.OnPaste(func(text string) bool {
		if text != "" {
			return false
		}
		data := svc.ReadClipboardData(transfer.FileList, transfer.URIList, transfer.PNG)
		if files, err := data.Files(); err == nil && len(files) > 0 {
			readFiles(p, st, files)
			return true
		}
		if b, err := data.Read(transfer.PNG); err == nil && len(b) > 0 {
			cp.add(newAttachment(fmt.Sprintf("pasted-%d.png", time.Now().Unix()), b))
			return true
		}
		return false
	})
	in.OnTextKey(func(tk ui.TextKey) bool {
		text := tk.Text()
		cmds := slashCommands(text, d.Commands)
		if cp.dismissed == text {
			cmds = nil
		}
		n := len(cmds)
		if n == 0 {
			n = len(cp.mentions)
		}
		if n > 0 && tk.Mods == 0 {
			switch tk.Key {
			case ui.KeyDown:
				cp.sel = (cp.sel + 1) % n
				return true
			case ui.KeyUp:
				cp.sel = (cp.sel + n - 1) % n
				return true
			case ui.KeyEscape:
				cp.dismissed = text
				return true
			case ui.KeyTab, ui.KeyEnter:
				if len(cmds) > 0 {
					tk.SetText("/" + cmds[cp.sel%len(cmds)].Name + " ")
				} else {
					cp.pickMention = true
				}
				return true
			}
		}
		if tk.Key == ui.KeyEnter && tk.Mods == 0 && !p.Phone {
			if !cp.sending && !(strings.TrimSpace(text) == "" && len(cp.ats) == 0) && !disabled {
				cp.text = text
				send(p, st, d)
				tk.SetText("")
			}
			return true
		}
		return false
	})
}

// menus are the slash commands and the mentions matching the draft.
func menus(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	cp := &st.comp
	cmds := slashCommands(cp.text, d.Commands)
	if cp.dismissed == cp.text {
		cmds = nil
	}
	if len(cmds) == 0 && len(cp.mentions) == 0 {
		return
	}
	nui.Card(c).Padding(4).Gap(1).MaxWidth(360).Children(func() {
		if len(cmds) > 0 {
			for i, cmd := range cmds {
				o := ui.ButtonBase(c.Key(cmd.Name)).Padding(6, 8).Gap(8).Radius(6).Justify(ui.Start).Label("/" + cmd.Name)
				if i == cp.sel%len(cmds) {
					o.Background(k.AccentSoft)
				} else if o.Hovered() {
					o.Background(k.Hover)
				}
				name := cmd.Name
				if o.Clicked() {
					cp.text = "/" + name + " "
				}
				o.Children(func() {
					ui.Text(c, "/"+cmd.Name).Font(nui.Mono).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).Shrink(0)
					ui.Text(c, cmd.Description).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(1)
				})
			}
			return
		}
		for i, a := range cp.mentions {
			o := ui.ButtonBase(c.Key(a.ID)).Padding(6, 8).Gap(8).Radius(6).Justify(ui.Start).Label("@" + nui.RoleName(a))
			if i == cp.sel%len(cp.mentions) {
				o.Background(k.AccentSoft)
			} else if o.Hovered() {
				o.Background(k.Hover)
			}
			if o.Clicked() {
				cp.sel, cp.pickMention = i, true
			}
			o.Children(func() {
				nui.Mark(c, a.Icon, a.ProgramName, 18)
				ui.Text(c, "@"+nui.RoleName(a)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).Shrink(0)
				ui.Text(c, a.ProgramName).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Shrink(1)
			})
		}
	})
}

// attachments are the composer's images (thumbnails) and files (chips
// with their sizes), each with its remove button.
func attachments(c *ui.Context, cp *composer) {
	k := nui.Tok(c)
	var imgs, files []int
	for i, at := range cp.ats {
		if at.image() {
			imgs = append(imgs, i)
		} else {
			files = append(files, i)
		}
	}
	remove := -1
	if len(imgs) > 0 {
		ui.Row(c).Gap(8).PaddingTop(6).Children(func() {
			for _, i := range imgs {
				at := cp.ats[i]
				ui.Box(c.Key(i)).Size(64, 48).Children(func() {
					if at.bmp != nil {
						ui.Image(c, at.bmp).Size(64, 48).Fit(ui.Cover).Radius(8)
					} else {
						ui.Box(c).Size(64, 48).Radius(8).Background(k.Well)
					}
					x := ui.ButtonBase(c).Absolute().Top(-6).Right(-6).Size(18, 18).Radius(9).Background(k.FieldBG).
						Shadow(0, 0, 0, 1, k.Hairline).Center().TextColor(k.Text2).Label(nui.T("Remove"))
					x.Children(func() { nui.Icon(c, "xmark", 10) })
					if x.Clicked() {
						remove = i
					}
				})
			}
		})
	}
	if len(files) > 0 {
		ui.Row(c).Gap(6).Wrap().Children(func() {
			for _, i := range files {
				at := cp.ats[i]
				if fileChip(c.Key(i), at.name, nui.SizeText(at.size), true) {
					remove = i
				}
			}
		})
	}
	if remove >= 0 {
		cp.ats = append(cp.ats[:remove:remove], cp.ats[remove+1:]...)
	}
}

// fileChip is a file attached (.fchip): its name, its size, and a remove
// button when removable; it reports a click on that button.
func fileChip(c *ui.Context, name, size string, removable bool) bool {
	k := nui.Tok(c)
	removed := false
	ui.Row(c).Height(28).MaxWidth(260).Padding(0, 6, 0, 9).Gap(6).Radius(8).Background(k.FieldBG).Border(1, k.Hairline).Shrink(0).Children(func() {
		nui.Icon(c, "doc", 13).TextColor(k.Text2)
		ui.Text(c, name).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(1)
		if size != "" {
			ui.Text(c, size).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
		}
		if removable {
			x := ui.ButtonBase(c).Size(18, 18).Radius(9).Center().TextColor(k.Text3).Label(nui.T("Remove"))
			if x.Hovered() {
				x.Background(k.Hover).TextColor(k.Text)
			}
			x.Children(func() { nui.Icon(c, "xmark", 10) })
			removed = x.Clicked()
		}
	})
	return removed
}

// pickFiles opens the system's file dialog; images: photos only (the
// phone's photo library). Tests replace it.
var pickFiles = systemPick

// pick has the person choose files to attach.
func pick(p *nui.Page, st *state, images bool) {
	go func() {
		paths, err := pickFiles(images)
		p.App.Update(func() {
			if err != nil {
				p.App.Toast(nui.ErrText(err))
				return
			}
			readFiles(p, st, paths)
		})
	}()
}

// send sends the draft and what is attached; the composer empties at once
// and gets its draft back if the message did not go.
func send(p *nui.Page, st *state, d *client.SessionDetail) {
	cp := &st.comp
	in := client.PromptInput{Text: cp.text}
	for _, at := range cp.ats {
		if at.image() {
			in.Images = append(in.Images, client.ImageInput{Data: at.data, Mime: at.mime})
		} else {
			in.Files = append(in.Files, client.FileInput{Name: at.name, Data: at.data})
		}
	}
	text, ats := cp.text, cp.ats
	cp.text, cp.ats, cp.sending, cp.sel, cp.dismissed = "", nil, true, 0, ""
	id := d.Agent.ID
	st.list.ScrollToEnd()
	p.App.Do(func(ctx context.Context, s client.Source) error {
		err := s.Prompt(ctx, id, in)
		p.App.Update(func() {
			cp.sending = false
			if err != nil && cp.text == "" && len(cp.ats) == 0 {
				cp.text, cp.ats = text, ats
			}
		})
		return err
	}, func() { p.App.Reload("session:" + id) })
}

// control stops, cancels or resumes the session.
func control(p *nui.Page, id, action string) {
	p.App.Do(func(ctx context.Context, s client.Source) error { return s.Control(ctx, id, action) },
		func() { p.App.Reload("session:" + id) })
}

// ── The pills ───────────────────────────────────────────────

// pill is the composer's pill button (.pillpick): 28 high, round, a
// hairline rim.
func pill(c *ui.Context, label string, gold bool) ui.Element {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Height(28).Padding(0, 10).Gap(6).Radius(14).Border(1, k.Hairline).TextColor(k.Text2).
		MinWidth(0).MaxWidth(280).Shrink(1).Label(label)
	if gold {
		b.BorderColor(k.Gold.Alpha(.6)).TextColor(k.GoldFG)
	}
	if b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	return b
}

// modes are the permission modes (approvals.tsx modes).
var modes = [][3]string{
	{"ask", "Ask every step", "The agent asks before each command and edit."},
	{"edits", "Auto-allow edits", "Edits in its worktree go ahead; commands still ask."},
	{"plan", "Read-only plan", "It reads and plans; nothing is changed."},
}

// modePill is the permission mode; bypass asks for how long.
func modePill(c *ui.Context, p *nui.Page, a client.Agent, may bool) {
	cur := a.Mode
	if cur == "" {
		cur = "ask"
	}
	icon, label := "checkmark.shield", nui.T("Ask every step")
	switch cur {
	case "plan":
		icon = "eye"
	case "edits":
		icon = "code"
	case "bypass":
		icon = "bolt"
	}
	for _, m := range modes {
		if m[0] == cur {
			label = nui.T(m[1])
		}
	}
	if cur == "bypass" {
		label = "bypass"
	}
	b := pill(c, label, cur == "bypass").Disabled(!may).Tooltip(nui.T("Permission mode"))
	b.Children(func() {
		nui.Icon(c, icon, 13)
		ui.Text(c, label).FontSize(nui.FSSm).SingleLine().Shrink(1)
		nui.Icon(c, "chevron.down", 12)
	})
	if !may {
		return
	}
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, md := range modes {
			if m.Item(nui.T(md[1])).Radio(cur == md[0]).Subtitle(nui.T(md[2])).Chosen() {
				setMode(p, a.ID, md[0], 0)
			}
		}
		m.Separator()
		hint := nui.T("Everything goes ahead without asking, except dangerous operations.")
		for _, o := range []struct {
			label string
			min   int
		}{{"bypass · 30 minutes", 30}, {"bypass · 2 hours", 120}, {"bypass · until I revoke it", 0}} {
			on := cur == "bypass" && ((o.min == 0) == a.ModeUntil.IsZero())
			if m.Item(nui.T(o.label)).Radio(on && (o.min != 120)).Subtitle(hint).Chosen() {
				setMode(p, a.ID, "bypass", o.min)
			}
		}
	})
}

// bypassPill is the gold sign of a session in bypass, with its revoke.
func bypassPill(c *ui.Context, p *nui.Page, a client.Agent) {
	if a.Mode != "bypass" {
		return
	}
	k := nui.Tok(c)
	ui.Row(c).Height(22).Padding(0, 4, 0, 8).Gap(4).Radius(999).Background(k.Gold.Alpha(.12)).Shrink(0).
		Tooltip(nui.T("Everything goes ahead without asking, except dangerous operations.")).Children(func() {
		left := ""
		if !a.ModeUntil.IsZero() {
			min := int(math.Max(0, math.Ceil(time.Until(a.ModeUntil).Minutes())))
			left = " · " + nui.T("{0} min left", min)
		}
		ui.Text(c, "bypass"+left).FontSize(nui.FSXs).FontWeight(600).TextColor(k.GoldFG)
		x := ui.ButtonBase(c).Size(16, 16).Radius(8).Center().TextColor(k.GoldFG).Label(nui.T("Revoke bypass")).Tooltip(nui.T("Revoke bypass"))
		x.Children(func() { nui.Icon(c, "xmark", 10) })
		if x.Clicked() {
			setMode(p, a.ID, "ask", 0)
		}
	})
}

func setMode(p *nui.Page, id, mode string, minutes int) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		ap, ok := s.(client.Approver)
		if !ok {
			return client.ErrUnsupported
		}
		return ap.SetMode(ctx, id, mode, minutes)
	}, func() { p.App.Reload("session:" + id) })
}

// ── The model pill ──────────────────────────────────────────

type modelItem struct {
	id, name  string
	pool, own bool
}

type vendor struct {
	key, icon string
	items     []modelItem
}

// modelPill is the agent and its model; it opens the models grouped by
// vendor, with search, each vendor's quota left, and whether a model comes
// from a subscription or a pool. Choosing one continues the conversation
// there (the same agent with the full history, or another agent with a
// summary).
func modelPill(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	a := d.Agent
	cp := &st.comp
	var models []client.ModelInfo
	if w != nil {
		models = w.Models
	}
	iconOf := func(id string) string {
		for _, m := range models {
			if m.ID == id {
				return m.Icon
			}
		}
		return ""
	}
	cur := iconOf(a.Model)
	if cur == "" {
		cur = a.Icon
	}
	model := a.Model
	if model == "" {
		model = nui.T("agent's own model")
	}
	label := a.ProgramName + " · " + model
	b := pill(c, label, false).Disabled(!nui.Can(w, "full")).Tooltip(nui.T("Agent and model"))
	if cp.modelOpen {
		b.Background(k.Hover)
	}
	b.Children(func() {
		nui.Logo(c, cur, a.ProgramName, 14)
		ui.Text(c, label).FontSize(nui.FSSm).SingleLine().Shrink(1)
		nui.Icon(c, "chevron.down", 12)
	})
	if b.Clicked() {
		cp.modelOpen = !cp.modelOpen
	}
	ui.PopoverBase(c, b, &cp.modelOpen, func(panel ui.Element) {
		bg := ui.RGBA(255, 255, 255, .97)
		if k.Dark {
			bg = ui.RGBA(40, 40, 44, .97)
		}
		panel.Margin(6, 0, 6, 0).Width(320).MaxHeight(480).Padding(6).Gap(2).Radius(nui.RTile).Background(bg).
			Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow)
		modelMenu(c, p, st, d, w, models, iconOf)
	})
}

func modelMenu(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace, models []client.ModelInfo, iconOf func(string) string) {
	k := nui.Tok(c)
	a := d.Agent
	cp := &st.comp
	var groups []*vendor
	byKey := map[string]*vendor{}
	push := func(key string, it modelItem) {
		v := byKey[key]
		if v == nil {
			v = &vendor{key: key, icon: key}
			byKey[key] = v
			groups = append(groups, v)
		}
		for _, x := range v.items {
			if x.id == it.id {
				return
			}
		}
		v.items = append(v.items, it)
	}
	for _, m := range d.Models {
		key := iconOf(m.Value)
		pool := strings.HasPrefix(m.Value, "group/")
		if pool {
			key = "group"
		} else if key == "" {
			key = a.Icon
		}
		name := m.Name
		if name == "" {
			name = m.Value
		}
		push(key, modelItem{id: m.Value, name: name, pool: pool, own: true})
	}
	for _, m := range models {
		key := m.Icon
		if m.Group {
			key = "group"
		} else if key == "" {
			key = "other"
		}
		push(key, modelItem{id: m.ID, name: m.ID, pool: m.Group})
	}
	vendorName := func(icon string) string {
		if icon == "group" {
			return nui.T("Pools")
		}
		if w != nil {
			for _, pr := range w.Programs {
				if pr.Icon == icon {
					return pr.Name
				}
			}
			for _, ac := range w.Accounts {
				if ac.Icon == icon {
					return ac.Provider
				}
			}
		}
		return icon
	}
	quota := func(icon string) string {
		if w == nil {
			return ""
		}
		left, any := 0.0, false
		for _, ac := range w.Accounts {
			if ac.Icon != icon || len(ac.Windows) == 0 {
				continue
			}
			used := 0.0
			for _, wd := range ac.Windows {
				used = math.Max(used, wd.UsedPercent)
			}
			left, any = math.Max(left, 100-used), true
		}
		if !any {
			return ""
		}
		return nui.T("{0}% left", int(math.Max(0, math.Round(left))))
	}
	progFor := func(icon string) string {
		if w != nil {
			for _, pr := range w.Programs {
				if pr.Installed && pr.Icon == icon {
					return pr.ID
				}
			}
		}
		return a.Program
	}
	first := iconOf(a.Model)
	if first == "" {
		first = a.Icon
	}
	sort.SliceStable(groups, func(i, j int) bool {
		rank := func(v *vendor) int {
			switch v.key {
			case first:
				return 0
			case "group":
				return 2
			}
			return 1
		}
		return rank(groups[i]) < rank(groups[j])
	})
	q := strings.ToLower(strings.TrimSpace(cp.modelQ))
	ui.Row(c).Height(32).Padding(0, 8).Gap(6).Radius(nui.RBtn).Background(k.Well).Shrink(0).Children(func() {
		nui.Icon(c, "search", 13).TextColor(k.Text3)
		ui.TextInputBase(c, &cp.modelQ).Grow(1).FontSize(nui.FSSm).Placeholder(nui.T("Search models")).AutoFocus().Label(nui.T("Search models"))
	})
	nui.Scroll(c).Shrink(1).Children(func() {
		shown := 0
		for _, v := range groups {
			var items []modelItem
			for _, it := range v.items {
				if q == "" || strings.Contains(strings.ToLower(it.name+" "+vendorName(v.icon)), q) {
					items = append(items, it)
				}
			}
			if len(items) == 0 {
				continue
			}
			shown++
			v := v
			ui.Row(c.Key("g"+v.key)).Padding(8, 10, 4, 10).Children(func() {
				ui.Text(c, vendorName(v.icon)).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text3).Grow(1)
				if v.icon != "group" {
					ui.Text(c, quota(v.icon)).FontSize(nui.FSXs).TextColor(k.Text3)
				}
			})
			for _, it := range items {
				it := it
				on := it.id == a.Model
				o := ui.ButtonBase(c.Key(v.key+"/"+it.id)).MinHeight(32).Padding(0, 10, 0, 6).Gap(8).Radius(nui.RBtn).Justify(ui.Start).Label(it.name)
				if o.Hovered() {
					o.Background(k.Hover)
				}
				if o.Clicked() {
					cp.modelOpen = false
					prog := a.Program
					if !it.own {
						prog = progFor(v.icon)
					}
					how := "summary"
					if prog == a.Program {
						how = "full"
					}
					goTo(p, func(ctx context.Context, s client.Source) (string, error) {
						t, err := teamOps(s)
						if err != nil {
							return "", err
						}
						return t.Handoff(ctx, a.ID, client.HandoffInput{Agent: prog, Model: it.id, How: how})
					})
				}
				o.Children(func() {
					ui.Box(c).Width(16).Shrink(0).TextColor(k.AccentInk).Children(func() {
						if on {
							nui.Icon(c, "check", 13)
						}
					})
					if v.icon != "group" {
						nui.Logo(c, v.icon, "", 14)
					} else {
						nui.Icon(c, "people", 14)
					}
					t := ui.Text(c, it.name).FontSize(nui.FS).TextColor(k.Text).SingleLine().Grow(1).Shrink(1)
					if on {
						t.FontWeight(600)
					}
					src, fg, bg := nui.T("Subscription"), k.Text3, k.Well
					if it.pool {
						src, fg, bg = nui.T("Pool"), k.AccentInk, k.AccentSoft
					}
					ui.Text(c, src).FontSize(nui.FS2xs).TextColor(fg).Padding(1, 6).Radius(6).Background(bg).Shrink(0)
				})
			}
		}
		if shown == 0 {
			ui.Text(c, nui.T("No matches")).FontSize(nui.FSSm).TextColor(k.Text3).Padding(10)
		}
	})
}
