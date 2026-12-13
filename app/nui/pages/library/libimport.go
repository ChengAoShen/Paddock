package library

// Importing MCP servers and skills into the library (frontend/src/pages/
// libimport.tsx). Every import is a plan first: the preview (a dry run)
// says per item what importing would do and what it runs, needs and
// reaches; the user picks items and confirms; syncing to the agents is
// offered afterwards.

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// importSheet is the sheet's state.
type importSheet struct {
	kind             string // mcp | skill
	mcpWay, skillWay string
	text, name       string // paste
	path             string // file or folder
	url, urlName, tp string
	git, ref, sub    string
	agent            string
	zipErr           string
	locs             *client.ImportLocations
	locsErr          string
	locsAsked        bool
	src              *client.ImportSource
	plan             *client.ImportPlan
	envRefs          bool
	picked           map[string]bool
	open             string // the item whose details show
	busy             bool
	err              string
	done             *client.ImportPlan
	synced           *client.SyncReport
	gen              int
}

func newImportSheet() *importSheet {
	return &importSheet{kind: "mcp", mcpWay: "text", skillWay: "folder", agent: "all", picked: map[string]bool{}}
}

func pickable(a string) bool { return a == "add" || a == "replace" || a == "conflict" }

// actionName are the actions' words, English, and their tones.
var actionName = map[string]struct {
	label string
	tone  nui.Tone
}{
	"add": {"New", nui.ToneOK}, "replace": {"Replaces", nui.ToneWarn}, "unchanged": {"Unchanged", nui.ToneGray},
	"conflict": {"Conflict", nui.ToneWarn}, "duplicate": {"Duplicate", nui.ToneGray}, "invalid": {"Invalid", nui.ToneError},
	"skip": {"Skipped", nui.ToneGray},
}

var findingName = map[string]string{"download": "Piped download", "credentials": "Reads credentials", "hidden": "Hidden file", "env": "Reads environment"}

// item is an MCP server or a skill of a plan.
type item struct {
	name, action, reason string
	m                    *client.ImportMCP
	s                    *client.ImportSkill
}

func (s *importSheet) items(p *client.ImportPlan) []item {
	if p == nil {
		return nil
	}
	var out []item
	if s.kind == "mcp" {
		for i := range p.MCP {
			m := &p.MCP[i]
			out = append(out, item{name: m.Name, action: m.Action, reason: m.Reason, m: m})
		}
	} else {
		for i := range p.Skills {
			sk := &p.Skills[i]
			out = append(out, item{name: sk.Name, action: sk.Action, reason: sk.Reason, s: sk})
		}
	}
	return out
}

// run does an import step off the main thread.
func (s *importSheet) run(p *nui.Page, fn func(ctx context.Context, li client.LibraryAPI) error) {
	s.busy, s.err = true, ""
	gen := s.gen
	src := p.App.Backend().Source()
	go func() {
		err := client.ErrUnsupported
		if li, ok := src.(client.LibraryAPI); ok {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			err = fn(ctx, li)
			cancel()
		}
		p.App.Update(func() {
			if gen != s.gen {
				return
			}
			s.busy = false
			if err != nil {
				s.err = nui.AgentdText(nui.ErrText(err))
			}
		})
	}()
}

func (s *importSheet) preview(p *nui.Page, src client.ImportSource, refs bool) {
	src.Skills = s.kind == "skill"
	s.run(p, func(ctx context.Context, li client.LibraryAPI) error {
		plan, err := li.PreviewImport(ctx, src, client.ImportOptions{EnvRefs: refs})
		if err != nil || plan == nil {
			return err
		}
		p.App.Update(func() {
			s.src, s.plan = &src, plan
			s.picked = map[string]bool{}
			for _, it := range s.items(plan) {
				if it.action == "add" {
					s.picked[it.name] = true
				}
			}
		})
		return nil
	})
}

func (s *importSheet) doImport(p *nui.Page) {
	if s.src == nil || s.plan == nil {
		return
	}
	var only []string
	replace := false
	for _, it := range s.items(s.plan) {
		if s.picked[it.name] {
			only = append(only, it.name)
			if it.action == "conflict" {
				replace = true
			}
		}
	}
	src, refs := *s.src, s.envRefs
	s.run(p, func(ctx context.Context, li client.LibraryAPI) error {
		plan, err := li.ImportLibrary(ctx, src, client.ImportOptions{Only: only, Replace: replace, EnvRefs: refs})
		if err != nil {
			return err
		}
		if plan == nil {
			plan = &client.ImportPlan{}
		}
		p.App.Update(func() { s.done, s.synced = plan, plan.Sync; p.App.Refresh() })
		return nil
	})
}

