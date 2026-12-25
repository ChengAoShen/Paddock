package sample

import (
	"context"
	"fmt"
	"slices"

	"paddock/app/client"
)

// SwitchServer moves the program between the server's targets and its
// misses, as the Hub's sync does.
func (m *Mock) SwitchServer(ctx context.Context, name, program string, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.st.ws.Library, func(x client.LibraryItem) bool { return x.Kind == "mcp" && x.Name == name })
	if i < 0 {
		return fmt.Errorf("no MCP server %q in the library", name)
	}
	it := &m.st.ws.Library[i]
	it.Targets = slices.DeleteFunc(slices.Clone(it.Targets), func(id string) bool { return id == program })
	it.Missed = slices.DeleteFunc(slices.Clone(it.Missed), func(x client.LibraryMiss) bool { return x.Agent == program })
	if on {
		it.Targets = append(it.Targets, program)
		slices.Sort(it.Targets)
	} else {
		it.Missed = append(it.Missed, client.LibraryMiss{Agent: program, Why: "off"})
	}
	m.notify(client.Change{Kind: "workspace"})
	return nil
}
