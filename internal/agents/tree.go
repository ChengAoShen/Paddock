package agents

// TreeNode is one node of a team or session tree: lead → workers → sub-agents.
type TreeNode struct {
	Session string `json:"session"`
	Kind    string `json:"kind"`
	Role    string `json:"role,omitempty"`
	Name    string `json:"name,omitempty"`
	// NameSource: user, delegate, auto, subagent, fallback or system.
	NameSource  string      `json:"name_source,omitempty"`
	DelegatedBy string      `json:"delegated_by,omitempty"`
	Task        string      `json:"task,omitempty"`
	Agent       string      `json:"agent,omitempty"`
	Model       string      `json:"model,omitempty"`
	Status      string      `json:"status,omitempty"`
	Title       string      `json:"title,omitempty"`
	Branch      string      `json:"branch,omitempty"`
	Origin      string      `json:"origin,omitempty"`
	Report      string      `json:"report,omitempty"`
	Summary     string      `json:"summary,omitempty"`
	Children    []*TreeNode `json:"children"`

	// Edge styles the link to the parent on the board: "split" for a line
	// split off it.
	Edge string `json:"edge,omitempty"`
	// StopReason is "idle" for a member stopped after being idle (reclaim.go).
	StopReason string `json:"stop_reason,omitempty"`
}