func (s *importSheet) sync(p *nui.Page) {
	s.run(p, func(ctx context.Context, li client.LibraryAPI) error {
		r, err := li.SyncLibrary(ctx, false, nil)
		if err != nil {
			return err
		}
		if r == nil {
			r = &client.SyncReport{}
		}
		p.App.Update(func() { s.synced = r; p.App.Refresh() })
		return nil
	})
}

func (s *importSheet) back() { s.plan, s.err = nil, ""; s.gen++; s.busy = false }

func sourceLabel(src *client.ImportSource) string {
	switch src.Kind {
	case "text":
		return nui.T("Pasted config")
	case "zip":
		if src.Name != "" {
			return src.Name
		}
		return "zip"
	case "agents":
		if len(src.Agents) == 0 || src.Agents[0] == "all" {
			return nui.T("All agents")
		}
		return strings.Join(src.Agents, ", ")
	}
	return src.Text
}

// importDialog is the sheet; it returns false once it closed.
func importDialog(c *ui.Context, p *nui.Page, s *importSheet) bool {
	k := nui.Tok(c)
	open := true
	// a plan to apply, a run under way or typed text is not lost to a stray click
	busy := s.busy || s.plan != nil && s.done == nil || s.text != "" || s.path != "" || s.url != "" || s.git != ""
	nui.GuardDialog(c, &open, []nui.DialogOpt{nui.Busy(busy)}, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.Scrim)
		ww, wh := c.Size()
		panel.Width(min(720, ww-32)).MaxHeight(min(wh*0.82, 780)).Radius(nui.RCard).Clip().
			Background(k.FrostBG.Over(k.SheetBG)).Border(1, k.FrostBorder).Shadow(0, 18, 50, 0, ui.RGBA(0, 0, 0, .25))
		imported := 0
		var importedOne string
		for _, it := range s.items(s.done) {
			if it.action == "add" || it.action == "replace" {
				imported++
				importedOne = it.name
			}
		}
		title := nui.T("Import into the library")
		switch {
		case s.done != nil:
			title = nui.T("Imported")
		case s.plan != nil:
			title = sourceLabel(s.src)
		}
		panel.Label(title)
		// The head.
		ui.Row(c).Padding(12, 12, 10, 16).Gap(8).BorderColor(k.Hairline).BorderWidth(0, 0, 1, 0).Children(func() {
			if s.plan != nil && s.done == nil {
				if nui.IconBtn(c, "chevron.left", nui.T("Back"), 13).Clicked() {
					s.back()
				}
			}
			t := ui.Text(c, title).FontSize(nui.FSH2).Bold().TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
			if s.src != nil && s.plan != nil {
				t.Tooltip(s.src.Text)
			}
			if s.plan == nil && s.done == nil {
				kind := s.kind
				if nui.Seg(c, &kind, nui.Opts("mcp", nui.T("MCP servers"), "skill", nui.T("Skills"))).Changed() {
					s.kind, s.plan, s.err = kind, nil, ""
				}
			}
			if nui.IconBtn(c, "xmark", nui.T("Close"), 13).Clicked() {
				open = false
			}
		})
		// The body.
		nui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Padding(14, 16-nui.ScrollGutter, 14, 16).Gap(10).Children(func() {
				switch {
				case s.done != nil:
					doneView(c, s, imported, importedOne)
				case s.plan != nil:
					planList(c, p, s)
				default:
					ways(c, p, s)
				}
			})
		})
		if s.err != "" {
			nui.ErrorText(c, s.err).Margin(0, 16, 10, 16)
		}
		// The foot.
		if s.plan != nil || s.done != nil {
			ui.Row(c).Padding(10, 16).Gap(8).BorderColor(k.Hairline).BorderWidth(1, 0, 0, 0).Children(func() {
				if s.done != nil {
					ui.Box(c).Grow(1)
					if s.synced == nil && imported > 0 {
						icon := "loop"
						if nui.Btn(c, nui.T("Sync to agents"), icon, nui.BtnDefault, nui.BtnMd).Disabled(s.busy).Clicked() && !s.busy {
							s.sync(p)
						}
					}
					if nui.Btn(c, nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).Clicked() {
						open = false
					}
					return
				}
				n, total := 0, 0
				for _, it := range s.items(s.plan) {
					if pickable(it.action) {
						total++
						if s.picked[it.name] {
							n++
						}
					}
				}
				ui.Text(c, nui.T("{0} of {1} selected", n, total)).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
				ui.Box(c).Grow(1)
				if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
					open = false
				}
				label := nui.T("Import {0} items", n)
				if n == 1 {
					label = nui.T("Import 1 item")
				}
				dis := n == 0 || s.busy
				if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnMd).Disabled(dis).Clicked() && !dis {
					s.doImport(p)
				}
			})
		}
	})
	return open
}

