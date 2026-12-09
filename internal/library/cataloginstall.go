package library

// Installing from the catalog, through the library's own import path: a
// skill's folders are fetched at the pinned commit (catalogfetch.go),
// checked as any imported skill is (SKILL.md's name must be the catalog's)
// and copied into library/skills/<name>; an MCP server is written into
// library/mcp.json with the catalog's pinned command or URL and the
// values typed for it. Both record where they came from (sources.json,
// Kind "catalog"), and the usual sync gives them to every program here.
// Nothing is run: a server is first started by the program that uses it.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"paddock/internal/agentcfg"
)

// CatalogOptions are an install's choices: of a collection the skills to
// install (all when empty), of a server the values of its secrets
// (environment variables) and of its parameters, by name.
type CatalogOptions struct {
	Skills  []string          `json:"skills,omitempty"`
	Secrets map[string]string `json:"secrets,omitempty"`
	Params  map[string]string `json:"params,omitempty"`
}

// CatalogPlan is what installing (or updating) an item does here: where
// the library keeps it, where each program gets it, from a dry run of the
// sync; for an update, what changed.
type CatalogPlan struct {
	Keep  string        `json:"keep"`
	Links []CatalogLink `json:"links"`
	// Changes are an update's skills, file by file; Was and Now a
	// server's command line (or URL) before and after.
	Changes  []SkillChange `json:"changes,omitempty"`
	Was      string        `json:"was,omitempty"`
	Now      string        `json:"now,omitempty"`
	Problems []string      `json:"problems,omitempty"`
}

// CatalogLink is one program's copy of an item.
type CatalogLink struct {
	Program string `json:"program"`
	Path    string `json:"path"`
}

// SkillChange is how a skill's files differ at the catalog's commit from
// the library's copy.
type SkillChange struct {
	Skill   string   `json:"skill"`
	New     bool     `json:"new,omitempty"` // not installed yet
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
	Changed []string `json:"changed,omitempty"`
}

// ServeCatalog is the catalog with what is installed from it here.
func ServeCatalog(ctx context.Context, e agentcfg.Env, refresh bool) (*Served, error) {
	s, err := LoadCatalog(ctx, e, refresh)
	if err != nil {
		return nil, err
	}
	s.Installed, s.Skills = map[string]string{}, map[string][]string{}
	mu.Lock()
	src, err := loadSources(Dir(e))
	l, lerr := Load(Dir(e))
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	if lerr != nil {
		return nil, lerr
	}
	for _, n := range sortedKeys(src.Skills) {
		pv := src.Skills[n]
		if pv.Catalog == "" || !slices.Contains(l.Skills, n) {
			continue
		}
		s.Installed[pv.Catalog] = pv.Commit
		s.Skills[pv.Catalog] = append(s.Skills[pv.Catalog], n)
	}
	for _, n := range sortedKeys(src.MCP) {
		pv := src.MCP[n]
		if _, ok := l.Servers[n]; pv.Catalog == "" || !ok {
			continue
		}
		s.Installed[pv.Catalog] = pv.Commit
		if pv.Commit == "" {
			s.Installed[pv.Catalog] = "installed"
		}
	}
	return s, nil
}

// catalogItem is the item id of the catalog as kept (fetched if none is).
func catalogItem(ctx context.Context, e agentcfg.Env, id string) (CatalogItem, error) {
	s, err := LoadCatalog(ctx, e, false)
	if err != nil {
		return CatalogItem{}, err
	}
	it, ok := s.Catalog.Item(id)
	if !ok {
		return CatalogItem{}, catErr("unknown", "the catalog has no %q", id)
	}
	return it, nil
}

// takes says whether a program here takes skills ("skill") or servers.
func takes(e agentcfg.Env, kind string) bool {
	for _, a := range Present(e) {
		f := a.Files(e)
		if kind == "skill" && f.Skills != "" || kind == "mcp" && f.MCP != "" {
			return true
		}
	}
	return false
}

func noProgram(kind string) error {
	if kind == "mcp" {
		return catErr("no-program", "no agent program on this machine takes MCP servers")
	}
	return catErr("no-program", "no agent program on this machine takes skills")
}

