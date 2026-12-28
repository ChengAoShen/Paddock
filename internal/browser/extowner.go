package browser

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/coder/websocket"
)

// Whose tab is it. Several conversations drive one Chrome, so each has a tab
// group of its own, named after it ("Project · Name"), and its tools see only
// the tabs in it. The tabs in the group called Paddock are shared: the person
// put them there for any agent; the first conversation to work on one
// (claims) takes it into its own group. Tools with no conversation (the
// address without /s/<session>) see every tab.
//
// The bridge keeps who owns what, so conversations stay apart with an
// extension from before the groups too; the extension's word, kept over a
// restart of either, wins.

// notYours is what a conversation is told of another's tab.
const notYours = "that tab belongs to another conversation"

// usable are the tabs conversation sid may use, in their order.
func usable(tabs []TabInfo, sid string) []TabInfo {
	if sid == "" {
		return tabs
	}
	var out []TabInfo
	for _, t := range tabs {
		if t.Owner == "" || t.Owner == sid {
			out = append(out, t)
		}
	}
	return out
}

// learnOwners takes what the extension says of the tabs' owners, and fills
// in what it does not know. eb.mu is held.
func (eb *ExtBridge) learnOwners(tabs []TabInfo) {
	for i := range tabs {
		if t := &tabs[i]; t.Owner != "" {
			eb.owners[t.ID] = t.Owner
		} else {
			t.Owner = eb.owners[t.ID]
		}
	}
}

// tabOpened notes the owner of a tab the extension says is new: the one it
// names, else the conversation a tab is being opened for (an extension that
// names none).
func (eb *ExtBridge) tabOpened(t *TabInfo) {
	eb.mu.Lock()
	defer eb.mu.Unlock()
	if t.Owner == "" && eb.owners[t.ID] == "" && len(eb.opening) > 0 {
		t.Owner = eb.opening[0]
	}
	l := []TabInfo{*t}
	eb.learnOwners(l)
	*t = l[0]
}

func (eb *ExtBridge) mayUse(sid, tabID string) bool {
	if sid == "" {
		return true
	}
	eb.mu.Lock()
	defer eb.mu.Unlock()
	o := eb.owners[tabID]
	return o == "" || o == sid
}

// openTab opens a tab in the group of the conversation of ctx.
func (eb *ExtBridge) openTab(ctx context.Context, url string) (extMsg, error) {
	sid := sessionOf(ctx)
	msg := extMsg{Type: "new_tab", URL: url, Owner: sid}
	if sid == "" {
		return eb.callExt(ctx, msg)
	}
	msg.Group = eb.groupName(ctx, sid)
	eb.mu.Lock()
	eb.opening = append(eb.opening, sid)
	eb.mu.Unlock()
	res, err := eb.callExt(ctx, msg)
	eb.mu.Lock()
	if i := slices.Index(eb.opening, sid); i >= 0 {
		eb.opening = slices.Delete(eb.opening, i, i+1)
	}
	if err == nil && res.Tab != nil {
		res.Tab.Owner = sid
		eb.owners[res.Tab.ID] = sid
	}
	eb.mu.Unlock()
	return res, err
}

// claims reports whether a command works on a tab, more than reading it: a
// shared tab becomes the conversation's then.
func claims(method string) bool {
	switch method {
	case "Page.navigate", "Page.navigateToHistoryEntry", "Page.reload", "DOM.setFileInputFiles":
		return true
	}
	return strings.HasPrefix(method, "Input.")
}

// claim gives a shared tab to conversation sid; the others lose sight of it.
func (eb *ExtBridge) claim(ctx context.Context, sid, tabID string) {
	eb.mu.Lock()
	free := sid != "" && eb.owners[tabID] == ""
	if free {
		eb.owners[tabID] = sid
	}
	eb.mu.Unlock()
	if !free {
		return
	}
	_ = eb.sendExt(ctx, extMsg{Type: "claim", TabID: tabID, Owner: sid, Group: eb.groupName(ctx, sid)})
	eb.broadcastEvent(extMsg{Type: "tab_claimed", TabID: tabID, Owner: sid})
}

// groupName is the name of a conversation's tab group: its project's and its
// own, as the app lists it.
func (eb *ExtBridge) groupName(ctx context.Context, sid string) string {
	rec, err := eb.hubDo(ctx, http.MethodGet, "/v1/snapshot", nil)
	if err != nil || rec.Code/100 != 2 {
		return "Paddock · " + sid[:min(6, len(sid))]
	}
	return groupNameIn(rec.Body.Bytes(), sid)
}

func groupNameIn(snapshot []byte, sid string) string {
	var s struct {
		Projects []struct{ ID, Name string }
		Tasks    []struct{ ID, ProjectID string }
		Agents   []struct{ ID, Name, TaskID string }
	}
	_ = json.Unmarshal(snapshot, &s)
	projectOf := func(task string) string {
		for _, t := range s.Tasks {
			if t.ID == task {
				return t.ProjectID
			}
		}
		return ""
	}
	name, project := "", ""
	for _, a := range s.Agents {
		if a.ID == sid {
			name, project = a.Name, projectOf(a.TaskID)
			// Several of one name in a project (负责人) are told apart.
			n := 1
			for _, b := range s.Agents {
				if b.ID == sid {
					break
				}
				if b.Name == name && projectOf(b.TaskID) == project {
					n++
				}
			}
			if n > 1 && name != "" {
				name += " " + strconv.Itoa(n)
			}
		}
	}
	if name == "" {
		name = sid[:min(6, len(sid))]
	}
	for _, p := range s.Projects {
		if p.ID == project && p.Name != "" {
			return p.Name + " · " + name
		}
	}
	return "Paddock · " + name
}

// addClient notes browser tools connected for a conversation, until the
// function it returns runs.
func (eb *ExtBridge) addClient(conn *websocket.Conn, sid string) func() {
	eb.mu.Lock()
	eb.clients[conn] = sid
	eb.mu.Unlock()
	return func() {
		eb.mu.Lock()
		delete(eb.clients, conn)
		eb.mu.Unlock()
	}
}

// dropClients cuts the connections of a conversation's tools ("" everyone's):
// Playwright connects again, afresh, at the next tool call.
func (eb *ExtBridge) dropClients(sid string) {
	var cut []*websocket.Conn
	eb.mu.Lock()
	for c, s := range eb.clients {
		if sid == "" || s == sid {
			cut = append(cut, c)
		}
	}
	eb.mu.Unlock()
	for _, c := range cut {
		_ = c.CloseNow()
	}
}

// handleReset is a conversation's tools asking to start afresh, after a call
// that got no answer (mcpwatch.go).
func (eb *ExtBridge) handleReset(w http.ResponseWriter, r *http.Request) {
	eb.dropClients(sessionOf(r.Context()))
	w.WriteHeader(http.StatusNoContent)
}