func doneView(c *ui.Context, s *importSheet, n int, one string) {
	k := nui.Tok(c)
	ui.Column(c).AlignItems(ui.Center).Gap(10).Padding(36, 0, 24, 0).Children(func() {
		nui.Icon(c, "check", 22).TextColor(k.GreenFG)
		msg := nui.T("Imported {0} items", n)
		if n == 1 {
			msg = nui.T("Imported {0}", one)
		}
		ui.Text(c, msg).FontWeight(600).TextColor(k.Text)
		sub := nui.T("Agents get it on the next sync")
		if s.synced != nil {
			sub = nui.T("The agents already have everything")
			if len(s.synced.Changes) > 0 {
				sub = nui.T("Synced to the agents: {0} changes", len(s.synced.Changes))
			}
		}
		ui.Text(c, sub).FontSize(nui.FSSm).TextColor(k.Text2)
		probs := append([]string{}, s.done.Problems...)
		if s.synced != nil {
			probs = append(probs, s.synced.Problems...)
		}
		for _, pr := range probs {
			ui.Text(c.Key(pr), nui.AgentdText(pr)).FontSize(nui.FSSm).TextColor(k.OrangeFG)
		}
	})
}

// ── The ways in ─────────────────────────────────────────────

var loneRe = regexp.MustCompile(`^\s*\{\s*"(command|url|httpUrl|serverUrl)"`)
var gitRe = regexp.MustCompile(`^(https?://|ssh://|file://|git@)\S+$`)
var httpRe = regexp.MustCompile(`^https?://\S+$`)

func previewBtn(c *ui.Context, s *importSheet, disabled bool) bool {
	label := nui.T("Preview")
	b := nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnMd).Disabled(disabled || s.busy)
	return b.Clicked() && !disabled && !s.busy
}

func ways(c *ui.Context, p *nui.Page, s *importSheet) {
	ui.Row(c).Children(func() {
		if s.kind == "mcp" {
			if nui.Seg(c, &s.mcpWay, nui.Opts("text", nui.T("Paste"), "file", nui.T("File"), "url", nui.T("URL"), "agents", nui.T("Agents"))).Changed() {
				s.err = ""
			}
		} else if nui.Seg(c, &s.skillWay, nui.Opts("folder", nui.T("Folder"), "zip", nui.T("Zip"), "git", nui.T("Git"), "agents", nui.T("Agents"))).Changed() {
			s.err = ""
		}
	})
	way := s.skillWay
	if s.kind == "mcp" {
		way = s.mcpWay
	}
	switch way {
	case "text":
		pasteConfig(c, p, s)
	case "file", "folder":
		pickPath(c, p, s, way)
	case "url":
		addURL(c, p, s)
	case "zip":
		dropZip(c, p, s)
	case "git":
		gitURL(c, p, s)
	case "agents":
		fromAgents(c, p, s)
	}
}

func pasteConfig(c *ui.Context, p *nui.Page, s *importSheet) {
	ta := nui.TextAreaBox(c, &s.text, "{\n  \"mcpServers\": {\n    \"github\": { \"command\": \"npx\", \"args\": [\"-y\", \"@modelcontextprotocol/server-github\"] }\n  }\n}").
		Font(nui.Mono).MinHeight(190).AutoFocus()
	_ = ta
	lone := loneRe.MatchString(s.text)
	ui.Row(c).Gap(8).Children(func() {
		if lone {
			nui.TextBox(c, &s.name, nui.T("Name")).Width(200)
		}
		ui.Box(c).Grow(1)
		if previewBtn(c, s, strings.TrimSpace(s.text) == "") {
			src := client.ImportSource{Kind: "text", Text: s.text}
			if lone {
				src.Name = s.name
			}
			s.preview(p, src, s.envRefs)
		}
	})
}