// catalogProv is what an install from it records.
func catalogProv(it CatalogItem, path, risk string) Provenance {
	lic := it.LicenseNote.En
	if lic == "" {
		lic = it.License
	}
	src := it.Repo
	if src == "" {
		src = it.Install.URL
	}
	return Provenance{Kind: "catalog", Source: src, Path: path, Commit: it.Install.Commit, Catalog: it.ID,
		License: lic, Risk: risk, When: time.Now().UTC().Truncate(time.Second)}
}

// InstallCatalog installs item id (or updates it to the catalog's
// commit: installing again is the update) and gives it to the programs.
func InstallCatalog(ctx context.Context, e agentcfg.Env, id string, o CatalogOptions) (*Plan, error) {
	it, err := catalogItem(ctx, e, id)
	if err != nil {
		return nil, err
	}
	var p *Plan
	if it.Kind == "mcp" {
		p, err = installServer(e, it, o)
	} else {
		p, err = installSkills(ctx, e, it, o.Skills)
	}
	if err != nil {
		return p, err
	}
	p.synced(e, nil)
	return p, nil
}

// pick are the skills of it named (all when none are); an unknown name
// is an error.
func pick(it CatalogItem, names []string) ([]CatalogSkill, error) {
	all := it.skillsOf()
	if len(names) == 0 {
		return all, nil
	}
	var out []CatalogSkill
	for _, n := range names {
		i := slices.IndexFunc(all, func(s CatalogSkill) bool { return s.Name == n })
		if i < 0 {
			return nil, catErr("unknown", "%s has no skill %q", it.Name, n)
		}
		out = append(out, all[i])
	}
	return out, nil
}

func installSkills(ctx context.Context, e agentcfg.Env, it CatalogItem, names []string) (*Plan, error) {
	skills, err := pick(it, names)
	if err != nil {
		return nil, err
	}
	if !takes(e, "skill") {
		return nil, noProgram("skill")
	}
	var paths []string
	for _, s := range skills {
		paths = append(paths, s.Path)
	}
	root, cleanup, err := fetchTarball(ctx, it.Repo, it.Install.Commit, paths)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	var cands []candidate
	for _, s := range skills {
		dir := filepath.Join(root, filepath.FromSlash(repoPath(s.Path)))
		fm, _, err := readSkillMD(dir)
		if err != nil {
			return nil, catErr("name-mismatch", "%s: %v", s.Name, err)
		}
		if fm["name"] != s.Name {
			return nil, catErr("name-mismatch", "the SKILL.md in %s names the skill %q, the catalog %q: not installed", s.Path, fm["name"], s.Name)
		}
		cands = append(cands, candidate{dir: dir, prov: catalogProv(it, s.Path, s.Risk.En)})
	}
	mu.Lock()
	defer mu.Unlock()
	dir := Dir(e)
	src, err := loadSources(dir)
	if err != nil {
		return nil, err
	}
	l, err := Load(dir)
	if err != nil {
		return nil, err
	}
	keep := map[string]Provenance{}
	for _, s := range skills {
		pv, rec := src.Skills[s.Name]
		switch {
		case rec && pv.Catalog == it.ID:
			keep[s.Name] = pv
		case slices.Contains(l.Skills, s.Name):
			return nil, catErr("conflict", "the library already has a skill named %s from elsewhere: remove it first", s.Name)
		}
	}
	p := &Plan{}
	if err := planSkills(e, cands, Options{}, p, keep); err != nil {
		return nil, err
	}
	for _, s := range p.Skills {
		switch s.Action {
		case Invalid:
			return p, catErr("name-mismatch", "%s: %s", s.Name, s.Reason)
		case Conflict:
			return p, catErr("edited", "%s was changed in the library since it was installed: remove it and install it again", s.Name)
		case Duplicate:
			return p, catErr("conflict", "%s: %s", s.Name, s.Reason)
		}
	}
	if err := applySkills(e, p); err != nil {
		return p, err
	}
	return p, recordUnchanged(dir, p)
}

