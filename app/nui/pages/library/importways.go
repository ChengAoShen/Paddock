package library

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Where an import comes from: a config pasted, a file or a folder, a
// server's URL, a zip, a git repository, or what the agents have.

var loneRe = regexp.MustCompile(`^\s*\{\s*"(command|url|httpUrl|serverUrl)"`)
var gitRe = regexp.MustCompile(`^(https?://|ssh://|file://|git@)\S+$`)
var httpRe = regexp.MustCompile(`^https?://\S+$`)

// way is how the kind chosen is imported.
func (m *importer) way() string { return m.ways[m.kind.Get()].Get() }

// from is the source as it is filled in, and whether it can be previewed.
func (m *importer) from() (src client.ImportSource, ok bool) {
	trim := func(sig *ui.Signal[string]) string { return strings.TrimSpace(sig.Get()) }
	switch way := m.way(); way {
	case "text":
		src = client.ImportSource{Kind: way, Text: m.text.Get()}
		if m.lone() {
			src.Name = m.name.Get()
		}
		return src, trim(m.text) != ""
	case "file", "folder":
		return client.ImportSource{Kind: way, Text: trim(m.path)}, trim(m.path) != ""
	case "url":
		return client.ImportSource{Kind: way, Text: trim(m.url), Name: trim(m.urlName), Transport: m.transport.Get()}, httpRe.MatchString(trim(m.url))
	case "git":
		return client.ImportSource{Kind: way, Text: trim(m.git), Ref: trim(m.ref), Subpath: trim(m.sub)}, gitRe.MatchString(trim(m.git))
	case "agents":
		return client.ImportSource{Kind: way, Agents: []string{m.agent.Get()}}, true
	}
	return src, false // a zip is previewed as it is dropped
}

// lone: the config pasted is one server without its name.
func (m *importer) lone() bool { return loneRe.MatchString(m.text.Get()) }

func (m *importer) scan() {
	if src, ok := m.from(); ok && !m.busy.Peek() {
		m.preview(src, m.refs.Peek())
	}
}

func (m *importer) fromFoot() {
	nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(m.close)
	ui.Show(func() bool { return m.way() != "zip" }, func() {
		nui.Btn(nui.T("Preview"), "", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool { _, ok := m.from(); return !ok || m.busy.Get() }).OnClick(m.scan)
	})
}

func (m *importer) fromView() {
	ui.Row().Style(s.Gap(10), s.Wrap(true), s.Align(s.Center)).Children(func() {
		nui.Seg(m.kind.Get, nui.Opts("mcp", nui.T("MCP servers"), "skill", nui.T("Skills")), func(v string) { m.kind.Set(v); m.err.Set("") })
		ui.DynamicOn(m.kind.Get, func(kind string) {
			ways := nui.Opts("text", nui.T("Paste"), "file", nui.T("File"), "url", nui.T("URL"), "agents", nui.T("Agents"))
			if kind == "skill" {
				ways = nui.Opts("folder", nui.T("Folder"), "zip", nui.T("Zip"), "git", nui.T("Git"), "agents", nui.T("Agents"))
			}
			way := m.ways[kind]
			nui.Seg(way.Get, ways, func(v string) { way.Set(v); m.err.Set("") })
		})
	})
	ui.DynamicOn(func() [2]string { return [2]string{m.kind.Get(), m.way()} }, func(at [2]string) {
		mono := s.Font(nui.Mono)
		wide := s.Of(s.Grow(1), s.MinWidth(0))
		switch way := at[1]; way {
		case "text":
			nui.TextAreaBox(m.text, "{\n  \"mcpServers\": {\n    \"github\": { \"command\": \"npx\", \"args\": [\"-y\", \"@modelcontextprotocol/server-github\"] }\n  }\n}").
				Style(mono, s.MinHeight(190)).AutoFocus()
			ui.Show(m.lone, func() { nui.TextBox(m.name, nui.T("Name")).Style(s.Width(200)) })
		case "file", "folder":
			m.pathField(way == "file")
		case "url":
			nui.TextBox(m.url, "https://mcp.example.com/mcp").OnSubmit(m.scan).Style(mono).AutoFocus()
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
				nui.TextBox(m.urlName, nui.T("Name (optional)")).Style(s.Width(200))
				nui.Seg(m.transport, nui.Opts("", nui.T("Auto"), "http", "HTTP", "sse", "SSE"), nil)
			})
		case "zip":
			m.zip()
		case "git":
			nui.TextBox(m.git, "https://github.com/anthropics/skills").OnSubmit(m.scan).Style(mono).AutoFocus()
			ui.Row().Style(s.Gap(8)).Children(func() {
				nui.TextBox(m.ref, nui.T("Branch or tag")).Style(mono, s.Width(150))
				nui.TextBox(m.sub, nui.T("Folder in the repository")).Style(mono, wide)
			})
		case "agents":
			m.fromAgents()
		}
	})
}

// choose opens the system's dialog, then runs then with what was chosen.
func (m *importer) choose(ask func(fp nui.FilePicker) (string, error), then func(path string)) {
	fp, ok := m.p.App.Backend().(nui.FilePicker)
	if !ok {
		return
	}
	nui.Async(func() {
		if path, err := ask(fp); err == nil && path != "" {
			m.p.App.Update(func() { then(path) })
		}
	})
}