func pickPath(c *ui.Context, p *nui.Page, s *importSheet, kind string) {
	ph := "~/skills"
	if kind == "file" {
		ph = "~/.cursor/mcp.json"
	}
	scan := func() {
		if v := strings.TrimSpace(s.path); v != "" {
			s.preview(p, client.ImportSource{Kind: kind, Text: v}, s.envRefs)
		}
	}
	ui.Row(c).Gap(8).Children(func() {
		if nui.TextBox(c, &s.path, ph).Font(nui.Mono).Grow(1).MinWidth(0).AutoFocus().Submitted() {
			scan()
		}
		if fp, ok := p.App.Backend().(nui.FilePicker); ok && !p.Phone {
			if nui.Btn(c, nui.T("Choose…"), "folder", nui.BtnDefault, nui.BtnMd).Clicked() {
				go func() {
					var d string
					var err error
					if kind == "file" {
						d, err = fp.ChooseFile(nui.T("Choose an MCP config"), []string{"json", "jsonc", "toml"})
					} else {
						d, err = fp.ChooseFolder(nui.T("Choose a skills folder"))
					}
					if err != nil || d == "" {
						return
					}
					p.App.Update(func() { s.path = d; scan() })
				}()
			}
		}
	})
	ui.Row(c).Justify(ui.End).Children(func() {
		if previewBtn(c, s, strings.TrimSpace(s.path) == "") {
			scan()
		}
	})
}

func addURL(c *ui.Context, p *nui.Page, s *importSheet) {
	ok := httpRe.MatchString(strings.TrimSpace(s.url))
	goScan := func() {
		if ok {
			s.preview(p, client.ImportSource{Kind: "url", Text: strings.TrimSpace(s.url), Name: strings.TrimSpace(s.urlName), Transport: s.tp}, s.envRefs)
		}
	}
	if nui.TextBox(c, &s.url, "https://mcp.example.com/mcp").Font(nui.Mono).AutoFocus().Submitted() {
		goScan()
	}
	ui.Row(c).Gap(8).Children(func() {
		nui.TextBox(c, &s.urlName, nui.T("Name (optional)")).Width(200)
		nui.Seg(c, &s.tp, nui.Opts("", nui.T("Auto"), "http", "HTTP", "sse", "SSE"))
		ui.Box(c).Grow(1)
		if previewBtn(c, s, !ok) {
			goScan()
		}
	})
}

func dropZip(c *ui.Context, p *nui.Page, s *importSheet) {
	k := nui.Tok(c)
	take := func(path string) {
		s.zipErr = ""
		if !strings.HasSuffix(strings.ToLower(path), ".zip") {
			s.zipErr = nui.T("Drop a .zip file")
			return
		}
		go func() {
			b, err := os.ReadFile(path)
			p.App.Update(func() {
				if err != nil {
					s.zipErr = nui.ErrText(err)
					return
				}
				s.preview(p, client.ImportSource{Kind: "zip", Name: filepath.Base(path), Data: base64.StdEncoding.EncodeToString(b)}, false)
			})
		}()
	}
	z := ui.ButtonBase(c).Column().MinHeight(170).Gap(8).Center().Radius(nui.RCard).Border(1.5, k.Dash).BorderStyle(ui.BorderDashed).
		TextColor(k.Text2).Label(nui.T("Drop a zip of skills, or click to choose"))
	files, over := nui.DropFiles(z)
	if len(files) > 0 {
		take(files[0])
	}
	if over {
		z.BorderColor(k.Accent).Background(k.AccentSoft).TextColor(k.Text)
	} else if z.Hovered() {
		z.Background(k.Hover)
	}
	fp, canPick := p.App.Backend().(nui.FilePicker)
	if z.Clicked() && canPick {
		go func() {
			d, err := fp.ChooseFile(nui.T("Drop a zip of skills, or click to choose"), []string{"zip"})
			if err == nil && d != "" {
				p.App.Update(func() { take(d) })
			}
		}()
	}
	z.Children(func() {
		if s.busy {
			ui.Spinner(c).Size(16, 16)
		} else {
			nui.Icon(c, "arrow.down.circle", 22)
		}
		ui.Text(c, nui.T("Drop a zip of skills, or click to choose")).FontSize(nui.FSSm)
		if s.zipErr != "" {
			ui.Text(c, s.zipErr).FontSize(nui.FSSm).TextColor(k.OrangeFG)
		}
	})
}

