package board

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// msgVM is a team message as the feed shows it.
type msgVM struct {
	id, from, to, icon string
	secretary          bool
	clock, text        string
	files              []client.Attachment
}

func nameOf(w *client.Workspace, id string) string {
	switch id {
	case "you":
		return nui.T("You")
	case "*":
		return nui.T("Everyone")
	}
	if isSecretary(w, id) {
		return nui.T("Secretary Bot")
	}
	if a, ok := agentByID(w, id); ok {
		return nui.RoleName(a)
	}
	return id
}

// messagesOf are the last team messages, one row each: one between two
// teams is in both teams' lists.
func messagesOf(w *client.Workspace) []msgVM {
	var list []msgVM
	seen := map[string]bool{}
	for _, m := range w.Messages {
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		a, _ := agentByID(w, m.From)
		list = append(list, msgVM{id: m.ID, from: nameOf(w, m.From), to: nameOf(w, m.To), icon: a.Icon, secretary: isSecretary(w, m.From), clock: nui.Clock(m.Time), text: m.Text, files: m.Attachments})
	}
	return list[max(0, len(list)-12):]
}

// feed fills box with the team messages.
func (b *boardView) feed(box ui.Element) {
	k := nui.Tok()
	list := nui.PickList(b.p, messagesOf)
	box.Children(func() {
		ui.Show(func() bool { return len(list.Get()) == 0 }, func() {
			ui.Text(nui.T("Messages between the team's agents show here")).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text3))
		})
		ui.For(list, func(m msgVM) string { return m.id }, func(m msgVM) {
			ui.Row().Style(style.Gap(10), style.Align(style.Start)).Children(func() {
				if m.secretary { // secretary.go: its mark is Paddock's
					nui.SecretaryAvatar(24)
				} else {
					nui.Mark(m.icon, m.from, 24)
				}
				ui.Column().Style(style.Gap(3), style.Grow(1), style.MinWidth(0)).Children(func() {
					ui.RichText(func() {
						ui.Text(m.from).Style(style.FontWeight(700), style.TextColor(k.Text), style.FontSize(nui.FSXs))
						ui.Text(" → "+m.to+" · "+m.clock).Style(style.TextColor(k.Text3), style.FontSize(nui.FSXs))
					})
					if m.text != "" {
						nui.Frost(ui.Box().Style(style.Padding(7, 10), style.AlignSelf(style.Start), style.Radius(4, 12, 12, 12))).Children(func() {
							ui.Text(m.text).Style(style.FontSize(nui.FSSm), style.LineHeight(1.45), style.TextColor(k.Text))
						})
					}
					if len(m.files) > 0 {
						ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
							for _, at := range m.files {
								attachmentChip(at)
							}
						})
					}
				})
			})
		})
	})
}

// attachmentChip is a file sent with a team message: its kind and type.
func attachmentChip(at client.Attachment) {
	k := nui.Tok()
	icon, kind := "doc", nui.T("File")
	if strings.HasPrefix(at.Mime, "image/") {
		icon, kind = "picture", nui.T("Image")
	}
	_, sub, _ := strings.Cut(at.Mime, "/")
	sub, _, _ = strings.Cut(sub, ";")
	if len(sub) > 0 && len(sub) <= 5 {
		kind += " · " + strings.ToUpper(sub)
	}
	kit.Well(ui.Row().Style(style.Height(24), style.Padding(0, 8), style.Gap(5)), nui.RTag).Style(style.NoShrink(true)).Children(func() {
		nui.Icon(icon, 12).Style(style.TextColor(k.Text2))
		ui.Text(kind).Style(style.FontSize(nui.FSXs), style.TextColor(k.Text2), style.SingleLine(true))
	})
}

// teamVM is the team the composer talks to.
type teamVM struct{ id, title, lead string }

// team is the busiest team in view; the composer's line names it.
func (b *boardView) team() teamVM {
	w := b.w()
	if w == nil {
		return teamVM{}
	}
	tasks := nui.SortTasks(w)
	if f := b.filters.Get(); len(f.Project) > 0 {
		tasks = tasksIn(w, tasks, f.Project)
	}
	if len(tasks) == 0 {
		return teamVM{}
	}
	agents := b.agents.Get()
	i := max(0, slices.IndexFunc(tasks, func(t client.Task) bool {
		return slices.ContainsFunc(agents, func(a client.Agent) bool { return a.TaskID == t.ID })
	}))
	return teamVM{tasks[i].ID, nui.TeamName(w, tasks[i].ID), tasks[i].Lead}
}

// composer is the team messages' composer: "@name …" goes to that agent,
// anything else to the lead; the paperclip, a drop (on panel, where there
// is one) or a paste attaches images and files (32 MB each), which go with
// the message (agentd copies them into each recipient's directory).
func (b *boardView) composer(panel ui.Element) {
	a, st := b.p.App, b.st
	team := ui.NewMemo(b.team)
	if panel.Valid() {
		st.msgAts.Drop(a, panel)
	}
	ui.Show(func() bool { return b.full() && team.Get().lead != "" }, func() {
		box := kit.Field(ui.Column().Style(style.Padding(0, 6, 0, 12)), nui.RTile).Style(style.NoShrink(true))
		box.Children(func() {
			ui.Show(func() bool { return len(st.msgAts.List.Get()) > 0 }, func() {
				ui.Column().Style(style.Gap(6), style.Padding(6, 0, 2, 0)).Children(func() { nui.AttachmentsView(st.msgAts) })
			})
			ui.Row().Style(style.Height(36), style.Gap(4), style.Align(style.Center)).Children(func() {
				nui.PlainInput(st.msg, func() string { return nui.T("Message {0}, @ to mention an agent", team.Get().title) }).
					OnPaste(st.msgAts.Paste(a)).OnSubmit(func() { b.send(team.Get()) }).Label(nui.T("Message the team"))
				nui.IconBtn("paperclip", nui.T("Attach images or files"), 16).OnClick(func() { st.msgAts.Pick(a, false) })
			})
		})
	})
}

func (b *boardView) send(team teamVM) {
	st := b.st
	text := strings.TrimSpace(st.msg.Peek())
	to, body := "", text
	if name, rest, ok := strings.Cut(strings.TrimPrefix(text, "@"), " "); ok && strings.HasPrefix(text, "@") {
		for _, a := range b.w().Agents {
			if a.TaskID == team.id && !nui.IsHistory(a) && (strings.EqualFold(a.Name, name) || strings.EqualFold(nui.RoleName(a), name)) {
				to, body = a.ID, strings.TrimSpace(rest)
			}
		}
		if to == "" {
			// Not to the lead in its place: the person meant someone.
			b.p.App.Toast(nui.T("No agent named {0} in {1}", name, team.title))
			return
		}
	}
	files := st.msgAts.Files()
	if body == "" && len(files) == 0 {
		return
	}
	b.p.App.Do(func(ctx context.Context, s client.Source) error {
		ops, ok := s.(client.TeamAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return ops.SendTeam(ctx, team.id, to, body, files...)
	}, func() {
		st.msg.Set("")
		st.msgAts.Clear()
	})
}