func (m *importer) pathField(file bool) {
	hint := "~/skills"
	if file {
		hint = "~/.cursor/mcp.json"
	}
	ui.Row().Style(s.Gap(8)).Children(func() {
		nui.TextBox(m.path, hint).OnSubmit(m.scan).Style(s.Font(nui.Mono), s.Grow(1), s.MinWidth(0)).AutoFocus()
		if _, ok := m.p.App.Backend().(nui.FilePicker); ok && !m.p.Phone {
			nui.Btn(nui.T("Choose…"), "folder", nui.BtnDefault, nui.BtnMd).OnClick(func() {
				m.choose(func(fp nui.FilePicker) (string, error) {
					if file {
						return fp.ChooseFile(nui.T("Choose an MCP config"), []string{"json", "jsonc", "toml"})
					}
					return fp.ChooseFolder(nui.T("Choose a skills folder"))
				}, func(path string) { m.path.Set(path); m.scan() })
			})
		}
	})
}

// zip is where a zip of skills is dropped, or chosen with a click.
func (m *importer) zip() {
	k := nui.Tok()
	words := nui.T("Drop a zip of skills, or click to choose")
	take := func(path string) {
		m.zipErr.Set("")
		if !strings.HasSuffix(strings.ToLower(path), ".zip") {
			m.zipErr.Set(nui.T("Drop a .zip file"))
			return
		}
		nui.Async(func() {
			b, err := os.ReadFile(path)
			m.p.App.Update(func() {
				if err != nil {
					m.zipErr.Set(nui.ErrText(err))
					return
				}
				m.preview(client.ImportSource{Kind: "zip", Name: filepath.Base(path), Data: base64.StdEncoding.EncodeToString(b)}, false)
			})
		})
	}
	over := ui.NewSignal(false)
	lit := s.Of(s.BorderColor(k.Accent), s.Background(k.AccentSoft), s.TextColor(k.Text))
	z := ui.ButtonBase().Style(s.Direction(s.Vertical), s.MinHeight(170), s.Gap(8), s.Align(s.Center), s.Justify(s.Center), s.Radius(nui.RCard), s.BorderWidth(1.5), s.BorderColor(k.Dash), s.BorderStyle(s.Dashed),
		s.TextColor(k.Text2), s.Hover(s.Background(k.Hover)), s.When(over, lit, s.Hover(lit))).Label(words).OnClick(func() {
		m.choose(func(fp nui.FilePicker) (string, error) { return fp.ChooseFile(words, []string{"zip"}) }, take)
	}).Children(func() {
		ui.Show(m.busy, func() { ui.Spinner().Style(s.Width(16), s.Height(16)) }, func() { nui.Icon("arrow.down.circle", 22) })
		ui.Text(words).Style(s.FontSize(nui.FSSm))
		nui.ShownLine(m.zipErr.Get, nil, s.FontSize(nui.FSSm), s.TextColor(k.OrangeFG))
	})
	nui.DropFiles(z, over, func(files []string) { take(files[0]) })
}

// agent is an agent program with servers or skills to import, and where
// it keeps them.
type agentFrom struct{ id, name, path string }

// agentsFrom are the programs of l that have some of the kind asked.
func agentsFrom(w *client.Workspace, l *client.ImportLocations, skills bool) []agentFrom {
	var out []agentFrom
	if !skills {
		for _, x := range l.MCP {
			if i := slices.IndexFunc(out, func(a agentFrom) bool { return a.id == x.Agent }); i >= 0 {
				out[i].path += "\n" + x.Path
			} else {
				name := x.Name
				if name == "" {
					name = programOf(w, x.Agent).Name
				}
				out = append(out, agentFrom{x.Agent, name, x.Path})
			}
		}
		return out
	}
	for id, path := range l.Skills {
		name := programOf(w, id).Name
		for _, x := range l.MCP {
			if x.Agent == id && x.Name != "" {
				name = x.Name
			}
		}
		out = append(out, agentFrom{id, name, path})
	}
	slices.SortFunc(out, func(a, b agentFrom) int { return strings.Compare(a.id, b.id) })
	return out
}

func (m *importer) fromAgents() {
	d := nui.Load(m.p, "import-sources", func(ctx context.Context, src client.Source) (*client.ImportLocations, error) {
		li, ok := src.(client.LibraryAPI)
		if !ok {
			return nil, client.ErrUnsupported
		}
		return li.ImportSources(ctx, "")
	})
	list := nui.PickList(m.p, func(w *client.Workspace) []agentFrom {
		if l := d.Value(); l != nil {
			return agentsFrom(w, l, m.kind.Get() == "skill")
		}
		return nil
	})
	failed := func() string {
		if err := d.Get().Err; err != nil {
			return nui.AgentdText(nui.ErrText(err))
		}
		return ""
	}
	ui.Show(d.Ready, func() {
		ui.Show(func() bool { return failed() != "" }, func() { nui.ErrorText(failed) }, func() {
			ui.Show(func() bool { return len(list.Get()) == 0 }, func() { nui.Empty(nui.T("No agent configs found on the Hub"), nil) }, func() {
				nui.Dropdown(m.agent, func() []nui.Option {
					opts := []nui.Option{{Value: "all", Label: nui.T("All agents")}}
					for _, a := range list.Get() {
						opts = append(opts, nui.Option{Value: a.id, Label: a.name})
					}
					return opts
				}, nui.DropdownOpts{Field: true}, nil).Tooltip(func() string {
					var paths []string
					for _, a := range list.Get() {
						if at := m.agent.Get(); at == "all" || at == a.id {
							paths = append(paths, a.path)
						}
					}
					return strings.Join(paths, "\n")
				})
			})
		})
	}, func() {
		ui.Row().Style(s.MinHeight(120), s.Justify(s.Center), s.Align(s.Center)).Children(func() { ui.Spinner().Style(s.Width(16), s.Height(16)) })
	})
}