func gitURL(c *ui.Context, p *nui.Page, s *importSheet) {
	ok := gitRe.MatchString(strings.TrimSpace(s.git))
	goScan := func() {
		if ok {
			s.preview(p, client.ImportSource{Kind: "git", Text: strings.TrimSpace(s.git), Ref: strings.TrimSpace(s.ref), Subpath: strings.TrimSpace(s.sub)}, false)
		}
	}
	if nui.TextBox(c, &s.git, "https://github.com/anthropics/skills").Font(nui.Mono).AutoFocus().Submitted() {
		goScan()
	}
	ui.Row(c).Gap(8).Children(func() {
		nui.TextBox(c, &s.ref, nui.T("Branch or tag")).Font(nui.Mono).Width(150)
		nui.TextBox(c, &s.sub, nui.T("Folder in the repository")).Font(nui.Mono).Grow(1).MinWidth(0)
		if previewBtn(c, s, !ok) {
			goScan()
		}
	})
}

func fromAgents(c *ui.Context, p *nui.Page, s *importSheet) {
	if !s.locsAsked {
		s.locsAsked = true
		src := p.App.Backend().Source()
		go func() {
			var l *client.ImportLocations
			err := client.ErrUnsupported
			if li, ok := src.(client.LibraryAPI); ok {
				l, err = li.ImportSources(context.Background(), "")
			}
			p.App.Update(func() {
				if err != nil {
					s.locsErr = nui.AgentdText(nui.ErrText(err))
				}
				if l == nil {
					l = &client.ImportLocations{}
				}
				s.locs = l
			})
		}()
	}
	if s.locsErr != "" {
		nui.ErrorText(c, s.locsErr)
		return
	}
	if s.locs == nil {
		ui.Row(c).MinHeight(120).Justify(ui.Center).Children(func() { ui.Spinner(c).Size(16, 16) })
		return
	}
	w := p.Workspace()
	nameOf := func(id string) string {
		for _, l := range s.locs.MCP {
			if l.Agent == id && l.Name != "" {
				return l.Name
			}
		}
		if w != nil {
			for _, pr := range w.Programs {
				if pr.ID == id {
					return pr.Name
				}
			}
		}
		return id
	}
	type opt struct{ id, name, tip string }
	var opts []opt
	if s.kind == "mcp" {
		seen := map[string]int{}
		for _, l := range s.locs.MCP {
			if i, ok := seen[l.Agent]; ok {
				opts[i].tip += "\n" + l.Path
				continue
			}
			seen[l.Agent] = len(opts)
			opts = append(opts, opt{l.Agent, nameOf(l.Agent), l.Path})
		}
	} else {
		ids := make([]string, 0, len(s.locs.Skills))
		for id := range s.locs.Skills {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			opts = append(opts, opt{id, nameOf(id), s.locs.Skills[id]})
		}
	}
	if len(opts) == 0 {
		nui.Empty(c, nui.T("No agent configs found on the Hub"), nil)
		return
	}
	choices := []nui.Option{{Value: "all", Label: nui.T("All agents")}}
	var tips []string
	tip := ""
	for _, o := range opts {
		choices = append(choices, nui.Option{Value: o.id, Label: o.name})
		tips = append(tips, o.tip)
		if o.id == s.agent {
			tip = o.tip
		}
	}
	if s.agent == "all" {
		tip = strings.Join(tips, "\n")
	}
	ui.Row(c).Gap(8).Children(func() {
		nui.Dropdown(c, &s.agent, choices, nui.DropdownOpts{Width: 360}).Tooltip(tip).Grow(1)
		ui.Box(c).Grow(1)
		if previewBtn(c, s, false) {
			s.preview(p, client.ImportSource{Kind: "agents", Agents: []string{s.agent}}, s.envRefs)
		}
	})
}

// ── The plan ────────────────────────────────────────────────

