package team

import "strings"

// RoleOf is session's role in its team, for the gateway's group defaults
// (config.Group.DefaultFor): "lead" for a team's lead, "teammates" for its
// other members, "" for a session in no team or one Paddock does not know.
func (h *Hub) RoleOf(session string) string {
	s, err := h.db.Session(session)
	if err != nil || s.Team == "" {
		return ""
	}
	t, err := h.db.Team(s.Team)
	if err != nil {
		return ""
	}
	if t.Lead == s.ID {
		return "lead"
	}
	return "teammates"
}

// SecretaryName is how agents see the secretary's messages.
const SecretaryName = "Secretary Bot"

// Clip trims s and cuts it to n runes with an ellipsis.
func Clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
