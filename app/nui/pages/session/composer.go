package session

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// composer is the composer's state: the draft, what is attached, the
// menus open.
type composer struct {
	text    string
	ats     nui.Attachments
	sel     int // the slash or mention menu's highlighted row
	sending bool
	// stopHold: Send was clicked and the round button became Stop under
	// the pointer; Stop takes no click until the pointer has left it.
	stopHold bool
	sent     *sentMsg // the message last sent, until the Hub has it

	// Asked by a key between frames, done by the next frame: insert the
	// highlighted mention.
	pickMention bool
	// dismissed: Escape closed the slash or mention menu for this text.
	dismissed string
	// The agents matching the mention being typed, and where it starts.
	mentions     []client.Agent
	mentionStart int
	// The files of the worktree matching the mention being typed (fileQ is
	// what they were asked for), and the paths chosen from them for the
	// draft.
	fileHits []string
	fileQ    string
	// fileAsked: the files for fileQ were asked for ("" is a query too: a
	// bare "@" lists the worktree's first files).
	fileAsked bool
	picked    []string

	modelOpen bool
	err       string
}

func (cp *composer) empty() bool { return strings.TrimSpace(cp.text) == "" && len(cp.ats.List) == 0 }

// menuShown: a menu of the composer is open (slash commands, mentions, files,
// the model's), and Escape is its.
func (cp *composer) menuShown(d *client.SessionDetail) bool {
	cmds := slashCommands(cp.text, d.Commands)
	return cp.modelOpen || ((len(cmds) > 0 || len(cp.mentions) > 0 || len(cp.fileHits) > 0) && cp.dismissed != cp.text)
}