func planList(c *ui.Context, p *nui.Page, s *importSheet) {
	k := nui.Tok(c)
	for _, pr := range s.plan.Problems {
		ui.Text(c.Key(pr), nui.AgentdText(pr)).FontSize(nui.FSSm).TextColor(k.OrangeFG)
	}
	items := s.items(s.plan)
	if len(items) == 0 {
		nui.Empty(c, nui.T("Nothing to import"), nil)
		return
	}
	var can []item
	anySecret := false
	for _, it := range items {
		if pickable(it.action) {
			can = append(can, it)
		}
		if it.m != nil && len(it.m.Secrets) > 0 {
			anySecret = true
		}
	}
	all := len(can) > 0
	for _, it := range can {
		if !s.picked[it.name] {
			all = false
		}
	}
	ui.Row(c).Gap(12).Padding(0, 2).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			on := all
			if nui.CheckBox(c, &on, nui.T("Select all")).Disabled(len(can) == 0).Changed() {
				s.picked = map[string]bool{}
				if on {
					for _, it := range can {
						s.picked[it.name] = true
					}
				}
			}
			nui.SectLabel(c, nui.T("Select all"))
		})
		ui.Box(c).Grow(1)
		if s.kind == "mcp" && (anySecret || s.envRefs) {
			ui.Row(c).Gap(8).Tooltip(nui.T("Secrets become ${VAR} references. Set them in each agent's environment.")).Children(func() {
				on := s.envRefs
				if nui.CheckBox(c, &on, nui.T("Move secrets to variables")).Disabled(s.busy).Changed() {
					s.envRefs = on
					if s.src != nil {
						s.preview(p, *s.src, on)
					}
				}
				ui.Text(c, nui.T("Move secrets to variables")).FontSize(nui.FSSm).TextColor(k.Text)
				if s.busy {
					ui.Spinner(c).Size(12, 12)
				}
			})
		}
	})
	kit.Card(c).Padding(0).Gap(0).Dividers(1, nui.Tok(c).Hairline).Children(func() {
		for _, it := range items {
			planRow(c.Key(it.name+"/"+it.action), s, it)
		}
	})
}

func hostText(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	if i := strings.IndexByte(u, '/'); i >= 0 {
		u = u[:i]
	}
	return u
}

func bytesText(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+512)/1024)
	}
	return fmt.Sprintf("%d B", n)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return nui.T(one, n)
	}
	return nui.T(many, n)
}

// metaPart is a fact under an item: an icon, its words, a tip, warn.
type metaPart struct {
	icon, text, tip string
	warn            bool
}

