package team

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// The recap of an item that needs the person: what its agent was asked to
// do and how far it is, so that the person can decide without reading the
// conversation. Both are words that are there already: the agent's brief of
// the turn, else its task or what the person said last, and what the agent
// wrote last. No model is asked.

const recapKey = "recap/" // + session id: recap

// recap is what the importer keeps of a session's turn for it.
type recap struct {
	Asked string    `json:"asked,omitempty"` // what the person said last
	Said  string    `json:"said,omitempty"`  // the agent's last words in the turn
	Began time.Time `json:"began,omitzero"`  // the turn
}

func (h *Hub) recapOf(id string) (r recap) {
	if v, err := h.db.GetKV(recapKey + id); err == nil {
		_ = json.Unmarshal([]byte(v), &r)
	}
	return r
}

func (h *Hub) putRecap(id string, r recap) {
	b, _ := json.Marshal(r)
	if err := h.db.PutKV(recapKey+id, string(b)); err != nil {
		h.log.Warn("recap", "session", id, "err", err)
	}
}

// recapPrompt notes that a turn began, and on what words of the person's.
func (h *Hub) recapPrompt(id, asked string, at time.Time) {
	h.putRecap(id, recap{Asked: Truncate(strings.TrimSpace(asked), 1000), Began: at})
}

// recapSaid notes the last words of the turn so far.
func (h *Hub) recapSaid(id string, turn *store.Message) {
	if turn == nil {
		return
	}
	last, cur := "", ""
	for _, b := range turn.Content {
		if b.Type != "text" {
			cur = ""
			continue
		}
		if cur += b.Text; strings.TrimSpace(cur) != "" {
			last = cur
		}
	}
	r := h.recapOf(id)
	if s := Truncate(strings.TrimSpace(last), 1000); s != "" && s != r.Said {
		r.Said = s
		h.putRecap(id, r)
	}
}

// recapItem fills in an item's Ask, Doing and Progress.
func (h *Hub) recapItem(it *AttentionItem) {
	if it.SessionID == "" || it.Kind == AttentionDeadlineRisk {
		return
	}
	row, err := h.db.Session(it.SessionID)
	if err != nil {
		return
	}
	r := h.recapOf(it.SessionID)
	brief := h.briefSince(it.SessionID, r.Began)
	if brief == nil {
		brief = &Brief{}
	}
	it.Doing = compactLine(pickText(brief.Asked, plainLine(row.TaskText), plainLine(r.Asked)), 160)
	it.Progress = compactLine(pickText(brief.Result, plainLine(r.Said)), 160)
	if it.Kind == AttentionBlocked && it.SubKind != "conflict" && it.SubKind != "error" {
		it.Ask = compactLine(brief.Next, 160)
	}
	if same := func(s string) bool { return s != "" && s == it.Progress }; same(it.Ask) || it.Ask == "" && same(it.Detail) {
		it.Progress = "" // said once
	}
}

// plainLine is the first line of Markdown that says something, without its
// marks; a heading only where there is nothing else.
func plainLine(md string) string {
	head := ""
	for _, l := range strings.Split(md, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "```") || strings.HasPrefix(l, "|") || strings.HasPrefix(l, "<") || strings.Trim(l, "-*_= ") == "" {
			continue
		}
		title := strings.HasPrefix(l, "#")
		l = strings.TrimSpace(strings.NewReplacer("**", "", "`", "").Replace(strings.TrimLeft(l, "#>-* ")))
		switch {
		case l == "":
		case title:
			head = cmp.Or(head, l)
		default:
			return l
		}
	}
	return head
}

// ---- seen ----

const seenKey = "seen/" // + session id: the mark of what the person saw

// seenMark names what an agent that is stuck, failed or stopped with an
// error says now: another word of its, or a turn more, makes another.
func seenMark(it AttentionItem, meta *agentd.Meta) string {
	turns := 0
	if meta != nil {
		turns = meta.Turns
	}
	return fmt.Sprintf("%s|%d|%s", it.SubKind, turns, it.Detail)
}

// seen: the person opened the conversation since, on any device. Approvals,
// questions and merge conflicts have no mark: they wait for an answer.
func (h *Hub) seen(it AttentionItem) bool {
	if it.mark == "" {
		return false
	}
	v, err := h.db.GetKV(seenKey + it.SessionID)
	return err == nil && v == it.mark
}

// see records that the person has session id's conversation before them.
func (h *Hub) see(id string) error {
	for _, it := range h.attention() {
		if it.SessionID != id || it.mark == "" || h.seen(it) {
			continue
		}
		if err := h.db.PutKV(seenKey+id, it.mark); err != nil {
			return err
		}
		h.TeamEvent(it.TeamID, "seen", map[string]string{"session": id})
		h.m.Changed(agentd.ChangeTeam) // one of no team too
	}
	return nil
}

func (h *Hub) seenRoute(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Session string `json:"session"`
	}
	if !Decode(w, r, &req) {
		return
	}
	Reply(w, map[string]bool{"ok": true}, h.see(req.Session))
}
