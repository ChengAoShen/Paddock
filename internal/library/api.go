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
//	DELETE /v1/library/mcp/{name}           take a server out
//	DELETE /v1/library/skills/{name}        take a skill out
//	POST   /v1/library/sync                 {dry_run, agents} → Report: give the library to the agents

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
			reply(w, p, err)
		})
		mux.HandleFunc("DELETE /v1/library/mcp/{name}", func(w http.ResponseWriter, r *http.Request) {
			reply(w, map[string]bool{"ok": true}, Remove(env(), "mcp", r.PathValue("name")))
		})
		mux.HandleFunc("DELETE /v1/library/skills/{name}", func(w http.ResponseWriter, r *http.Request) {
			reply(w, map[string]bool{"ok": true}, Remove(env(), "skill", r.PathValue("name")))
		})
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
			mu.Lock()
			defer mu.Unlock()
			l, err := Load(Dir(e))
			if err != nil {
				reply(w, nil, err)
				return
			}
			rep, err := Sync(e, l, agents, req.DryRun)
			reply(w, rep, err)
		})
	}
}

// Present is the agents installed here or with a config folder.
func Present(e agentcfg.Env) []*agentcfg.Agent {
	var out []*agentcfg.Agent
	for _, a := range agentcfg.Agents {
		if _, err := os.Stat(filepath.Dir(a.Files(e).Config)); err == nil || agentcfg.Detect(e, a).Installed {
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