// recordUnchanged records the source of what was already in the library
// as it is (installed again at the same commit).
func recordUnchanged(dir string, p *Plan) error {
	src, err := loadSources(dir)
	if err != nil {
		return err
	}
	n := 0
	for _, s := range p.Skills {
		if s.Action == Unchanged && src.Skills[s.Name].Catalog != s.Source.Catalog {
			src.Skills[s.Name] = s.Source
			n++
		}
	}
	for _, m := range p.MCP {
		if m.Action == Unchanged && src.MCP[m.Name].Catalog != m.Source.Catalog {
			pv := m.Source
			pv.Hash = digest(m.Server)
			src.MCP[m.Name] = pv
			n++
		}
	}
	if n == 0 {
		return nil
	}
	return src.save(dir)
}

// serverOf is it's server with the values typed: each {param} in its
// arguments and URL, each secret given in its environment. cur, the
// library's server when updating, gives what is not typed again.
func serverOf(it CatalogItem, o CatalogOptions, cur *Server) (Server, error) {
	in := it.Install
	if in.Command == "" && in.URL == "" {
		return Server{}, catErr("manual", "%s has no command to install with: set it up by hand from its repository", it.Name)
	}
	params := map[string]string{}
	for _, p := range it.Params {
		v := strings.TrimSpace(o.Params[p.Name])
		if v == "" && cur != nil {
			v = paramFrom(in, p.Name, *cur)
		}
		if v == "" {
			return Server{}, catErr("missing", "%s needs %s", it.Name, p.Name)
		}
		params[p.Name] = v
	}
	fill := func(s string) string {
		for k, v := range params {
			s = strings.ReplaceAll(s, "{"+k+"}", v)
		}
		return s
	}
	s := Server{Command: in.Command, URL: fill(in.URL)}
	if in.Transport == "sse" {
		s.Transport = "sse"
	}
	for _, a := range in.Args {
		s.Args = append(s.Args, fill(a))
	}
	for _, sec := range it.Secrets {
		v := strings.TrimSpace(o.Secrets[sec.Name])
		if v == "" && cur != nil {
			v = cur.Env[sec.Name]
		}
		if v == "" && !sec.Optional {
			return Server{}, catErr("missing", "%s needs %s", it.Name, sec.Name)
		}
		if v != "" {
			if s.Env == nil {
				s.Env = map[string]string{}
			}
			s.Env[sec.Name] = v
		}
	}
	return s, nil
}

// paramFrom is the value a server written from in has for {name}: the
// argument (or URL) in that place.
func paramFrom(in CatalogInstall, name string, cur Server) string {
	ph := "{" + name + "}"
	pull := func(tmpl, got string) string {
		i := strings.Index(tmpl, ph)
		if i < 0 || !strings.HasPrefix(got, tmpl[:i]) {
			return ""
		}
		rest, tail := got[i:], tmpl[i+len(ph):]
		if j := strings.IndexAny(tail, "{"); j >= 0 {
			tail = tail[:j]
		}
		if tail == "" {
			return rest
		}
		if k := strings.Index(rest, tail); k >= 0 {
			return rest[:k]
		}
		return ""
	}
	if strings.Contains(in.URL, ph) {
		return pull(in.URL, cur.URL)
	}
	if len(in.Args) == len(cur.Args) {
		for i, a := range in.Args {
			if strings.Contains(a, ph) {
				return pull(a, cur.Args[i])
			}
		}
	}
	return ""
}