// slashCommands are the commands matching a draft that is only "/…", eight
// at most: Paddock's /btw first (side.go), then the agent's.
func slashCommands(text string, cmds []client.Command) []client.Command {
	if !strings.HasPrefix(text, "/") || strings.ContainsAny(text, " \n") {
		return nil
	}
	var out []client.Command
	for _, c := range withBtw(cmds) {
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

// maxFileHits is how many files the mention menu offers.
const maxFileHits = 8

// teamTarget is the teammate a draft starting with "@Name " is for, and
// the rest of it: such a message goes to that agent, not to this session.
// A mention further in is plain text.
func teamTarget(d *client.SessionDetail, text string) (client.Agent, string, bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "@") {
		return client.Agent{}, "", false
	}
	// A name can have spaces (the menu inserts it whole): the longest
	// name that the draft starts with, then a space, wins.
	var to client.Agent
	var rest string
	best := 0
	for _, a := range d.Team {
		if a.ID == d.Agent.ID || a.Role == client.RoleSubagent || a.TaskID != d.Agent.TaskID {
			continue
		}
		for _, name := range []string{a.Name, nui.RoleName(a)} {
			n := len(name)
			if n <= best || len(text) <= n+1 || !strings.EqualFold(text[1:1+n], name) {
				continue
			}
			if r, _ := utf8.DecodeRuneInString(text[1+n:]); unicode.IsSpace(r) {
				to, rest, best = a, strings.TrimSpace(text[1+n:]), n
			}
		}
	}
	return to, rest, best > 0
}

// mentionedPaths are the chosen files the draft still mentions.
func mentionedPaths(text string, picked []string) []string {
	var out []string
	words := strings.Fields(text)
	for _, p := range picked {
		for _, w := range words {
			if w == "@"+p {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// findFiles asks for the worktree's files matching q; they arrive in
// cp.fileHits if q is still what is being typed.
func findFiles(p *nui.Page, cp *composer, id, q string) {
	cp.fileQ, cp.fileHits, cp.fileAsked = q, nil, true
	get := func() []string {
		ff, ok := p.App.Backend().Source().(client.SessionAPI)
		if !ok {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		list, err := ff.SessionFiles(ctx, id, q)
		if err != nil {
			return nil
		}
		if len(list) > maxFileHits {
			list = list[:maxFileHits]
		}
		return list
	}
	got := func(list []string) {
		if cp.fileQ == q {
			cp.fileHits = list
		}
	}
	if nui.SyncReads {
		got(get())
		return
	}
	go func() {
		list := get()
		p.App.Update(func() { got(list) })
	}()
}

// composerView is the composer (session.tsx Composer): a large rounded
// glass card at the bottom. The input on top; under it attach, the agent
// and model pill and the permission-mode pill on the left, and a round
// send button on the right that is Stop while the agent works and its
// draft is empty; with a draft, Send then says how it will go (Queue or
// Steer) and has the other ways in a menu.
func composerView(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	pageStateOf(p.App).pillPhone = p.Phone
	cp := &st.comp
	a := d.Agent
	outer := ui.Column(c).Shrink(0).Padding(8, 24, 20, 24).AlignItems(ui.Center)
	if p.Phone {
		outer.Padding(8, 12, 12, 12)
	}
	if nui.IsHistory(a) {
		// Hand-off history is read only: the work goes on in the
		// conversation that took it over.
		outer.Padding(16).Children(func() { handedOn(c, p, a) })
		return
	}
	if !nui.Can(w, "full") {
		msg := nui.T("This device can only view. Sending needs full permission.")
		if nui.Can(w, "approve") {
			msg = nui.T("This device can view and approve. Sending needs full permission.")
		}
		outer.Padding(16).Children(func() { nui.Faint(c, msg).TextAlign(ui.Center) })
		return
	}
	// A stopped conversation takes a message: sending one resumes it first
	// (Live.Prompt); the Resume button is the other way.
	stopped := a.Status == client.StatusStopped || a.Status == "exited"
	working := a.Status == client.StatusRunning || d.Busy
	outer.Children(func() {
		// The messages queued sit on the composer's top edge, part of it
		// (worknow.go).
		queued := len(d.Queue) > 0
		if queued {
			queueOnComposer(c, p, st, d)
		}
		box := nui.Glass(c, ui.Column(c)).Radius(22).Padding(12, 12, 8, 16).Gap(8).FillWidth().MaxWidth(760)
		if queued {
			box.Radius(0, 0, 22, 22)
		}
		pageStateOf(p.App).composerTop = box.Bounds().Y // last frame's: the pills' menus open above it
		// A narrow composer's pills are their icons (last frame's width).
		pageStateOf(p.App).pillLevel, pageStateOf(p.App).pillFold = pillsFor(c, p, d, box.LayoutBounds().W-30, stopped, working, !cp.empty()) // in its padding and rim
		pageStateOf(p.App).pillNarrow = pageStateOf(p.App).pillLevel >= 3
		box.Children(func() {
			nui.AttachmentsView(c, &cp.ats)
			input(c, p, st, d, stopped, working)
			row := ui.Row(c).Gap(8).MinWidth(0)
			if p.Phone {
				pageStateOf(p.App).pillsCut[a.ID] = row.Truncated()
				row.Gap(4) // two attach buttons and three pills in a phone's width
			}
			row.Children(func() {
				// A phone's row with Stop, Queue and its chevron in it (the
				// agent works and a draft waits) has room for one attach
				// button: the two are its menu.
				one := p.Phone && working && !cp.empty()
				if one {
					nui.IconBtn(c, "plus", nui.T("Attach"), 16).PopoverMenuButton(func(m *ui.Menu) {
						if m.Item(nui.T("Add photos")).Chosen() {
							cp.ats.Pick(p.App, true)
						}
						if m.Item(nui.T("Attach files")).Chosen() {
							cp.ats.Pick(p.App, false)
						}
					}, nui.MenuLook(c))
				} else if p.Phone {
					if nui.IconBtn(c, "picture", nui.T("Add photos"), 16).Clicked() {
						cp.ats.Pick(p.App, true)
					}
				}
				attachLabel := nui.T("Attach images or files")
				if p.Phone {
					attachLabel = nui.T("Attach files")
				}
				if !one {
					// On a phone the two buttons' 44 pt touch areas must not overlap
					// (a finger on the picture attached files): 44 pt between centres.
					clip := nui.IconBtn(c, "paperclip", attachLabel, 16)
					if p.Phone {
						clip.MarginLeft(10)
					} else {
						clip.MarginLeft(-6)
					}
					if clip.Clicked() {
						cp.ats.Pick(p.App, false)
					}
				}
				pills := func() {
					modelPill(c, p, st, d, w)
					// Switching modes is a full device's (the Hub's relay keeps
					// POST /v1/sessions/…/mode to them).
					modePill(c, p, a, nui.Can(w, "full"))
					effortPill(c, p, d, nui.Can(w, "full"))
					optionsPill(c, p, d, nui.Can(w, "full"))
				}
				if p.Phone {
					// Queue and its chevron take a finger's width each: the
					// pills give way under them rather than over each other.
					// The row clips, so it reaches 8 above and below the
					// pills, as their 44 high touch areas do (touchPill).
					// It takes the row's spare room (it is the row's spacer),
					// and the pills that room cannot hold at their own width
					// go into the "…" menu, from the right (phoneFold).
					pr := ui.Row(c).Gap(4).MinWidth(0).Basis(0).Grow(1).Shrink(1).Clip().Padding(8, 0).Margin(-8, 0)
					pageStateOf(p.App).pillFold, pageStateOf(p.App).pillLevel = phoneFold(c, p, d, pr.LayoutBounds().W)
					pr.Children(pills)
				} else {
					// The pills in a row of their own: whether their text is
					// cut is theirs, not the working line's beside them (which
					// is cut to the room left, worknow.go).
					pr := ui.Row(c).Gap(8).MinWidth(0).Shrink(1)
					pageStateOf(p.App).pillsCut[a.ID] = pr.Truncated()
					pr.Children(pills)
				}
				if working || bgRuns(d) {
					composerWork(c, p, st, d) // worknow.go
				} else if !p.Phone {
					ui.Spacer(c)
				}
				if stopped && a.HandedTo != "" {
					if nui.Btn(c, nui.HandedOffText(a.HandedToName), "", nui.BtnGhost, nui.BtnSm).Clicked() {
						p.Go("/session/" + a.HandedTo)
					}
				} else if stopped {
					if nui.Btn(c, nui.T("Resume"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
						control(p, a.ID, "resume")
					}
				}
				switch {
				default:
					// While a turn runs the button is Stop; with a draft, Send
					// says how what is typed goes (Stop and send in its menu).
					if working && !cp.empty() {
						sendWorking(c, p, st, d)
						break
					}
					if working && !cp.sending {
						stopBtn(c, p, st, d) // worknow.go
						break
					}
					b := roundBtn(c, "arrow.up", nui.T("Send"), cp.sending || cp.empty())
					b.Tooltip(nui.T("Send") + " (⏎)")
					if b.Clicked() && !cp.sending && !cp.empty() {
						cp.stopHold = true
						send(p, st, d)
					}
				}
			})
		})
		menus(c, p, st, d, w, box)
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

// workingDelivery is how a message sent while the agent works goes: as
// the setting says (queued, unless the person chose to steer and the
// agent takes that), or, with other, the other of the two.
func workingDelivery(p *nui.Page, d *client.SessionDetail, other bool) string {
	steer := p.App.Settings().WorkingEnter == client.DeliverSteer
	if other {
		steer = !steer
	}
	if steer && d.Steer {
		return client.DeliverSteer
	}
	return client.DeliverQueue
}

// sendWorking is Send while the agent works: the button does what Enter
// does and says so (Queue or Steer); the chevron beside it has the other
// ways, and says once why an agent that cannot be steered has no Steer.
func sendWorking(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	k := nui.Tok(c)
	cp := &st.comp
	how := workingDelivery(p, d, false)
	label := nui.T("Queue")
	if how == client.DeliverSteer {
		label = nui.T("Steer")
	}
	// A phone's are a finger high.
	h, w := float32(32), float32(26)
	if p.Phone {
		h, w = 44, 44
	}
	// One button in two parts: no gap between them, a hairline of the
	// button's own text colour marks where the chevron starts.
	ui.Row(c).Gap(0).Shrink(0).Children(func() {
		b := ui.ButtonBase(c).Height(h).Padding(0, 8, 0, 14).Radius(h/2, 0, 0, h/2).Background(k.Accent).TextColor(k.AccentFG).
			Center().Shrink(0).Label(label).Disabled(cp.sending).Tooltip(label + " (⏎)")
		if cp.sending {
			b.Opacity(.35)
		} else if b.Hovered() {
			b.Opacity(.9)
		}
		b.Children(func() { ui.Text(c, label).FontSize(nui.FSSm).FontWeight(600) })
		if b.Clicked() && !cp.sending {
			sendAs(p, st, d, how)
		}
		ui.Box(c).Size(1, h).Background(k.Accent).Shrink(0).Children(func() {
			ui.Box(c).Size(1, h*.5).MarginTop(h * .25).Background(k.AccentFG.Alpha(.35))
		})
		m := ui.ButtonBase(c).Size(w, h).Radius(0, h/2, h/2, 0).Background(k.Accent).TextColor(k.AccentFG).Center().Shrink(0).
			Label(nui.T("More ways to send")).Tooltip(nui.T("More ways to send")).Disabled(cp.sending)
		if cp.sending {
			m.Opacity(.35)
		} else if m.Hovered() {
			m.Opacity(.9)
		}
		m.Children(func() { nui.Icon(c, "chevron.down", 14) })
		m.PopoverMenuButton(func(mn *ui.Menu) {
			if mn.Item(nui.T("Queue")).Subtitle(nui.T("After this turn")).Chosen() {
				sendAs(p, st, d, client.DeliverQueue)
			}
			if d.Steer && mn.Item(nui.T("Steer now")).Subtitle(nui.T("Into this turn, at its next step")).Chosen() {
				sendAs(p, st, d, client.DeliverSteer)
			}
			if mn.Item(nui.T("Stop and send")).Subtitle(nui.T("Stop this turn, then send")).Chosen() {
				sendAs(p, st, d, client.DeliverInterrupt)
			}
			if !d.Steer {
				mn.Separator()
				mn.Item(nui.T("{0} reads messages only between turns", d.Agent.ProgramName)).Disabled(true)
			}
		}, nui.MenuLook(c))
	})
}

// input is the draft: Enter sends (Shift+Enter breaks the line; on a
// phone Enter breaks it, the button sends); while the agent works Enter
// sends the way the setting says and ⌘/Ctrl+Enter the other way; ↑↓ and
// Tab move in the slash and mention menus; a pasted image or file
// attaches.
func input(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, stopped, working bool) {
	k := nui.Tok(c)
	cp := &st.comp
	ph := nui.T("Message, drop files, or @ a file or agent")
	if p.Phone {
		ph = nui.T("Send a message") // the buttons under it say the rest
	}
	if stopped {
		ph = nui.T("Send a message to resume this conversation")
	}
	in := ui.TextAreaBase(c.Key(st.id), &cp.text).Lines(2, 8).FontSize(nui.FS).LineHeight(1.5).TextColor(k.Text).
		Placeholder(ph).PlaceholderColor(k.Placeholder).Label(nui.T("Send a message")).FillWidth()
	nui.Vertical(in, nil) // in a row of columns, a gesture down scrolls it, not the row
	if len(d.Items) == 0 && !d.Busy && !stopped {
		in.AutoFocus() // a conversation started with nothing said: it waits for the first message
	}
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
	// Files of the worktree, for a mention that has a path's start.
	if ms >= 0 && cp.dismissed != cp.text {
		if !cp.fileAsked || cp.fileQ != q {
			findFiles(p, cp, st.id, q)
		}
	} else {
		cp.fileQ, cp.fileAsked = "", false
		cp.fileHits = nil
	}
	if cp.pickMention {
		cp.pickMention = false
		if i := cp.sel % max(1, len(who)+len(cp.fileHits)); i < len(who) {
			in.ReplaceText(ms, caret, "@"+nui.RoleName(who[i])+" ")
		} else if i-len(who) < len(cp.fileHits) {
			f := cp.fileHits[i-len(who)]
			in.ReplaceText(ms, caret, "@"+f+" ")
			cp.picked = append(cp.picked, f)
			cp.fileQ, cp.fileHits, cp.fileAsked = "", nil, false
		}
	}
	in.OnPaste(cp.ats.Paste(c, p.App))
	in.OnTextKey(func(tk ui.TextKey) bool {
		text := tk.Text()
		cmds := slashCommands(text, d.Commands)
		if cp.dismissed == text {
			cmds = nil
		}
		n := len(cmds)
		if n == 0 {
			n = len(cp.mentions) + len(cp.fileHits)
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
		if tk.Key == ui.KeyEnter && (tk.Mods == 0 || tk.Mods == ui.Cmd) && !p.Phone {
			if !cp.sending && !(strings.TrimSpace(text) == "" && len(cp.ats.List) == 0) {
				cp.text = text
				how := ""
				if working {
					how = workingDelivery(p, d, tk.Mods != 0)
				}
				sendAs(p, st, d, how)
				tk.SetText("")
			}
			return true
		}
		return false
	})
}

// menus are the slash commands and the mentions matching the draft: a
// panel over the conversation on the composer's top edge, as wide as the
// composer, scrolling when its rows are more than the room above it (the
// box keeps its height; on a phone the keyboard stays under the box). A
// press outside it or Escape closes it for this text.
func menus(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace, box ui.Element) {
	cp := &st.comp
	cmds := slashCommands(cp.text, d.Commands)
	if cp.dismissed == cp.text {
		cmds = nil
	}
	if len(cmds) == 0 && len(cp.mentions) == 0 && len(cp.fileHits) == 0 {
		return
	}
	n := len(cp.mentions) + len(cp.fileHits)
	bw := box.Bounds() // last frame's
	if bw.W <= 0 {
		return
	}
	top, _, _, _ := c.SafeArea()
	room := min(280, bw.Y-top-8)
	k := nui.Tok(c)
	ui.Overlay(c, func() {
		// Opaque: the conversation under it does not show through its rows.
		panel := ui.Column(c).Width(bw.W).MaxHeight(max(room, 88)).Radius(nui.RCard).Clip().
			Background(k.FrostBG.Over(k.SheetBG)).Border(1, k.FrostBorder).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .14)).
			AttachTo(box, ui.AnchorTopLeft, ui.AnchorBottomLeft).MarginBottom(6).Label(nui.T("Commands and mentions"))
		if panel.PressedOutside() {
			cp.dismissed = cp.text
		}
		panel.Children(func() {
			nui.Scroll(c).Shrink(1).MinHeight(0).Children(func() {
				ui.Column(c).Padding(4).Gap(1).Children(func() { menuRows(c, st, cmds, n) })
			})
		})
	})
}

// menuRows are the rows of the composer's menu: the commands, or the
// agents and the files a mention may name.
func menuRows(c *ui.Context, st *state, cmds []client.Command, n int) {
	k := nui.Tok(c)
	cp := &st.comp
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
				if cmd.Name == btwCmd { // Paddock's, not the agent's
					ui.Text(c, "Paddock").FontSize(nui.FS2xs).TextColor(k.AccentInk).Padding(1, 6).Radius(6).Background(k.AccentSoft).Shrink(0)
				}
			})
		}
		return
	}
	for i, a := range cp.mentions {
		o := ui.ButtonBase(c.Key(a.ID)).Padding(6, 8).Gap(8).Radius(6).Justify(ui.Start).Label("@" + nui.RoleName(a))
		if i == cp.sel%n {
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
	for j, f := range cp.fileHits {
		i := len(cp.mentions) + j
		o := ui.ButtonBase(c.Key("f:"+f)).Padding(6, 8).Gap(8).Radius(6).Justify(ui.Start).Label("@" + f)
		if i == cp.sel%n {
			o.Background(k.AccentSoft)
		} else if o.Hovered() {
			o.Background(k.Hover)
		}
		if o.Clicked() {
			cp.sel, cp.pickMention = i, true
		}
		o.Children(func() {
			nui.Icon(c, "doc", 14).TextColor(k.Text3)
			ui.Text(c, f).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(1)
		})
	}
}

// send sends the draft and what is attached; the composer empties at once
// and gets its draft back if the message did not go.
func send(p *nui.Page, st *state, d *client.SessionDetail) { sendAs(p, st, d, "") }

// sendAs is send with how the message reaches an agent that is working
// (a client.Deliver constant; empty queues it).
func sendAs(p *nui.Page, st *state, d *client.SessionDetail, how string) {
	cp := &st.comp
	if q, ok := btwQuestion(cp.text); ok {
		// "/btw …" is a side question: not for this conversation (side.go).
		cp.text, cp.sel, cp.dismissed = "", 0, ""
		askSide(p, st, q)
		return
	}
	if to, rest, ok := teamTarget(d, cp.text); ok && (rest != "" || len(cp.ats.List) > 0) {
		sendTeam(p, st, d, to, rest)
		return
	}
	in := client.PromptInput{Text: cp.text, Paths: mentionedPaths(cp.text, cp.picked), Delivery: how}
	for _, at := range cp.ats.List {
		if at.Image() {
			in.Images = append(in.Images, client.ImageInput{Data: at.Data, Mime: at.Mime})
		} else {
			in.Files = append(in.Files, client.FileInput{Name: at.Name, Data: at.Data})
		}
	}
	// One id for the message, kept by Retry: the Hub takes it once.
	in.ID = fmt.Sprintf("m%x", time.Now().UnixNano())
	m := &sentMsg{in: in, text: cp.text, ats: cp.ats, picked: cp.picked, users: userItems(d.Items),
		resuming: d.Agent.Status == client.StatusStopped}
	cp.text, cp.ats, cp.picked, cp.sel, cp.dismissed = "", nui.Attachments{}, nil, 0, ""
	st.list.ScrollToEnd()
	deliver(p, st, d.Agent.ID, m)
}

// sentMsg is the person's message on its way: shown at the end of the
// conversation as "Sending…" until the Hub has it, or "Not sent", with
// Retry, when it refused it or could not be reached.
type sentMsg struct {
	in     client.PromptInput
	text   string
	ats    nui.Attachments
	picked []string
	err    string // why it was not sent; "" while sending
	// delivered: the Hub took it (at then); it stays shown until the
	// conversation has it (sentArrived), or sentWait has gone by. users is
	// how many of the person's messages the conversation had before it.
	delivered bool
	at        time.Time
	users     int
	// resuming: the agent was stopped, so it starts first
	resuming bool
}

// sentWait is how long a message the Hub took stays shown while its
// conversation does not have it yet.
const sentWait = 20 * time.Second

// userItems counts the person's messages among items.
func userItems(items []client.Item) int {
	n := 0
	for i := range items {
		if items[i].Kind == "user" {
			n++
		}
	}
	return n
}

// sentArrived: the conversation has m now (the Hub's own message took
// its place), or m has waited sentWait since the Hub took it.
func sentArrived(items []client.Item, m *sentMsg) bool {
	if !m.delivered {
		return false
	}
	if userItems(items) > m.users || time.Since(m.at) > sentWait {
		return true
	}
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Kind == "user" {
			return m.text != "" && strings.TrimSpace(items[i].Text) == strings.TrimSpace(m.text) && !items[i].Time.Before(m.at.Add(-time.Minute))
		}
	}
	return false
}

// sentQueued: the Hub took m and put it in the queue (the agent is in a
// turn): the queue's line shows it, and "Sending…" under the conversation
// as well would show the one message twice.
func sentQueued(queue []client.QueuedPrompt, m *sentMsg) bool {
	if !m.delivered {
		return false
	}
	for i := range queue {
		q := &queue[i]
		if q.Time.Before(m.at.Add(-time.Minute)) {
			continue
		}
		if strings.TrimSpace(q.Text) == strings.TrimSpace(m.text) && (m.text != "" || q.Images+q.Files > 0) {
			return true
		}
	}
	return false
}

// deliver sends m to the session and keeps it shown until it is in.
func deliver(p *nui.Page, st *state, id string, m *sentMsg) {
	cp := &st.comp
	cp.sent, cp.sending, m.err = m, true, ""
	p.App.Do(func(ctx context.Context, s client.Source) error {
		err := s.Prompt(ctx, id, m.in)
		p.App.Update(func() {
			cp.sending = false
			if cp.sent != m {
				return
			}
			if err != nil {
				m.err = nui.ErrText(err)
			} else {
				// shown until the conversation has it: taken away now,
				// it was gone a moment before the Hub's copy came
				m.delivered, m.at = true, time.Now()
			}
		})
		return err
	}, func() { p.App.Reload("session:" + id) })
}

// sentBubble is the message on its way, under the conversation: faint
// while it goes; not sent, why, with Retry and Edit (back into the
// composer).
func sentBubble(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	m := st.comp.sent
	if m == nil {
		return
	}
	k := nui.Tok(c)
	ui.Column(c).Gap(4).Children(func() {
		it := &client.Item{Kind: "user", Text: m.text}
		ui.Column(c).Opacity(.6).Children(func() { userBubbleBody(c, p, st, it) })
		if n := len(m.ats.List); n > 0 && m.text == "" {
			ui.Row(c).Justify(ui.End).Children(func() { nui.Faint(c, nui.T("{0} attachments", n)) })
		}
		ui.Row(c).Justify(ui.End).Gap(6).AlignItems(ui.Center).Children(func() {
			if m.err == "" {
				if m.delivered {
					c.After(time.Second) // till the conversation has it
				}
				if m.resuming && !m.delivered {
					nui.Faint(c, nui.T("Starting the agent…"))
				} else {
					nui.Faint(c, nui.T("Sending…"))
				}
				return
			}
			ui.Text(c, nui.T("Not sent: {0}", m.err)).FontSize(nui.FSXs).TextColor(k.RedFG).Shrink(1).MinWidth(0)
			if nui.Btn(c, nui.T("Retry"), "", nui.BtnGhost, nui.BtnXs).Shrink(0).Clicked() {
				deliver(p, st, d.Agent.ID, m)
			}
			if nui.Btn(c, nui.T("Edit"), "", nui.BtnGhost, nui.BtnXs).Shrink(0).Tooltip(nui.T("Put it back in the composer")).Clicked() {
				cp := &st.comp
				if cp.empty() {
					cp.text, cp.ats, cp.picked = m.text, m.ats, m.picked
				} else {
					cp.text = m.text + "\n\n" + cp.text
					cp.ats.List = append(cp.ats.List, m.ats.List...)
					cp.picked = append(cp.picked, m.picked...)
				}
				cp.sent = nil
			}
		})
	})
}

// sendTeam sends a draft that starts with "@Name " to that teammate, as
// the board's composer does, and says so.
func sendTeam(p *nui.Page, st *state, d *client.SessionDetail, to client.Agent, body string) {
	cp := &st.comp
	files := cp.ats.Files()
	text, ats, picked := cp.text, cp.ats, cp.picked
	cp.text, cp.ats, cp.picked, cp.sending, cp.sel, cp.dismissed = "", nui.Attachments{}, nil, true, 0, ""
	task, id, name := d.Agent.TaskID, d.Agent.ID, nui.RoleName(to)
	p.App.Do(func(ctx context.Context, s client.Source) error {
		t, err := teamOps(s)
		if err == nil {
			err = t.SendTeam(ctx, task, to.ID, body, files...)
		}
		p.App.Update(func() {
			cp.sending = false
			if err != nil && cp.text == "" && len(cp.ats.List) == 0 {
				cp.text, cp.ats, cp.picked = text, ats, picked
			}
		})
		return err
	}, func() {
		p.App.Toast(nui.T("Sent to {0}", name))
		p.App.Reload("session:" + id)
	})
}

// control stops, cancels or resumes the session.
func control(p *nui.Page, id, action string) {
	p.App.Do(func(ctx context.Context, s client.Source) error { return s.Control(ctx, id, action) },
		func() { p.App.Reload("session:" + id) })
}
