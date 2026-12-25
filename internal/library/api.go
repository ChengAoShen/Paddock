package library

// The Library's local API, registered on agentd's (AddRoutes), which
// answers only loopback clients:
//
//	GET    /v1/library                      Listing: servers and skills with provenance
//	GET    /v1/library/sources              where servers and skills can be imported from here
//	POST   /v1/library/mcp/preview          {source: MCPSource, options} → Plan (nothing written)
//	POST   /v1/library/mcp/import           same → Plan, written
//	POST   /v1/library/skills/preview       {source: SkillSource, options} → Plan
//	POST   /v1/library/skills/import        same → Plan, written
//	POST   /v1/library/update               {names, options} → Plan (options.dry_run previews)
//	POST   /v1/library/mcp/{name}/switch    {agent, on} → Report: a server on or off for one program
//	DELETE /v1/library/mcp/{name}           take a server out
//	DELETE /v1/library/skills/{name}        take a skill out
//	POST   /v1/library/sync                 {dry_run, agents} → Report: give the library to the agents
//	…/v1/catalog                            the Extensions catalog and installing from it (catalogapi.go)

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"paddock/internal/agentcfg"
)

// Routes is the Library API on env's machine.
func Routes(env func() agentcfg.Env) func(mux *http.ServeMux) {
	return func(mux *http.ServeMux) {
		mux.HandleFunc("GET /v1/library", func(w http.ResponseWriter, r *http.Request) {
			l, err := List(env())
			reply(w, l, err)
		})
		mux.HandleFunc("GET /v1/library/sources", func(w http.ResponseWriter, r *http.Request) {
			e := env()
			reply(w, map[string]any{
				"mcp":    MCPLocations(e, r.URL.Query().Get("project")),
				"skills": SkillFolders(e),
			}, nil)
		})
		mcp := func(dry bool) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Source  MCPSource `json:"source"`
					Options Options   `json:"options"`
				}
				if !decode(w, r, &req) {
					return
				}
				req.Options.DryRun = req.Options.DryRun || dry
				p, err := ImportMCP(r.Context(), env(), req.Source, req.Options)
				p.synced(env(), err)
				reply(w, p, err)
			}
		}
		mux.HandleFunc("POST /v1/library/mcp/preview", mcp(true))
		mux.HandleFunc("POST /v1/library/mcp/import", mcp(false))
		skills := func(dry bool) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Source  SkillSource `json:"source"`
					Options Options     `json:"options"`
				}
				if !decode(w, r, &req) {
					return
				}
				req.Options.DryRun = req.Options.DryRun || dry
				p, err := ImportSkills(r.Context(), env(), req.Source, req.Options)
				p.synced(env(), err)
				reply(w, p, err)
			}
		}
		mux.HandleFunc("POST /v1/library/skills/preview", skills(true))
		mux.HandleFunc("POST /v1/library/skills/import", skills(false))
		mux.HandleFunc("POST /v1/library/update", func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Names   []string `json:"names"`
				Options Options  `json:"options"`
			}
			if !decode(w, r, &req) {
				return
			}
			p, err := Update(r.Context(), env(), req.Names, req.Options)
			p.synced(env(), err)
			reply(w, p, err)
		})
		remove := func(kind string) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				e := env()
				if err := Remove(e, kind, r.PathValue("name")); err != nil {
					reply(w, nil, err)
					return
				}
				// taken out of the programs it was written into at once
				rep, err := SyncPresent(e)
				reply(w, map[string]any{"ok": true, "sync": rep}, err)
			}
		}
		mux.HandleFunc("POST /v1/library/mcp/{name}/switch", func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Agent string `json:"agent"`
				On    bool   `json:"on"`
			}
			if !decode(w, r, &req) {
				return
			}
			rep, err := SwitchMCP(env(), r.PathValue("name"), req.Agent, req.On)
			reply(w, rep, err)
		})
		mux.HandleFunc("DELETE /v1/library/mcp/{name}", remove("mcp"))
		mux.HandleFunc("DELETE /v1/library/skills/{name}", remove("skill"))
		mux.HandleFunc("POST /v1/library/sync", func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				DryRun bool     `json:"dry_run"`
				Agents []string `json:"agents"`
			}
			if !decode(w, r, &req) {
				return
			}
			e := env()
			var agents []*agentcfg.Agent
			for _, id := range req.Agents {
				if a := agentcfg.Find(id); a != nil {
					agents = append(agents, a)
				}
			}
			if len(req.Agents) == 0 {
				agents = Present(e)
			}
			rep, err := syncLocked(e, agents, req.DryRun)
			reply(w, rep, err)
		})
		catalogRoutes(mux, env) // /v1/catalog: the Extensions catalog (catalogapi.go)
	}
}

// SyncPresent gives the library to every program here: what agentd does
// when the library changes and when a program is installed, so nothing
// waits for a sync by hand.
func SyncPresent(e agentcfg.Env) (*Report, error) { return syncLocked(e, Present(e), false) }

// Installed is what agentd runs when it has installed a program: the
// library is given to it (and to every other program here).
func Installed(env func() agentcfg.Env) func(id string) {
	return func(string) { _, _ = SyncPresent(env()) }
}

func syncLocked(e agentcfg.Env, agents []*agentcfg.Agent, dry bool) (*Report, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := Load(Dir(e))
	if err != nil {
		return nil, err
	}
	return Sync(e, l, agents, dry)
}

// synced syncs after a plan that changed the library was written, and
// keeps the sync's report on the plan.
func (p *Plan) synced(e agentcfg.Env, err error) {
	if p == nil || err != nil || p.DryRun || !p.Changed() {
		return
	}
	rep, err := SyncPresent(e)
	if err != nil {
		p.problem("sync to the agents: %v", err)
	}
	p.Sync = rep
}

// Present is the agents installed here or with a config folder.
func Present(e agentcfg.Env) []*agentcfg.Agent {
	var out []*agentcfg.Agent
	for _, a := range agentcfg.Agents {
		cfg := a.Files(e).Config
		if _, err := os.Stat(filepath.Dir(cfg)); cfg != "" && err == nil || agentcfg.Detect(e, a).Installed {
			out = append(out, a)
		}
	}
	return out
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		code := http.StatusBadRequest
		var nf *notFound
		if errors.As(err, &nf) {
			code = http.StatusNotFound
		}
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	// an uploaded zip arrives base64 in the JSON: a third larger
	if err := json.NewDecoder(io.LimitReader(r.Body, maxZipBytes*3/2)).Decode(v); err != nil && err != io.EOF {
		reply(w, nil, err)
		return false
	}
	return true
}

// notFound is an error about something the library doesn't have.
type notFound struct{ msg string }

func (e *notFound) Error() string { return e.msg }