func installServer(e agentcfg.Env, it CatalogItem, o CatalogOptions) (*Plan, error) {
	if !takes(e, "mcp") {
		return nil, noProgram("mcp")
	}
	name := it.Install.Name
	mu.Lock()
	defer mu.Unlock()
	dir := Dir(e)
	src, err := loadSources(dir)
	if err != nil {
		return nil, err
	}
	l, err := Load(dir)
	if err != nil {
		return nil, err
	}
	var cur *Server
	if c, ok := l.Servers[name]; ok {
		if src.MCP[name].Catalog != it.ID {
			return nil, catErr("conflict", "the library already has an MCP server named %s from elsewhere: remove it first", name)
		}
		cur = &c
	}
	s, err := serverOf(it, o, cur)
	if err != nil {
		return nil, err
	}
	p := &Plan{}
	f := found{name: name, s: s, from: "the catalog", prov: catalogProv(it, "", "")}
	if err := planMCP(e, []found{f}, Options{Replace: true}, p); err != nil {
		return nil, err
	}
	for _, m := range p.MCP {
		if m.Action == Invalid || m.Action == Conflict || m.Action == Duplicate {
			return p, catErr("conflict", "%s: %s", m.Name, m.Reason)
		}
	}
	if err := applyMCP(e, p); err != nil {
		return p, err
	}
	return p, recordUnchanged(dir, p)
}

// installedNames are the library's skills and servers installed from id.
func installedNames(e agentcfg.Env, id string) (skills, servers []string, err error) {
	mu.Lock()
	defer mu.Unlock()
	src, err := loadSources(Dir(e))
	if err != nil {
		return nil, nil, err
	}
	for _, n := range sortedKeys(src.Skills) {
		if src.Skills[n].Catalog == id {
			skills = append(skills, n)
		}
	}
	for _, n := range sortedKeys(src.MCP) {
		if src.MCP[n].Catalog == id {
			servers = append(servers, n)
		}
	}
	return skills, servers, nil
}

// RemoveCatalog takes everything installed from item id out of the
// library and the programs.
func RemoveCatalog(e agentcfg.Env, id string) (*Report, error) {
	skills, servers, err := installedNames(e, id)
	if err != nil {
		return nil, err
	}
	if len(skills)+len(servers) == 0 {
		return nil, &notFound{"nothing is installed from " + id}
	}
	for _, n := range skills {
		if err := Remove(e, "skill", n); err != nil {
			return nil, err
		}
	}
	for _, n := range servers {
		if err := Remove(e, "mcp", n); err != nil {
			return nil, err
		}
	}
	return SyncPresent(e)
}

