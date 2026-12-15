package acp

import "context"

// ResumeSession reopens a session without the replay of its messages that
// session/load sends (session/resume, an agent with the "resume" session
// capability: Factory Droid prefers it). It takes session/load's request
// and gives its response.
func (c *Client) ResumeSession(ctx context.Context, req LoadSessionRequest) (*LoadSessionResponse, error) {
	if req.McpServers == nil {
		req.McpServers = []McpServer{}
	}
	c.track(req.SessionID, req.Cwd, nil, nil, nil)
	var res LoadSessionResponse
	if err := c.call(ctx, "session/resume", req, &res); err != nil {
		return nil, err
	}
	c.track(req.SessionID, req.Cwd, res.Modes, res.Models, res.ConfigOptions)
	return &res, nil
}

// ListedModels gives a session the models its agent lists outside ACP
// (Qoder CLI China's --list-models), where the session itself named
// none; current is the one it runs, "" unknown. A session that names its
// own keeps them.
func (c *Client) ListedModels(sessionID string, models []ModelInfo, current string) {
	if len(models) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.sessions[sessionID]
	if s == nil || s.models != nil {
		return
	}
	for _, o := range s.config {
		if o.Category == "model" || (o.Category == "" && o.ID == "model") {
			return
		}
	}
	s.models = &SessionModelState{CurrentModelID: current, AvailableModels: models}
}
