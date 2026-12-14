package session

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// 待验收 in the conversation: a member of a task that is waiting for the
// person's acceptance (the board's 待验收 column) shows a bar over the
// composer, "等你验收 · 改动了 3 个文件", with 查看改动, 通过 (the task is
// accepted: the badge clears on the board, the sidebar and the Overview)
// and 打回 (an optional line, sent to this agent as its next message). With
// no changes to see (nothing changed, or no git repository) the bar says
// so in one line, and 通过 still works.

// acceptState is the bar's state (st.accept).
type acceptState struct {
	back bool   // the 打回 line is open
	note string // what is said with it
	busy bool
}

// acceptTask is the task this conversation is a member of when it waits
// for acceptance and this device may accept it.
func acceptTask(p *nui.Page, d *client.SessionDetail, w *client.Workspace) (client.Task, bool) {
	if w == nil || bare(d.Agent) || d.Agent.Role == client.RoleSubagent || !nui.Can(w, "approve") || nui.IsHistory(d.Agent) {
		return client.Task{}, false
	}
	for _, t := range w.Tasks {
		if t.ID == d.Agent.TaskID {
			s := client.BoardSummary(w, t, time.Now())
			return t, s.Phase == client.PhaseAccept
		}
	}
	return client.Task{}, false
}

// acceptBar draws the bar over the composer, when there is something to
// accept.
func acceptBar(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	t, ok := acceptTask(p, d, w)
	if !ok {
		return
	}
	k := nui.Tok(c)
	ac := &st.accept
	n := len(d.Files)
	head := nui.T("Waiting for your acceptance")
	switch {
	case n == 1:
		head += " · " + nui.T("1 file changed")
	case n > 1:
		head += " · " + nui.T("{0} files changed", n)
	}
	ui.Column(c).FillWidth().MaxWidth(760).Gap(6).Padding(8, 12).Radius(12).Background(k.AccentSoft).
		Margin(0, 0, 6, 0).Label(head).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, head).FontSize(nui.FSSm).FontWeight(600).TextColor(k.AccentInk).Grow(1).MinWidth(0)
			if n > 0 {
				if nui.Btn(c.Key("acc-view"), nui.T("View the changes"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
					openInChanges(p, st, "")
				}
			}
			pass := nui.Btn(c.Key("acc-pass"), nui.T("Pass"), "checkmark", nui.BtnPrimary, nui.BtnXs).Disabled(ac.busy)
			if pass.Clicked() {
				ac.busy = true
				id := t.ID
				p.App.DoErr(func(ctx context.Context, s client.Source) error {
					ops, err := teamOps(s)
					if err != nil {
						return err
					}
					return ops.AcceptTask(ctx, id, true)
				}, func(error) { ac.busy = false })
			}
			if nui.Can(w, "full") {
				if nui.Btn(c.Key("acc-back"), nui.T("Send back for rework"), "", nui.BtnDefault, nui.BtnXs).Disabled(ac.busy).Clicked() {
					ac.back = !ac.back
				}
			}
		})
		if n == 0 {
			nui.Faint(c, nui.T("Nothing to look at: no changes, or this is not a git repository."))
		}
		if !ac.back {
			return
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			in := nui.TextBox(c.Key("acc-note"), &ac.note, nui.T("A line on what to fix (optional)")).Grow(1).MinWidth(0)
			send := nui.Btn(c.Key("acc-send"), nui.T("Send back for rework"), "", nui.BtnPrimary, nui.BtnXs).Disabled(ac.busy)
			if send.Clicked() || in.Submitted() {
				sendBackNote(p, st, d, ac)
			}
		})
	})
}

// sendBackNote sends the line (or a plain "please rework") to the agent
// as its next message; the task goes back to working.
func sendBackNote(p *nui.Page, st *state, d *client.SessionDetail, ac *acceptState) {
	text := strings.TrimSpace(ac.note)
	if text == "" {
		text = nui.T("Not accepted yet: please rework it.")
	} else {
		text = nui.T("Not accepted yet: {0}", text)
	}
	ac.back, ac.note = false, ""
	in := client.PromptInput{Text: text, ID: fmt.Sprintf("m%x", time.Now().UnixNano())}
	m := &sentMsg{in: in, text: text, users: userItems(d.Items), resuming: d.Agent.Status == client.StatusStopped}
	st.list.ScrollToEnd()
	deliver(p, st, d.Agent.ID, m)
}