// PlanCatalog says what installing id does here, writing nothing: where
// each program gets it (a dry run of the sync with it in the library),
// and when it is installed at another commit, what the update changes
// (which downloads the new commit's files to compare).
func PlanCatalog(ctx context.Context, e agentcfg.Env, id string, skills []string) (*CatalogPlan, error) {
	it, err := catalogItem(ctx, e, id)
	if err != nil {
		return nil, err
	}
	dir := Dir(e)
	mu.Lock()
	l, err := Load(dir)
	src, serr := loadSources(dir)
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	if serr != nil {
		return nil, serr
	}
	plan := &CatalogPlan{Links: []CatalogLink{}}
	var names []string
	var gave map[string]bool // the programs it is in already
	lst, _ := List(e)
	if it.Kind == "mcp" {
		name := it.Install.Name
		names = []string{name}
		plan.Keep = trimHome(e, filepath.Join(dir, "mcp.json"))
		if cur, ok := l.Servers[name]; ok && src.MCP[name].Catalog == id {
			plan.Was = serverLine(cur)
			if s, err := serverOf(it, CatalogOptions{}, &cur); err == nil {
				plan.Now = serverLine(s)
			}
			if plan.Was == plan.Now {
				plan.Was, plan.Now = "", ""
			}
		}
		if _, ok := l.Servers[name]; !ok {
			l.Servers[name] = Server{Command: it.Install.Command, Args: it.Install.Args, URL: it.Install.URL}
		}
		if lst != nil {
			for _, m := range lst.MCP {
				if m.Name == name {
					gave = setOf(m.Agents)
				}
			}
		}
	} else {
		picked, err := pick(it, skills)
		if err != nil {
			return nil, err
		}
		for _, s := range picked {
			names = append(names, s.Name)
			if !slices.Contains(l.Skills, s.Name) {
				l.Skills = append(l.Skills, s.Name)
			}
		}
		plan.Keep = trimHome(e, filepath.Join(dir, "skills", names[0]))
		if len(names) > 1 {
			plan.Keep = trimHome(e, filepath.Join(dir, "skills")) + string(filepath.Separator)
		}
		if lst != nil {
			gave = map[string]bool{}
			for _, s := range lst.Skills {
				if slices.Contains(names, s.Name) {
					for _, a := range s.Agents {
						gave[a] = true
					}
				}
			}
		}
	}
	present := Present(e)
	rep, err := Sync(e, l, present, true)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	add := func(agent, p string) {
		if it.Kind == "skill" && len(names) > 1 {
			p = filepath.Dir(p) + string(filepath.Separator)
		}
		if !seen[agent] {
			seen[agent] = true
			plan.Links = append(plan.Links, CatalogLink{Program: agent, Path: trimHome(e, p)})
		}
	}
	for _, c := range rep.Changes {
		for _, n := range names {
			if c.What == "skill +"+n || c.What == "mcp +"+n {
				add(c.Agent, c.Path)
			}
		}
	}
	// where it is already: the programs the last sync gave it to
	for _, a := range present {
		if !gave[a.ID] {
			continue
		}
		f := a.Files(e)
		if it.Kind == "mcp" && f.MCP != "" {
			add(a.ID, f.MCP)
		} else if it.Kind == "skill" && f.Skills != "" {
			add(a.ID, filepath.Join(f.Skills, names[0]))
		}
	}
	for _, pr := range rep.Problems {
		for _, n := range names {
			if strings.Contains(pr, "\""+n+"\"") {
				plan.Problems = append(plan.Problems, pr)
			}
		}
	}
	sort.SliceStable(plan.Links, func(i, j int) bool { return plan.Links[i].Program < plan.Links[j].Program })
	if it.Kind == "skill" {
		if err := skillChanges(ctx, e, it, src, plan); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

func setOf(ss []string) map[string]bool {
	m := map[string]bool{}
	for _, s := range ss {
		m[s] = true
	}
	return m
}

func serverLine(s Server) string {
	if s.URL != "" {
		return s.URL
	}
	return commandLine(masked(s))
}

// skillChanges fills an update's file changes: the installed skills of
// it at the catalog's commit compared with the library's copies.
func skillChanges(ctx context.Context, e agentcfg.Env, it CatalogItem, src *sources, plan *CatalogPlan) error {
	var have []CatalogSkill
	update := false
	for _, s := range it.skillsOf() {
		pv, ok := src.Skills[s.Name]
		if !ok || pv.Catalog != it.ID {
			continue
		}
		have = append(have, s)
		update = update || pv.Commit != it.Install.Commit
	}
	if !update {
		return nil
	}
	var paths []string
	for _, s := range have {
		paths = append(paths, s.Path)
	}
	root, cleanup, err := fetchTarball(ctx, it.Repo, it.Install.Commit, paths)
	if err != nil {
		return err
	}
	defer cleanup()
	for _, s := range have {
		was, err := fileSums(filepath.Join(Dir(e), "skills", s.Name))
		if err != nil {
			return err
		}
		now, err := fileSums(filepath.Join(root, filepath.FromSlash(repoPath(s.Path))))
		if err != nil {
			return err
		}
		ch := SkillChange{Skill: s.Name}
		for _, f := range sortedKeys(now) {
			if h, ok := was[f]; !ok {
				ch.Added = append(ch.Added, f)
			} else if h != now[f] {
				ch.Changed = append(ch.Changed, f)
			}
		}
		for _, f := range sortedKeys(was) {
			if _, ok := now[f]; !ok {
				ch.Removed = append(ch.Removed, f)
			}
		}
		if len(ch.Added)+len(ch.Removed)+len(ch.Changed) > 0 {
			plan.Changes = append(plan.Changes, ch)
		}
	}
	return nil
}

// fileSums are a folder's files by path, each with a digest of its bytes
// and exec bit.
func fileSums(dir string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel != "." && skipFile(rel, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		if fi.Mode()&0o111 != 0 {
			h.Write([]byte{1})
		}
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = hex.EncodeToString(h.Sum(nil)[:12])
		return nil
	})
	return out, err
}
