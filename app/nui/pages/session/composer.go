package session

import (
	"context"
	"math"
	"sort"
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
	sent    *sentMsg // the message last sent, until the Hub has it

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
	modelQ    string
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
		ff, ok := p.App.Backend().Source().(client.FileFinder)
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
	pillPhone = p.Phone
	cp := &st.comp
	a := d.Agent
	outer := ui.Column(c).Shrink(0).Padding(8, 24, 20, 24).AlignItems(ui.Center)
	if p.Phone {
		outer.Padding(8, 12, 12, 12)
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
		box := nui.Glass(c, ui.Column(c)).Radius(22).Padding(12, 12, 8, 16).Gap(8).FillWidth().MaxWidth(760)
		cp.ats.Drop(c, p.App, box)
		composerTop = box.Bounds().Y // last frame's: the pills' menus open above it
		box.Children(func() {
			menus(c, p, st, d, w)
			nui.AttachmentsView(c, &cp.ats)
			input(c, p, st, d, stopped, working)
			row := ui.Row(c).Gap(8).MinWidth(0)
			if p.Phone {
				row.Gap(4) // two attach buttons and three pills in a phone's width
			}
			row.Children(func() {
				if p.Phone {
					if nui.IconBtn(c, "picture", nui.T("Add photos"), 16).Clicked() {
						cp.ats.Pick(p.App, true)
					}
				}
				attachLabel := nui.T("Attach images or files")
				if p.Phone {
					attachLabel = nui.T("Attach files")
				}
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
					ui.Row(c).Gap(4).MinWidth(0).Shrink(1).Clip().Padding(8, 0).Margin(-8, 0).Children(pills)
				} else {
					pills()
				}
				ui.Spacer(c)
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
					// A turn that runs is stopped from the work strip above
					// (dock.go); Send here says how what is typed goes.
					if working && !cp.empty() {
						sendWorking(c, p, st, d)
						break
					}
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

// menus are the slash commands and the mentions matching the draft.
func menus(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	cp := &st.comp
	cmds := slashCommands(cp.text, d.Commands)
	if cp.dismissed == cp.text {
		cmds = nil
	}
	if len(cmds) == 0 && len(cp.mentions) == 0 && len(cp.fileHits) == 0 {
		return
	}
	n := len(cp.mentions) + len(cp.fileHits)
	// As wide as its longest row needs, up to the composer's own width: a
	// command's description is cut only where there is no more room.
	nui.Card(c).Padding(4).Gap(1).MaxWidth(720).Children(func() {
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
	})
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
	m := &sentMsg{in: in, text: cp.text, ats: cp.ats, picked: cp.picked}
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
				cp.sent = nil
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
		ui.Column(c).Opacity(.6).Children(func() { userBubbleBody(c, p, it) })
		if n := len(m.ats.List); n > 0 && m.text == "" {
			ui.Row(c).Justify(ui.End).Children(func() { nui.Faint(c, nui.T("{0} attachments", n)) })
		}
		ui.Row(c).Justify(ui.End).Gap(6).AlignItems(ui.Center).Children(func() {
			if m.err == "" {
				nui.Faint(c, nui.T("Sending…"))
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

// ── The pills ───────────────────────────────────────────────

// pill is the composer's pill button (.pillpick): 28 high, round, a
// hairline rim.
func pill(c *ui.Context, label string, gold bool) ui.Element {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Height(28).Padding(0, 10).Gap(6).Radius(14).Border(1, k.Hairline).TextColor(k.Text2).
		MinWidth(0).MaxWidth(280).Shrink(1).Label(label)
	col := k.Hairline
	if gold {
		col = k.Gold.Alpha(.6)
		b.BorderColor(col).TextColor(k.GoldFG)
	}
	if b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	if pillPhone {
		// Tighter inside, so that the model's short name fits beside
		// the mode and effort pills in a phone's width.
		b.Padding(0, 8).Gap(4)
		touchPill(b, col, 28)
	}
	return b
}

// pillPhone is whether the composer is a phone's: its pills take a finger's
// height.
var pillPhone bool

// touchPill gives a 28 high pill a 44 high touch area without making it look
// bigger: the button is 44 high and paints its outline 8 in from the top
// and the bottom; the row takes the extra back with a negative margin.
func touchPill(b ui.Element, outline ui.Color, h float32) {
	b.Height(44).Border(0, outline).Background(ui.Color{}).Margin(-8, 0).
		Draw(func(p *ui.Painter, r ui.Rect) {
			box := ui.Rect{X: r.X + .5, Y: r.Y + (r.H-h)/2 + .5, W: r.W - 1, H: h - 1}
			p.Stroke(box, outline, h/2, 1)
		})
}

// composerTop is where the composer's card starts, in the window.
var composerTop float32

// pillOpen is whether a pill's menu shows, by the pill's name; one shows at
// a time.
var pillOpen = map[string]*bool{}

// pillMenu gives the pill b (inside its Children) a menu that opens above
// the whole composer rather than over its input: the menu hangs from a
// point at the card's top edge, over the pill, and the pill's click opens
// it.
func pillMenu(c *ui.Context, b ui.Element, name string, build func(m *ui.Menu)) {
	open := pillOpen[name]
	if open == nil {
		open = new(bool)
		pillOpen[name] = open
	}
	if b.Clicked() {
		*open = !*open
	}
	y := float32(0)
	if h := b.Bounds().Y - composerTop; composerTop > 0 && h > 0 && h < 400 {
		y = -h
	}
	look := nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorTopStart, Self: ui.AnchorBottomStart, Open: open})
	ui.Box(c.Key(name+"-menu")).Absolute().Left(0).Top(y).Size(28, 1).PopoverMenuButton(build, look)
}

// modes are the permission modes (approvals.tsx modes).
var modes = [][3]string{
	{"ask", "Ask before changes", "Reads go ahead; changes ask"},
	{"edits", "Auto-allow edits", "Edits go ahead; commands still ask"},
	{"plan", "Read-only plan", "Reads and plans; changes nothing"},
}

// modePill is the permission mode; bypass asks for how long.
func modePill(c *ui.Context, p *nui.Page, a client.Agent, may bool) {
	cur := a.Mode
	if cur == "" {
		cur = "ask"
	}
	icon, label := "checkmark.shield", nui.T("Ask before changes")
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
	tip := nui.T("Permission mode")
	if cur == "bypass" {
		// One sign of bypass: the mode's own pill, gold, with the minutes
		// left; its menu revokes it.
		label = nui.Bypass()
		if !a.ModeUntil.IsZero() {
			min := int(math.Max(0, math.Ceil(time.Until(a.ModeUntil).Minutes())))
			label += " · " + nui.T("{0} min left", min)
		}
		tip = nui.T("Everything goes ahead without asking, except dangerous operations.")
	}
	b := pill(c, label, cur == "bypass").Disabled(!may).Tooltip(tip)
	if p.Phone {
		b.Shrink(0)
	}
	b.Children(func() {
		nui.Icon(c, icon, 13)
		if !p.Phone { // a phone shows the icon: the row has the model to fit
			ui.Text(c, label).FontSize(nui.FSSm).SingleLine().Shrink(1)
		}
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
		}{{"Bypass · 30 minutes", 30}, {"Bypass · 2 hours", 120}, {"Bypass · until I revoke it", 0}} {
			on := cur == "bypass" && ((o.min == 0) == a.ModeUntil.IsZero())
			if m.Item(nui.T(o.label)).Radio(on && (o.min != 120)).Tooltip(hint).Chosen() {
				setMode(p, a.ID, "bypass", o.min)
			}
		}
		if cur == "bypass" {
			m.Separator()
			if m.Item(nui.T("Revoke bypass")).Chosen() {
				revokeMode(p, a.ID)
			}
		}
	}, nui.MenuLook(c))
}

// revokeMode ends a time-boxed mode (back to the mode before it), or a
// bypass until revoked (back to ask).
func revokeMode(p *nui.Page, id string) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		ap, ok := s.(client.Approver)
		if !ok {
			return client.ErrUnsupported
		}
		return ap.RevokeMode(ctx, id)
	}, func() { p.App.Reload("session:" + id) })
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
	hint      string // an automatic group's: what it picks
	// prog is the program a choice runs on: the session's own, unless it
	// cannot run the model; fresh, that the choice needs a new
	// conversation (a hand-off), said on the row before the click.
	prog  string
	fresh bool
}

type vendor struct {
	key, icon string
	items     []modelItem
}

// modelPill is the agent and its model; it opens the models grouped by
// vendor, with search, each vendor's quota left, and whether a model comes
// from a subscription or a pool. Choosing one of the agent's own models
// switches it in place; any other continues the conversation there (the
// same agent with the full history, or another agent with a summary).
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
	// The program and the model apart: "Claude Code · gpt-5.6-luna", never
	// the pool's "codex/…", which reads as another program (F2).
	model := client.ModelLabel(d.Models, a.Model)
	if model == "" {
		model = nui.T("agent's own model")
	}
	label := a.ProgramName + " · " + model
	b := pill(c, label, false).Disabled(!nui.Can(w, "full") || handedOff(d)).Tooltip(nui.T("Agent and model"))
	shown := label
	if p.Phone { // the mark says the program and the vendor
		shown = phoneModelName(model)
		b.MinWidth(58) // never under its mark and chevron
	}
	if cp.modelOpen {
		b.Background(k.Hover)
	}
	b.Children(func() {
		nui.Logo(c, cur, a.ProgramName, 14)
		ui.Text(c, shown).FontSize(nui.FSSm).SingleLine().Shrink(1)
		nui.Icon(c, "chevron.down", 12)
	})
	if b.Clicked() {
		cp.modelOpen = !cp.modelOpen
	}
	ui.PopoverBase(c, b, &cp.modelOpen, func(panel ui.Element) {
		panel.Margin(6, 0, 6, 0).Width(320).MaxHeight(480).Padding(6).Gap(2)
		nui.MenuGlass(c, panel)
		modelMenu(c, p, st, d, w, models, iconOf)
	})
}

// phoneModelName is a model's name in a phone's pill, where the program's
// mark already says the vendor: without a "vendor/" route and without
// "claude-" ("claude/claude-opus-5-5" is "opus-5-5").
func phoneModelName(model string) string {
	if i := strings.LastIndex(model, "/"); i >= 0 && i < len(model)-1 {
		model = model[i+1:]
	}
	return strings.TrimPrefix(model, "claude-")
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
		if pool && (a.Direct || a.Only != "") {
			continue
		}
		if client.IsAutomaticGroup(m.Value) {
			key = "automatic"
		} else if pool {
			key = "group"
		} else if key == "" {
			key = a.Icon
		}
		name := m.Name
		if name == "" {
			name = m.Value
		}
		if sameAsRow(d, m.Value) {
			continue // the row it was launched on, by the pool's name: its own row of that model is the one choice
		}
		push(key, modelItem{id: m.Value, name: name, pool: pool, own: true, hint: client.AutomaticHints[m.Value], prog: a.Program,
			fresh: !isCurrent(d, m.Value) && !switchesInPlace(d, m.Value)})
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
	// The pool's models the program a choice continues on can run: none
	// for a direct session (its own sign-in cannot serve them), only its
	// wiring's for an agent wired to one (client.PoolModelsFor).
	pooled := !a.Direct && a.Only == ""
	runs := map[string]map[string]bool{}
	for _, x := range client.PoolModelsFor(w, a.Program, pooled) {
		if runs[a.Program] == nil {
			runs[a.Program] = map[string]bool{}
		}
		runs[a.Program][x.ID] = true
	}
	for _, m := range models {
		// A model stays on the session's program when it runs it (Claude
		// Code runs GPT through the pool): a model switch is no change of
		// program, which "Hand off to…" is.
		prog := a.Program
		if !runs[prog][m.ID] {
			prog = progFor(m.Icon)
		}
		if _, same := client.SameModelRow(d.Models, m.ID); same && prog == a.Program {
			continue // its own row of that model is the one choice (F1)
		}
		if runs[prog] == nil {
			runs[prog] = map[string]bool{}
			for _, x := range client.PoolModelsFor(w, prog, pooled) {
				runs[prog][x.ID] = true
			}
		}
		if !runs[prog][m.ID] {
			continue
		}
		key := m.Icon
		switch {
		case m.Automatic:
			key = "automatic"
		case m.Group:
			key = "group"
		case key == "":
			key = "other"
		}
		push(key, modelItem{id: m.ID, name: m.ID, pool: m.Group, hint: m.Hint, prog: prog,
			fresh: !isCurrent(d, m.ID) && (prog != a.Program || !switchesInPlace(d, m.ID))})
	}
	vendorName := func(icon string) string {
		if icon == "group" {
			return nui.T("Pools")
		}
		if icon == "automatic" {
			return nui.T("Automatic")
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
			case "automatic":
				return -1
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
				if v.icon != "group" && v.icon != "automatic" {
					ui.Text(c, quota(v.icon)).FontSize(nui.FSXs).TextColor(k.Text3)
				}
			})
			for _, it := range items {
				it := it
				on := isCurrent(d, it.id)
				o := ui.ButtonBase(c.Key(v.key+"/"+it.id)).MinHeight(32).Padding(0, 10, 0, 6).Gap(8).Radius(nui.RBtn).Justify(ui.Start).Label(it.name)
				if o.Hovered() {
					o.Background(k.Hover)
				}
				if o.Clicked() && !it.fresh {
					// The model it runs, or one it switches to in place: its
					// own, the row that runs a pool model, any pool model
					// for Claude Code or a built-in driver.
					cp.modelOpen = false
					if !on {
						setConfig(p, a.ID, "model", it.id)
					}
				} else if o.Clicked() {
					// A new conversation takes over, as the row said. Another
					// program gets the conversation as context, no summary
					// written by a model: a hand-off spends no request (F6).
					cp.modelOpen = false
					prog, how := it.prog, "full"
					if prog != a.Program {
						how = "history"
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
					if v.icon != "group" && v.icon != "automatic" {
						nui.Logo(c, v.icon, "", 14)
					} else {
						nui.Icon(c, "people", 14)
					}
					var t ui.Element
					hint := ""
					if it.hint != "" {
						hint = nui.T(it.hint)
					}
					if it.fresh {
						hint = freshHint(it.prog, a.Program, w)
					}
					if hint != "" {
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
							t = ui.Text(c, it.name).FontSize(nui.FS).TextColor(k.Text).SingleLine()
							ui.Text(c, hint).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine()
						})
					} else {
						t = ui.Text(c, it.name).FontSize(nui.FS).TextColor(k.Text).SingleLine().Grow(1).Shrink(1)
					}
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

// isCurrent reports whether model is the session's: its model, or its own
// row of the pool model it runs (claude/claude-opus-5-5 is the opus row).
func isCurrent(d *client.SessionDetail, model string) bool {
	if model == d.Agent.Model {
		return true
	}
	row, ok := client.SameModelRow(d.Models, d.Agent.Model)
	return ok && row == model
}

// sameAsRow reports whether an own row is a pool model's name for another
// of the session's own rows (the row Claude Code lists for the model it was
// launched on): the menu shows that model once.
func sameAsRow(d *client.SessionDetail, value string) bool {
	row, ok := client.SameModelRow(d.Models, value)
	return ok && row != value
}

// freshHint is the small print of a model row that needs a new
// conversation: on the same program, or on the one that runs the model.
func freshHint(prog, own string, w *client.Workspace) string {
	if prog != own && w != nil {
		for _, pr := range w.Programs {
			if pr.ID == prog {
				return nui.T("New {0} conversation takes over", pr.Name)
			}
		}
	}
	return nui.T("New conversation takes over")
}
