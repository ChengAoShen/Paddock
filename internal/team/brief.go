package team

import (
	"encoding/json"
	"strings"
	"time"

	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// Brief is what an agent says of its turn in four short lines, for the
// report page (the brief tool): what the person asked for, what came of
// it, how, and what the person has to do ("" for nothing). A report's
// text is the agent's whole reply, which starts anywhere and is written
// for the conversation; without the brief the page shows its first lines.
type Brief struct {
	Asked  string    `json:"asked,omitempty"`
	Result string    `json:"result,omitempty"`
	How    string    `json:"how,omitempty"`
	Next   string    `json:"next,omitempty"`
	At     time.Time `json:"at,omitzero"`
}

const briefKey = "brief/" // + session id: the last Brief

// isBrief: a call of the brief tool, by the names programs give it.
func isBrief(tool string) bool {
	return tool == "brief" || strings.HasSuffix(tool, "__brief") || strings.HasPrefix(tool, "paddock") && strings.HasSuffix(tool, "brief")
}

// briefLine is a line of a brief: plain, on one line, not long.
func briefLine(s string) string {
	s = strings.NewReplacer("**", "", "`", "").Replace(s)
	return clip(strings.Join(strings.Fields(s), " "), 300)
}

// takeBrief keeps a session's brief for the report of the turn it is in.
// It sends nothing and changes no task.
func (h *Hub) takeBrief(me store.Session, b Brief) (mcpbus.Result, error) {
	b = Brief{Asked: briefLine(b.Asked), Result: briefLine(b.Result), How: briefLine(b.How), Next: briefLine(b.Next), At: time.Now().UTC()}
	if b.Asked == "" || b.Result == "" {
		return mcpbus.Errorf("give asked and result, one short line each"), nil
	}
	switch strings.ToLower(strings.TrimRight(b.Next, ".。")) {
	case "none", "nothing", "n/a", "no", "-", "无", "没有", "不需要", "无需":
		b.Next = ""
	}
	v, _ := json.Marshal(b)
	if err := h.db.PutKV(briefKey+me.ID, string(v)); err != nil {
		return mcpbus.Result{}, err
	}
	return mcpbus.Text("Kept. Now give your final reply."), nil
}

// briefSince is session id's brief if it wrote one since then, else nil.
func (h *Hub) briefSince(id string, since time.Time) *Brief {
	v, err := h.db.GetKV(briefKey + id)
	var b Brief
	if err != nil || json.Unmarshal([]byte(v), &b) != nil || b.At.Before(since) {
		return nil
	}
	return &b
}
