package library

// Update pulls imported skills and servers again from where they came
// from (sources.json): a git repository at the same ref, the same zip,
// folder or agent's folder, the same config file. A skill edited in the
// library since is left as it is unless forced (Options.Replace).

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"paddock/internal/agentcfg"
)

// Update re-imports names (every imported one when empty) from their
// sources; o.DryRun previews.
func Update(ctx context.Context, e agentcfg.Env, names []string, o Options) (*Plan, error) {
	dir := Dir(e)
	mu.Lock()
	src, err := loadSources(dir)
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	want, unknown := map[string]bool{}, map[string]bool{}
	for _, n := range names {
		want[n], unknown[n] = true, true
	}
	pick := func(n string) bool { return len(want) == 0 || want[n] }
	p := &Plan{DryRun: o.DryRun}
	o.Only = nil

	// skills: fetch each source once
	type fetched struct {
		root    string
		commit  string
		cleanup func()
		err     error
	}
	cache := map[string]*fetched{}
	defer func() {
		for _, f := range cache {
			f.cleanup()
		}
	}()
	var cands []candidate
	keep := map[string]Provenance{}
	now := time.Now().UTC().Truncate(time.Second)
	for _, n := range sortedKeys(src.Skills) {
		if !pick(n) {
			continue
		}
		delete(unknown, n)
		pv := src.Skills[n]
		var skillDir string
		switch pv.Kind {
		case "folder", "agent":
			skillDir = pv.Source
			if pv.Kind == "agent" {
				skillDir = pv.Path
			}
			if real, err := filepath.EvalSymlinks(skillDir); err == nil {
				skillDir = real
			}
		case "git", "zip", "zip-url":
			k := pv.Kind + " " + pv.Source + " " + pv.Ref
			f := cache[k]
			if f == nil {
				f = &fetched{cleanup: noop}
				switch pv.Kind {
				case "git":
					f.root, f.commit, f.err = gitFetch(ctx, pv.Source, pv.Ref)
					if f.err == nil {
						root := f.root
						f.cleanup = func() { os.RemoveAll(root) }
					}
				default:
					f.root, f.cleanup, f.err = fetchZipTree(ctx, pv)
				}
				cache[k] = f
			}
			if f.err != nil {
				p.Skills = append(p.Skills, SkillItem{Name: n, Action: Invalid, Reason: f.err.Error(), Source: pv})
				continue
			}
			skillDir = f.root
			if pv.Path != "" {
				if skillDir, err = under(f.root, pv.Path); err != nil {
					p.Skills = append(p.Skills, SkillItem{Name: n, Action: Invalid, Reason: "its source no longer has it: " + err.Error(), Source: pv})
					continue
				}
			}
			pv.Commit = f.commit
		case "catalog":
			p.Skills = append(p.Skills, SkillItem{Name: n, Action: Skip, Reason: "installed from the catalog: update it with `paddock extensions update`", Source: pv})
			continue
		default:
			p.Skills = append(p.Skills, SkillItem{Name: n, Action: Skip, Reason: "imported from an upload: nothing to pull from", Source: pv})
			continue
		}
		if _, err := os.Stat(filepath.Join(skillDir, "SKILL.md")); err != nil {
			p.Skills = append(p.Skills, SkillItem{Name: n, Action: Invalid, Reason: "its source no longer has it (" + skillDir + ")", Source: pv})
			continue
		}
		keep[n] = pv
		pv.When = now
		cands = append(cands, candidate{dir: skillDir, prov: pv})
	}

	// servers
	var fs []found
	for _, n := range sortedKeys(src.MCP) {
		if !pick(n) {
			continue
		}
		delete(unknown, n)
		pv := src.MCP[n]
		var got []found
		var err error
		switch pv.Kind {
		case "file":
			var b []byte
			if b, err = readLimited(pv.Source, maxConfig); err == nil {
				got, err = parseMCPConfig(b, n)
			}
		case "agent":
			got, _, err = fromAgents(e, []string{pv.Source}, projectOf(pv.Scope), now)
		case "catalog":
			p.MCP = append(p.MCP, MCPItem{Name: n, Action: Skip, Reason: "installed from the catalog: update it with `paddock extensions update`", Source: pv})
			continue
		default:
			p.MCP = append(p.MCP, MCPItem{Name: n, Action: Skip, Reason: "added from " + pv.Kind + ": nothing to pull from", Source: pv})
			continue
		}
		var hit *found
		for i := range got {
			if got[i].name == n && (pv.Kind != "agent" || got[i].prov.Path == pv.Path) {
				hit = &got[i]
				break
			}
		}
		switch {
		case err != nil:
			p.MCP = append(p.MCP, MCPItem{Name: n, Action: Invalid, Reason: err.Error(), Source: pv})
		case hit == nil:
			p.MCP = append(p.MCP, MCPItem{Name: n, Action: Invalid, Reason: "its source no longer has it", Source: pv})
		default:
			hit.prov = pv
			hit.prov.When = now
			hit.from = describe(e, pv)
			fs = append(fs, *hit)
		}
	}
	for _, n := range sortedKeys(unknown) {
		p.problem("%s: not imported from anywhere (only imported skills and servers can be updated)", n)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(cands) > 0 {
		if err := planSkills(e, cands, o, p, keep); err != nil {
			return nil, err
		}
	}
	if len(fs) > 0 {
		l, err := Load(dir)
		if err != nil {
			return nil, err
		}
		before := len(p.MCP)
		oo := o
		oo.Replace = true // an update replaces its own server…
		if err := planMCP(e, fs, oo, p); err != nil {
			return nil, err
		}
		for i := before; i < len(p.MCP); i++ { // …unless edited in the library since
			it := &p.MCP[i]
			cur, ok := l.Servers[it.Name]
			if it.Action == Replace && ok && src.MCP[it.Name].Hash != "" && digest(cur) != src.MCP[it.Name].Hash && !o.Replace {
				it.Action, it.Reason = Conflict, "edited in the library since it was imported (force to overwrite)"
			} else if it.Action == Replace {
				it.Reason = "changed in its source"
			}
		}
	}
	if len(p.MCP) == 0 && len(p.Skills) == 0 {
		if len(p.Problems) == 0 {
			p.problem("nothing imported to update")
		}
	}
	if o.DryRun {
		return p, nil
	}
	if err := applySkills(e, p); err != nil {
		return p, err
	}
	return p, applyMCP(e, p)
}

func projectOf(scope string) string {
	if len(scope) > len("project:") && scope[:len("project:")] == "project:" {
		return scope[len("project:"):]
	}
	return ""
}

// fetchZipTree unpacks a zip source again into a temp folder.
func fetchZipTree(ctx context.Context, pv Provenance) (string, func(), error) {
	var cands []candidate
	var cleanup func()
	var err error
	if pv.Kind == "zip" {
		cands, cleanup, _, err = fromZipFile(pv.Source, "", pv)
	} else {
		var b []byte
		if b, err = download(ctx, pv.Source); err != nil {
			return "", noop, err
		}
		cands, cleanup, _, err = fromZipBytes(b, "", pv)
	}
	if err != nil {
		cleanup()
		return "", noop, err
	}
	if len(cands) == 0 {
		cleanup()
		return "", noop, fmt.Errorf("%s has no skills", pv.Source)
	}
	// the root the candidates' Paths are relative to
	c := cands[0]
	root := c.dir
	if c.prov.Path != "" {
		root = filepath.Clean(root[:len(root)-len(filepath.FromSlash(c.prov.Path))])
	}
	return root, cleanup, nil
}