func planRow(c *ui.Context, s *importSheet, it item) {
	k := nui.Tok(c)
	an, ok := actionName[it.action]
	if !ok {
		an.label = it.action
	}
	reason := nui.AgentdText(it.reason)
	line2, mono := "", false
	var meta []metaPart
	var net []string
	if m := it.m; m != nil {
		mono = true
		line2 = m.Runs
		if line2 == "" {
			line2 = m.URL
		}
		if n := len(m.EnvNeeded); n > 0 {
			t := m.EnvNeeded[0]
			if n > 1 {
				t = nui.T("{0} variables", n)
			}
			meta = append(meta, metaPart{icon: "lock", text: t, tip: strings.Join(m.EnvNeeded, "\n")})
		}
		if len(m.Secrets) > 0 {
			var tips []string
			for _, x := range m.Secrets {
				tips = append(tips, nui.AgentdText(x))
			}
			meta = append(meta, metaPart{icon: "lock", text: nui.T("Secret in the config"), tip: strings.Join(tips, "\n"), warn: true})
		}
		if m.OAuth != "" {
			meta = append(meta, metaPart{text: nui.T("Needs sign-in"), tip: m.OAuth, warn: true})
		}
		// started to check it: what it offers, or why it did not start
		if n := len(m.Tools); n > 0 {
			meta = append(meta, metaPart{icon: "wrench", text: plural(n, "{0} tool", "{0} tools"), tip: strings.Join(m.Tools, "\n")})
		} else if m.CheckError != "" {
			meta = append(meta, metaPart{text: nui.T("Did not start"), tip: nui.AgentdText(m.CheckError), warn: true})
		}
		net = m.Network
	} else if sk := it.s; sk != nil {
		line2 = sk.Description
		meta = append(meta, metaPart{icon: "doc", text: plural(sk.Files, "{0} file", "{0} files") + " · " + bytesText(sk.Bytes)})
		if n := len(sk.Scripts); n > 0 {
			var ps []string
			for _, x := range sk.Scripts {
				ps = append(ps, x.Path)
			}
			meta = append(meta, metaPart{icon: "terminal", text: plural(n, "{0} script", "{0} scripts"), tip: strings.Join(ps, "\n")})
		}
		if n := len(sk.Findings); n > 0 {
			var fs []string
			for _, f := range sk.Findings {
				l := ""
				if f.Line > 0 {
					l = fmt.Sprint(f.Line)
				}
				fs = append(fs, f.File+":"+l+" "+f.Text)
			}
			meta = append(meta, metaPart{text: plural(n, "{0} finding", "{0} findings"), tip: strings.Join(fs, "\n"), warn: true})
		}
		net = sk.Network
	}
	if len(net) > 0 {
		t := hostText(net[0])
		if len(net) > 1 {
			t = nui.T("{0} hosts", len(net))
		}
		at := 2
		if it.m != nil {
			at = 1
		}
		at = min(at, len(meta))
		part := metaPart{icon: "globe", text: t, tip: strings.Join(net, "\n")}
		meta = append(meta[:at], append([]metaPart{part}, meta[at:]...)...)
	}
	isOpen := s.open == it.name
	toggleOpen := func() {
		if isOpen {
			s.open = ""
		} else {
			s.open = it.name
		}
	}
	col := ui.Column(c)
	if s.picked[it.name] {
		col.Background(k.AccentSoft.Alpha(.5))
	}
	col.Children(func() {
		ui.Row(c).AlignItems(ui.Start).Gap(10).Padding(9, 8, 9, 12).Children(func() {
			on := s.picked[it.name]
			cb := nui.CheckBox(c, &on, it.name).Disabled(!pickable(it.action)).Margin(3, 0, 0, 0)
			if reason != "" {
				cb.Tooltip(reason)
			}
			if cb.Changed() {
				if on {
					s.picked[it.name] = true
				} else {
					delete(s.picked, it.name)
				}
			}
			body := ui.ButtonBase(c).Column().Grow(1).MinWidth(0).AlignItems(ui.Stretch).Label(it.name)
			if body.Clicked() {
				toggleOpen()
			}
			body.Children(func() {
				ui.Row(c).Gap(6).MinWidth(0).Children(func() {
					ui.Text(c, it.name).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
					if it.m != nil {
						tp := strings.ToUpper(it.m.Transport)
						if it.m.Transport == "stdio" {
							tp = nui.T("local")
						}
						nui.Chip(c, "", tp)
					}
					pl := nui.Pill(c, nui.T(an.label), an.tone)
					if reason != "" {
						pl.Tooltip(reason)
					}
				})
				if line2 != "" {
					t := ui.Text(c, line2).TextColor(k.Text2).SingleLine().Margin(2, 0, 0, 0).Tooltip(line2)
					if mono {
						t.Font(nui.Mono).FontSize(nui.FSXs)
					} else {
						t.FontSize(nui.FSSm)
					}
				}
				if len(meta) > 0 {
					ui.Row(c).Wrap().GapX(12).GapY(4).Margin(4, 0, 0, 0).Children(func() {
						for i, m := range meta {
							col := k.Text3
							if m.warn {
								col = k.OrangeFG
							}
							r := ui.Row(c.Key(i)).Gap(4).MaxWidth(260).TextColor(col)
							if m.tip != "" {
								r.Tooltip(m.tip)
							}
							r.Children(func() {
								if m.icon != "" {
									nui.Icon(c, m.icon, 11)
								}
								ui.Text(c, m.text).FontSize(nui.FSXs).TextColor(col).SingleLine()
							})
						}
					})
				}
			})
			icon, tip := "chevron.right", nui.T("Details")
			if isOpen {
				icon, tip = "chevron.down", nui.T("Hide details")
			}
			if nui.IconBtn(c, icon, tip, 12).Clicked() {
				toggleOpen()
			}
		})
		if isOpen {
			details(c, it)
		}
	})
}

