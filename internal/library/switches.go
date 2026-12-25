package library

// Which programs a server goes to. Every server goes to every program,
// except the ones switched off for it, kept by name in library/mcp-off.json
// ({"off": {"github": ["codex"]}}). A server in no such list is on
// everywhere, which is how every library from before the switches reads.
// The file is apart from mcp.json so that an import that replaces a server
// keeps its switches, and a Paddock from before them (0.0.26) reads the
// library as it always did: it does not know the file, and gives every
// server to every program again.
//
// Off takes the server out of that program's config on the next sync, if
// Paddock wrote it there; an entry of the person's own by the same name
// stays (syncMCP).

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"paddock/internal/agentcfg"
	"paddock/internal/agentcfg/edit"
)

const switchesFile = "mcp-off.json"

// loadOff reads the switched-off programs by server; none when the file
// is not there.
func loadOff(dir string) (map[string][]string, error) {
	b, err := edit.Read(filepath.Join(dir, switchesFile))
	if err != nil || b == nil {
		return map[string][]string{}, err
	}
	var f struct {
		Off map[string][]string `json:"off"`
	}
	if err := json.Unmarshal(edit.StripJSONC(b), &f); err != nil {
		return nil, fmt.Errorf("library %s: %w", switchesFile, err)
	}
	if f.Off == nil {
		f.Off = map[string][]string{}
	}
	return f.Off, nil
}

// saveOff writes them, and removes the file when nothing is off.
func saveOff(dir string, off map[string][]string) error {
	p := filepath.Join(dir, switchesFile)
	if len(off) == 0 {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.MarshalIndent(map[string]any{"off": off}, "", "  ")
	if err != nil {
		return err
	}
	return edit.WriteAtomic(p, append(b, '\n'))
}

// setOff switches server name on or off for agent in off.
func setOff(off map[string][]string, name, agent string, on bool) {
	ids := slices.DeleteFunc(slices.Clone(off[name]), func(id string) bool { return id == agent })
	if !on {
		ids = append(ids, agent)
	}
	if len(ids) == 0 {
		delete(off, name)
		return
	}
	off[name] = sortedUniq(ids)
}

// forgetOff drops a removed server's switches: installed again later it
// is on everywhere.
func forgetOff(dir, name string) error {
	off, err := loadOff(dir)
	if err != nil {
		return err
	}
	if _, ok := off[name]; !ok {
		return nil
	}
	delete(off, name)
	return saveOff(dir, off)
}

// SwitchMCP turns server name on or off for the program agent, and gives
// the library to the programs, so the switch holds at once.
func SwitchMCP(e agentcfg.Env, name, agent string, on bool) (*Report, error) {
	a := agentcfg.Find(agent)
	if a == nil {
		return nil, &notFound{fmt.Sprintf("no program %q", agent)}
	}
	if err := switchOff(e, name, a.ID, on); err != nil {
		return nil, err
	}
	return SyncPresent(e)
}

func switchOff(e agentcfg.Env, name, agent string, on bool) error {
	mu.Lock()
	defer mu.Unlock()
	l, err := Load(Dir(e))
	if err != nil {
		return err
	}
	if _, ok := l.Servers[name]; !ok {
		return &notFound{fmt.Sprintf("no MCP server %q in the library", name)}
	}
	setOff(l.Off, name, agent, on)
	return saveOff(l.Dir, l.Off)
}

// needsKey is the variables server s wants that have no value here: an
// empty value, or a ${VAR} this machine's environment does not have.
func needsKey(e agentcfg.Env, s Server) []string {
	var out []string
	for _, m := range []map[string]string{s.Env, s.Headers} {
		for k, v := range m {
			if v == "" {
				out = append(out, k)
				continue
			}
			for _, r := range refLib.FindAllStringSubmatch(v, -1) {
				if e.Getenv == nil || e.Getenv(r[1]) == "" {
					out = append(out, r[1])
				}
			}
		}
	}
	return sortedUniq(out)
}
