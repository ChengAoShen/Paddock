package library

import (
	"encoding/json"
	"fmt"

	"paddock/internal/agentcfg/edit"
)

// ServersIn reads the MCP servers a program finds in its file at path,
// under key (agentcfg.Files' MCP and MCPKey): each server's name with a
// digest of its entry, so that two reads tell a server added, removed or
// changed. A file that is not there has none. Only JSON and TOML files
// are read; any other is an error.
func ServersIn(path string, key []string) (map[string]string, error) {
	b, err := edit.Read(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if len(b) == 0 {
		return out, nil
	}
	var root map[string]any
	switch edit.FormatOf(path) {
	case edit.JSON:
		if err := json.Unmarshal(edit.StripJSONC(b), &root); err != nil {
			return nil, err
		}
	case edit.TOML:
		if root, err = decodeTOML(b); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("%s: not a JSON or TOML file", path)
	}
	var at any = root
	for _, k := range key {
		m, _ := at.(map[string]any)
		at = m[k]
	}
	servers, _ := at.(map[string]any)
	for n, v := range servers {
		out[n] = digest(v)
	}
	return out, nil
}