func details(c *ui.Context, it item) {
	k := nui.Tok(c)
	type drow struct {
		label string
		build func()
	}
	var rows []drow
	text := func(s string) func() {
		return func() { ui.Text(c, s).FontSize(nui.FSSm).TextColor(k.Text) }
	}
	code := func(s string) func() {
		return func() {
			ui.Text(c, s).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text).Padding(5, 8).Radius(6).Background(k.Well).Selectable()
		}
	}
	chips := func(xs []string, gold bool) func() {
		return func() {
			ui.Row(c).Wrap().Gap(4).Children(func() {
				for _, x := range xs {
					if gold {
						nui.GoldChip(c.Key(x), x)
					} else {
						nui.Chip(c.Key(x), "", x)
					}
				}
			})
		}
	}
	lines := func(xs []string, warn bool) func() {
		return func() {
			col := k.Text
			if warn {
				col = k.OrangeFG
			}
			ui.Column(c).Gap(2).Children(func() {
				for _, x := range xs {
					ui.Text(c.Key(x), x).FontSize(nui.FSSm).TextColor(col)
				}
			})
		}
	}
	agentd := func(xs []string) []string {
		out := make([]string, len(xs))
		for i, x := range xs {
			out[i] = nui.AgentdText(x)
		}
		return out
	}
	if it.reason != "" {
		rows = append(rows, drow{nui.T("Why"), text(nui.AgentdText(it.reason))})
	}
	var network, notes []string
	var origin client.ImportOrigin
	from := ""
	if m := it.m; m != nil {
		if m.Runs != "" {
			rows = append(rows, drow{nui.T("Runs"), code(m.Runs)})
		}
		if m.URL != "" {
			rows = append(rows, drow{nui.T("Connects to"), code(m.URL)})
		}
		if m.Binary != "" {
			rows = append(rows, drow{nui.T("Program"), func() { ui.Text(c, m.Binary).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text) }})
		}
		if len(m.EnvNeeded) > 0 {
			rows = append(rows, drow{nui.T("Needs"), chips(m.EnvNeeded, true)})
		}
		if len(m.Env) > 0 {
			rows = append(rows, drow{nui.T("Environment"), chips(m.Env, false)})
		}
		if len(m.Headers) > 0 {
			rows = append(rows, drow{nui.T("Headers"), chips(m.Headers, false)})
		}
		if len(m.Secrets) > 0 {
			rows = append(rows, drow{nui.T("Secrets"), lines(agentd(m.Secrets), true)})
		}
		if m.OAuth != "" {
			rows = append(rows, drow{nui.T("Sign-in"), func() { ui.Text(c, m.OAuth).FontSize(nui.FSSm).TextColor(k.OrangeFG) }})
		}
		if len(m.Tools) > 0 {
			rows = append(rows, drow{nui.T("Tools"), chips(m.Tools, false)})
		} else if m.CheckError != "" {
			rows = append(rows, drow{nui.T("Started"), func() { ui.Text(c, nui.AgentdText(m.CheckError)).FontSize(nui.FSSm).TextColor(k.OrangeFG) }})
		}
		network, notes, origin, from = m.Network, m.Notes, m.Source, m.From
	} else if sk := it.s; sk != nil {
		if len(sk.Scripts) > 0 {
			rows = append(rows, drow{nui.T("Scripts"), func() {
				ui.Column(c).Gap(2).Children(func() {
					for _, x := range sk.Scripts {
						ui.Row(c.Key(x.Path)).Gap(8).Children(func() {
							ui.Text(c, x.Path).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text)
							t := x.Kind
							if x.Exec {
								t += " · " + nui.T("executable")
							}
							nui.Faint(c, t)
						})
					}
				})
			}})
		}
		if len(sk.Findings) > 0 {
			rows = append(rows, drow{nui.T("Findings"), func() {
				ui.Column(c).Gap(2).Children(func() {
					for i, f := range sk.Findings {
						ui.Column(c.Key(i)).Gap(1).Children(func() {
							n := findingName[f.Kind]
							if n == "" {
								n = f.Kind
							} else {
								n = nui.T(n)
							}
							loc := f.File
							if f.Line > 0 {
								loc += fmt.Sprintf(":%d", f.Line)
							}
							nui.Faint(c, n+" · "+loc)
							code(f.Text)()
						})
					}
				})
			}})
		}
		network, notes, origin = sk.Network, sk.Notes, sk.Source
	}
	if len(network) > 0 {
		rows = append(rows, drow{nui.T("Network"), chips(network, false)})
	}
	if len(notes) > 0 {
		rows = append(rows, drow{nui.T("Notes"), lines(agentd(notes), false)})
	}
	if from == "" {
		var parts []string
		commit := origin.Commit
		if len(commit) > 7 {
			commit = commit[:7]
		}
		for _, x := range []string{origin.Source, origin.Ref, origin.Path, commit} {
			if x != "" {
				parts = append(parts, x)
			}
		}
		from = strings.Join(parts, " · ")
	}
	if from != "" {
		rows = append(rows, drow{nui.T("From"), func() {
			ui.Text(c, from).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Tooltip(from)
		}})
	}
	ui.Column(c).Padding(2, 14, 12, 38).Gap(8).Children(func() {
		for i, r := range rows {
			ui.Grid(c.Key(i)).ColumnTracks(ui.Fixed(104), ui.Fr(1)).GapX(10).AlignItems(ui.Start).Children(func() {
				nui.SectLabel(c, r.label)
				ui.Column(c).MinWidth(0).Children(r.build)
			})
		}
	})
}
