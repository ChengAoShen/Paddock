package team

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
