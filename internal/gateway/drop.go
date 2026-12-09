package gateway

import (
	"encoding/json"
	"net/http"
)

// Drop frees what is kept for a Paddock session whose conversation is over
// (stopped, cancelled, handed off): the Claude Code runs waiting on its
// tool results or idle for its next turn end at once. It says how many.
func (g *Gateway) Drop(session string) int {
	n := 0
	for _, p := range g.provs() {
		if d, ok := p.(interface{ Drop(string) int }); ok {
			n += d.Drop(session)
		}
	}
	return n
}

// dropSession is POST /paddock/sessions/{session}/drop: agentd tells the
// gateway a session's conversation is over.
func (g *Gateway) dropSession(w http.ResponseWriter, r *http.Request) {
	n := g.Drop(r.PathValue("session"))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"ended": n})
}
