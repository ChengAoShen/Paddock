package library

// The catalog's API, on agentd's beside the library's (api.go):
//
//	GET  /v1/catalog[?refresh=1]              Served: the catalog, its date, what is installed from it
//	GET  /v1/catalog/plan?id=&skill=…         CatalogPlan: where installing goes, an update's changes
//	GET  /v1/catalog/skillmd?id=&skill=       a skill's SKILL.md at the pinned commit, as text
//	POST /v1/catalog/install {id, skills, secrets, params}  → Plan (installed and synced)
//	POST /v1/catalog/remove  {id}             → Report: taken out of the library and the programs
//	GET  /v1/catalog/source, PUT {url}        the catalog's address (a self-hosted one; "" the default)
//
// A failure says why in words and, for the app, in a code (CatalogError).

import (
	"encoding/json"
	"errors"
	"net/http"

	"paddock/internal/agentcfg"
)

// catalogRoutes adds the catalog's routes to mux.
func catalogRoutes(mux *http.ServeMux, env func() agentcfg.Env) {
	mux.HandleFunc("GET /v1/catalog", func(w http.ResponseWriter, r *http.Request) {
		s, err := ServeCatalog(r.Context(), env(), r.URL.Query().Get("refresh") != "")
		catReply(w, s, err)
	})
	mux.HandleFunc("GET /v1/catalog/plan", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		p, err := PlanCatalog(r.Context(), env(), q.Get("id"), q["skill"])
		catReply(w, p, err)
	})
	mux.HandleFunc("GET /v1/catalog/skillmd", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		it, err := catalogItem(r.Context(), env(), q.Get("id"))
		if err != nil {
			catReply(w, nil, err)
			return
		}
		skills, err := pick(it, nil)
		if n := q.Get("skill"); n != "" && err == nil {
			skills, err = pick(it, []string{n})
		}
		if err != nil || len(skills) == 0 {
			catReply(w, nil, catErr("unknown", "%s has no skill %q", it.Name, q.Get("skill")))
			return
		}
		text, err := SkillMD(r.Context(), it.Repo, it.Install.Commit, skills[0].Path)
		if err != nil {
			catReply(w, nil, err)
			return
		}
		// plain text, never rendered as a page
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write([]byte(text))
	})
	mux.HandleFunc("POST /v1/catalog/install", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
			CatalogOptions
		}
		if !decode(w, r, &req) {
			return
		}
		p, err := InstallCatalog(r.Context(), env(), req.ID, req.CatalogOptions)
		catReply(w, p, err)
	})
	mux.HandleFunc("POST /v1/catalog/remove", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
		}
		if !decode(w, r, &req) {
			return
		}
		rep, err := RemoveCatalog(env(), req.ID)
		catReply(w, map[string]any{"ok": err == nil, "sync": rep}, err)
	})
	mux.HandleFunc("GET /v1/catalog/source", func(w http.ResponseWriter, r *http.Request) {
		e := env()
		catReply(w, map[string]any{"url": CatalogURL(e), "default": DefaultCatalogURL}, nil)
	})
	mux.HandleFunc("PUT /v1/catalog/source", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			URL string `json:"url"`
		}
		if !decode(w, r, &req) {
			return
		}
		e := env()
		err := SetCatalogURL(e, req.URL)
		catReply(w, map[string]any{"url": CatalogURL(e)}, err)
	})
}

func catReply(w http.ResponseWriter, v any, err error) {
	var ce *CatalogError
	if err == nil || !errors.As(err, &ce) {
		if errors.Is(err, ErrNoCatalog) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error(), "code": "no-catalog"})
			return
		}
		reply(w, v, err)
		return
	}
	code := http.StatusBadRequest
	switch ce.Code {
	case "offline", "repo-gone", "commit-gone":
		code = http.StatusBadGateway
	case "unknown":
		code = http.StatusNotFound
	case "conflict", "edited":
		code = http.StatusConflict
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": ce.Msg, "code": ce.Code})
}
