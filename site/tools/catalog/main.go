// Command catalog makes the published Extensions catalog from the curated
// lists: site/catalog/v1.json (what the Hubs fetch from
// https://paddock.ing/catalog/v1.json), site/catalog/v1.meta.json (its
// time, counts and sha256) and the app's sample copy
// (app/client/sample/sample_catalog.json). From the repository root:
//
//	go run ./site/tools/catalog                  make the catalog from data/
//	go run ./site/tools/catalog -refresh         refresh the facts first (GITHUB_TOKEN; without it a dry run)
//	go run ./site/tools/catalog -avatars         fetch every owner's avatar again (no token)
//	go run ./site/tools/catalog -accept REPO...  move reviewed pins, then make the catalog
//
// The lists (data/curated_skills.json, data/curated_mcp.json) came from the
// research and are edited by hand to add or correct an entry. The Chinese
// for their English-only strings (what an item needs, a server's
// variables, sign-in and notes) is zh.json here; corrections to servers'
// start commands, their parameters and caveats, and the words for licences
// with terms of their own are overrides.json. An English string without
// its Chinese stops the run: the Chinese page hides nothing. A refresh
// (refresh.go) never moves a pin by itself: it reports what changed in
// REPORT.md for a person to read and accept. See README.md.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"paddock/internal/library"
)

type config struct {
	in, here, out, sample, prev, report string
	icons                               string // the app's avatars ("" for none)
	today                               string // YYYY-MM-DD, UTC
}

func main() {
	var cfg config
	flag.StringVar(&cfg.in, "in", "site/tools/catalog/data", "the curated lists")
	flag.StringVar(&cfg.here, "here", "site/tools/catalog", "this tool's folder (zh.json, overrides.json)")
	flag.StringVar(&cfg.out, "out", "site/catalog", "where v1.json and v1.meta.json go")
	flag.StringVar(&cfg.sample, "sample", "app/client/sample/sample_catalog.json", "the app's sample copy (\"\" for none)")
	flag.StringVar(&cfg.prev, "previous", "", "the catalog this one replaces (default: the one at -out), for the dates items were added")
	flag.StringVar(&cfg.report, "report", "site/tools/catalog/REPORT.md", "where a refresh writes its report")
	flag.StringVar(&cfg.icons, "icons", "app/nui/pages/library/icons", "the app's avatars of the entries' owners (\"\" for none)")
	avatars := flag.Bool("avatars", false, "fetch every owner's avatar again; else a refresh fetches the ones missing")
	refresh := flag.Bool("refresh", false, "refresh stars, dates, archived and heads from GitHub first (GITHUB_TOKEN; without it a dry run)")
	dry := flag.Bool("dry", false, "with -refresh: say what it would ask, ask nothing, change nothing")
	accept := flag.Bool("accept", false, "move the pins of the entries named after the flags (owner/repo[@sha], a server's name) to what the last refresh reported")
	imp := flag.String("import", "", "bring the research's curated files from this folder into -in (replaces the lists)")
	flag.Parse()
	if cfg.prev == "" {
		cfg.prev = filepath.Join(cfg.out, "v1.json")
	}
	cfg.today = time.Now().UTC().Format("2006-01-02")
	if *imp != "" {
		if err := importResearch(*imp, cfg.in); err != nil {
			fail(err)
		}
	}
	if *accept && flag.NArg() == 0 {
		fail(errors.New("-accept names the entries to accept: owner/repo[@sha] or a server's name"))
	}
	var err error
	switch {
	case *refresh:
		token := os.Getenv("GITHUB_TOKEN")
		if token == "" && !*dry {
			fmt.Println("catalog: GITHUB_TOKEN is not set: a dry run, nothing is asked or changed")
		}
		var acc []string
		if *accept {
			acc = flag.Args()
		}
		var f *fetcher
		if token != "" && !*dry {
			f = newFetcher(liveEndpoints, token)
		}
		err = runRefresh(cfg, f, acc, os.Stdout)
	case *avatars:
		err = fetchAvatars(cfg, avatarBase, true, os.Stdout)
	case *accept:
		err = runAccept(cfg, flag.Args(), os.Stdout)
	default:
		var d *data
		if d, err = loadData(cfg.in); err == nil {
			_, err = generate(cfg, d, os.Stdout)
		}
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "catalog:", err)
	os.Exit(1)
}

// generate makes the catalog from d and writes it; old is the one it
// replaces (empty when there was none).
func generate(cfg config, d *data, log io.Writer) (old library.Catalog, err error) {
	if miss := missingText(d); len(miss) > 0 {
		return old, fmt.Errorf("%d entries need text or a pin before they can be published:\n  %s", len(miss), strings.Join(miss, "\n  "))
	}
	zh := map[string]string{}
	over := map[string]override{}
	if err := readJSON(filepath.Join(cfg.here, "zh.json"), &zh); err != nil {
		return old, err
	}
	if err := readJSON(filepath.Join(cfg.here, "overrides.json"), &over); err != nil {
		return old, err
	}
	g := &gen{zh: zh, over: over, used: map[string]bool{}}
	c := &library.Catalog{Schema: library.CatalogSchema}
	day, err := time.Parse("2006-01-02", d.Skills.Generated)
	if err != nil {
		return old, fmt.Errorf("%s's generated %q: %w", skillsFile, d.Skills.Generated, err)
	}
	c.Generated = day.UTC()
	for _, k := range categories {
		c.Categories = append(c.Categories, library.CatalogCategory{ID: k.kind + ":" + k.id, Kind: k.kind, Title: library.Words{En: k.en, Zh: k.zh}})
	}
	for _, r := range d.Skills.Items {
		c.Items = append(c.Items, g.skillItem(r))
	}
	names := map[string]bool{}
	for _, s := range d.MCP.Items {
		it, err := g.serverItem(s, names)
		if err != nil {
			return old, err
		}
		c.Items = append(c.Items, it)
	}
	// an entry keeps the date it first came in (a new one: today); the
	// previous catalog's date becomes this one's Previous, so the app
	// shows "new this week"
	added := map[string]string{}
	if readJSON(cfg.prev, &old) == nil {
		for _, it := range old.Items {
			added[it.ID] = it.Added
		}
		if old.Generated.Before(c.Generated) {
			c.Previous = old.Generated
		} else {
			c.Previous = old.Previous
		}
	}
	for i := range c.Items {
		if a := added[c.Items[i].ID]; a != "" {
			c.Items[i].Added = a
		} else if c.Items[i].Added == "" {
			c.Items[i].Added = cfg.today
		}
	}
	if len(g.missing) > 0 {
		sort.Strings(g.missing)
		return old, fmt.Errorf("%d strings have no Chinese in zh.json:\n  %q", len(g.missing), strings.Join(g.missing, "\n  "))
	}
	if err := c.Check(); err != nil {
		return old, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(c); err != nil {
		return old, err
	}
	body := buf.Bytes()
	if err := os.MkdirAll(cfg.out, 0o755); err != nil {
		return old, err
	}
	if err := os.WriteFile(filepath.Join(cfg.out, "v1.json"), body, 0o644); err != nil {
		return old, err
	}
	sum := sha256.Sum256(body)
	counts := map[string]int{}
	for _, it := range c.Items {
		counts[it.Kind]++
		if it.Kind == "skill" {
			counts["skills"] += max(1, len(it.Skills))
		}
	}
	meta, _ := json.MarshalIndent(map[string]any{
		"schema": c.Schema, "generated": c.Generated, "made": time.Now().UTC().Truncate(time.Second),
		"bytes": len(body), "sha256": hex.EncodeToString(sum[:]),
		"counts": map[string]int{"skill_items": counts["skill"], "skills": counts["skills"], "mcp": counts["mcp"]},
	}, "", "  ")
	if err := os.WriteFile(filepath.Join(cfg.out, "v1.meta.json"), append(meta, '\n'), 0o644); err != nil {
		return old, err
	}
	if cfg.sample != "" {
		if err := os.WriteFile(cfg.sample, body, 0o644); err != nil {
			return old, err
		}
	}
	for n := range over {
		if !g.used[n] {
			fmt.Fprintf(log, "catalog: overrides.json names %q, which the data does not have\n", n)
		}
	}
	fmt.Fprintf(log, "%s: %d skill items (%d skills), %d MCP servers, %d bytes, sha256 %x\n",
		filepath.Join(cfg.out, "v1.json"), counts["skill"], counts["skills"], counts["mcp"], len(body), sum[:8])
	return old, nil
}

// override corrects or completes one server (by its name in the data),
// or gives a skill repository's licence in words (by owner/name).
type override struct {
	Use     string                 `json:"use,omitempty"` // stdio | remote: which start to install
	Command string                 `json:"command,omitempty"`
	Args    []string               `json:"args,omitempty"`
	URL     string                 `json:"url,omitempty"`
	Page    string                 `json:"page,omitempty"` // the page it opens, when the data has none
	Icon    string                 `json:"icon,omitempty"` // the GitHub owner whose avatar it shows, when it has no repository
	Params  []library.CatalogParam `json:"params,omitempty"`
	Manual  bool                   `json:"manual,omitempty"` // no command to install with
	Caveat  library.Words          `json:"caveat,omitzero"`
	License library.Words          `json:"license,omitzero"`
}

var categories = []struct{ kind, id, en, zh string }{
	{"skill", "code review & testing", "Coding & review", "编程与评审"},
	{"skill", "web & frontend", "Web & front end", "网页与前端"},
	{"skill", "images & design", "Design & images", "设计与图像"},
	{"skill", "documents", "Documents & slides", "文档与演示"},
	{"skill", "figures & charts", "Diagrams & figures", "图表与插图"},
	{"skill", "research & papers", "Research & papers", "研究与论文"},
	{"skill", "writing", "Writing", "写作"},
	{"skill", "data analysis", "Data analysis", "数据分析"},
	{"skill", "video & audio", "Video & audio", "视频与音频"},
	{"skill", "devops", "DevOps & cloud", "运维与云"},
	{"skill", "other", "Other", "其他"},
	{"mcp", "dev platforms", "Code & dev platforms", "代码与开发平台"},
	{"mcp", "browsers & web", "Browsers & the web", "浏览器与网页"},
	{"mcp", "search", "Search", "搜索"},
	{"mcp", "databases", "Databases", "数据库"},
	{"mcp", "design", "Design", "设计"},
	{"mcp", "docs & knowledge", "Docs & knowledge", "文档与知识"},
	{"mcp", "productivity", "Work & productivity", "办公与协作"},
	{"mcp", "communication", "Messaging", "消息"},
	{"mcp", "cloud & infra", "Cloud & infrastructure", "云与基础设施"},
	{"mcp", "files & system", "Files & this computer", "文件与本机"},
	{"mcp", "other", "Other", "其他"},
}

type gen struct {
	zh      map[string]string
	over    map[string]override
	used    map[string]bool
	missing []string
}

// words is an English string with its Chinese from zh.json.
func (g *gen) words(en string) library.Words {
	en = strings.TrimSpace(en)
	if en == "" {
		return library.Words{}
	}
	z, ok := g.zh[en]
	if !ok {
		g.missing = append(g.missing, en)
	}
	return library.Words{En: en, Zh: z}
}

func (g *gen) wordsList(ss []string) []library.Words {
	var out []library.Words
	for _, s := range ss {
		if w := g.words(s); w.En != "" {
			out = append(out, w)
		}
	}
	return out
}

func licenseOf(l license, o override) (spdx, class string, note library.Words) {
	if l.SPDX != nil {
		spdx = *l.SPDX
	}
	class = l.Class
	switch {
	case o.License.En != "":
		note = o.License
	case l.NoteEn != "":
		note = library.Words{En: l.NoteEn, Zh: l.NoteZh}
	case class == "permissive":
		note = library.Words{En: "Open licence: " + spdx, Zh: "开源许可：" + spdx}
	case class == "copyleft":
		note = library.Words{En: "Copyleft licence: " + spdx, Zh: "Copyleft 许可：" + spdx}
	case class == "non-commercial":
		note = library.Words{En: "Non-commercial use only (the author's terms): " + spdx, Zh: "仅限非商业使用（原作者的条款）：" + spdx}
	case class == "none":
		note = library.Words{En: "The author states no licence", Zh: "作者没有写明许可"}
	}
	return spdx, class, note
}

// files are a skill's files, its folders left out.
func files(fs []string) []string {
	var out []string
	for _, f := range fs {
		if f != "" && !strings.HasSuffix(f, "/") {
			out = append(out, f)
		}
	}
	return out
}

func folder(p string) string {
	d := strings.TrimSuffix(strings.TrimSuffix(p, "SKILL.md"), "/")
	return d
}

func (g *gen) skillItem(r skillRepo) library.CatalogItem {
	o, has := g.over[r.Repo]
	if has {
		g.used[r.Repo] = true
	}
	it := library.CatalogItem{
		ID: "skill:" + r.Repo, Kind: "skill", Category: "skill:" + r.Category,
		Repo: r.Repo, URL: r.URL, Stars: r.Stars, Pushed: r.LastPush, Added: r.Added,
		Official: r.Official, Verified: r.Verified, Flags: r.Flags,
		Install: library.CatalogInstall{Commit: r.Pin.Commit},
	}
	it.License, it.LicenseClass, it.LicenseNote = licenseOf(r.License, o)
	markArchived(&it, r.Archived)
	if len(r.Skills) == 1 {
		s := r.Skills[0]
		it.Name = s.Name
		it.Summary = library.Words{En: s.SummaryEn, Zh: s.SummaryZh}
		it.When = library.Words{En: s.WhenEn, Zh: s.WhenZh}
		it.Needs = g.wordsList(s.Needs)
		it.Files = files(s.Files)
		it.Install.Path = folder(s.Path)
		if s.RiskEn != "" {
			it.Risk = library.Words{En: s.RiskEn, Zh: s.RiskZh}
		}
		return it
	}
	it.Name = collectionName(r.Repo)
	it.Summary = library.Words{En: r.DescriptionEn, Zh: r.DescriptionZh}
	it.Needs = g.wordsList(r.Needs)
	it.Total = max(r.SkillsTotal, len(r.Skills))
	var risksEn, risksZh []string
	for _, s := range r.Skills {
		cs := library.CatalogSkill{Name: s.Name, Path: folder(s.Path), Summary: library.Words{En: s.SummaryEn, Zh: s.SummaryZh}}
		if s.RiskEn != "" {
			cs.Risk = library.Words{En: s.RiskEn, Zh: s.RiskZh}
			risksEn, risksZh = append(risksEn, s.RiskEn), append(risksZh, s.RiskZh)
		}
		it.Skills = append(it.Skills, cs)
	}
	if len(risksEn) > 0 {
		it.Risk = library.Words{En: strings.Join(risksEn, " "), Zh: strings.Join(risksZh, "")}
	}
	return it
}

// collectionName is a collection's name: its repository's, or the
// owner's for a generic one ("skills", "agent-skills").
func collectionName(repo string) string {
	owner, name, _ := strings.Cut(repo, "/")
	switch strings.ToLower(name) {
	case "skills", "agent-skills", "claude-skills", "claude-code-skills", "agent-skills-collection":
		return owner + " skills"
	}
	return name
}

var (
	envName   = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	secretish = regexp.MustCompile(`(?i)(token|secret|passw|api[_-]?key|apikey|access[_-]?key|private[_-]?key|credential|_pat$|^pat$|_PASS$)`)
	nonSlug   = regexp.MustCompile(`[^a-z0-9]+`)
)

func slug(s string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

// splitCommand splits a pinned command line into words (no quoting in
// the data; a quote would stop the run).
func splitCommand(s string) ([]string, error) {
	if strings.ContainsAny(s, "\"'`$|&;<>()") {
		return nil, fmt.Errorf("the command %q needs an override", s)
	}
	return strings.Fields(s), nil
}

// markArchived marks an entry whose repository its author archived: the
// flag keeps it out of Popular, the note says it in the detail. It still
// installs at its pin.
func markArchived(it *library.CatalogItem, archived bool) {
	if !archived {
		return
	}
	it.Flags = append(slices.Clone(it.Flags), "archived")
	it.Notes = append(it.Notes, library.Words{En: "Archived by its author: no more updates. It still installs at the pinned version.",
		Zh: "已归档：作者不再更新，仍可按固定的版本安装。"})
}

func (g *gen) serverItem(s server, names map[string]bool) (library.CatalogItem, error) {
	o, has := g.over[s.Name]
	if has {
		g.used[s.Name] = true
	}
	repo := ""
	if s.Repo != nil {
		repo = *s.Repo
	}
	id := "mcp:" + repo
	if repo == "" {
		id = "mcp:" + slug(strings.Fields(s.Name)[0])
	} else if repo == "modelcontextprotocol/servers" {
		id += "#" + s.Name
	}
	it := library.CatalogItem{
		ID: id, Kind: "mcp", Name: s.Name, Category: "mcp:" + s.Category,
		Summary: library.Words{En: s.DescriptionEn, Zh: s.DescriptionZh},
		Repo:    repo, URL: s.URL, Stars: s.Stars, Pushed: s.LastPush, Added: s.Added,
		Official: s.Official, Vendor: s.Vendor, Verified: s.Verified,
		Needs: g.wordsList(s.Needs), Caveat: o.Caveat, Params: o.Params,
	}
	it.License, it.LicenseClass, it.LicenseNote = licenseOf(s.License, o)
	for _, f := range s.Flags {
		if z, en, ok := strings.Cut(f, " / "); ok && strings.HasPrefix(z, "社区") {
			it.Notes = append(it.Notes, library.Words{En: en, Zh: z}) // "社区维护，非官方 / community-…"
			continue
		}
		if !strings.Contains(f, " ") {
			continue // a tag ("copyleft-licence"), said by the licence's words
		}
		it.Notes = append(it.Notes, g.words(f))
	}
	if it.URL == "" {
		it.URL = o.Page
	}
	it.Icon = o.Icon
	if s.Pin != nil {
		it.Install.Commit = s.Pin.Commit
	}
	// the server's name in the programs' configs
	base := slug(strings.Split(s.Name, " (")[0])
	if names[base] {
		base = slug(s.Name)
	}
	names[base] = true
	it.Install.Name = base

	remote, stdio := s.Start.Remote, s.Start.Stdio
	pinned := ""
	if stdio != nil {
		pinned = stdio.Pinned // a command without a pinned version is not installed
	}
	required := false
	for _, e := range s.Env {
		required = required || e.Required && envName.MatchString(e.Name)
	}
	use := o.Use
	if use == "" {
		// a hosted server signs in by itself (OAuth) or needs nothing; a
		// local one is given its keys here: one that needs a key runs
		// locally when it can
		use = "remote"
		if remote == nil || pinned != "" && required {
			use = "stdio"
		}
	}
	switch {
	case o.Manual:
	case use == "remote" && remote != nil:
		it.Install.Transport = "http"
		it.Install.URL = remote.URL
		if o.URL != "" {
			it.Install.URL = o.URL
		}
		a := strings.ToLower(remote.Auth + " " + s.Auth)
		switch {
		case strings.Contains(a, "oauth"):
			it.Auth = "oauth"
		case strings.Contains(a, "key") || strings.Contains(a, "token") || strings.Contains(a, "bearer"):
			it.Auth = "header"
		default:
			it.Auth = "none"
		}
		note := remote.Auth
		if note == "" || strings.EqualFold(note, "none") {
			note = s.Auth
		}
		if it.Auth != "none" {
			it.AuthNote = g.words(note)
		}
	case pinned != "":
		words, err := splitCommand(pinned)
		if o.Command != "" {
			words, err = append([]string{o.Command}, o.Args...), nil
		}
		if err != nil {
			return it, fmt.Errorf("%s: %w", s.Name, err)
		}
		it.Install.Transport = "stdio"
		it.Install.Command, it.Install.Args = words[0], words[1:]
		for _, e := range s.Env {
			if !envName.MatchString(e.Name) || !e.Required && !secretish.MatchString(e.Name) {
				continue // optional settings: the repository says them
			}
			it.Secrets = append(it.Secrets, library.CatalogSecret{Name: e.Name, Hint: g.words(e.What), Optional: !e.Required})
		}
	}
	if it.Install.Command == "" && it.Install.URL == "" {
		it.Install.Name = ""
		if it.Caveat.En == "" {
			it.Caveat = library.Words{En: "The catalog has no pinned command or address for it: set it up by hand from its repository.",
				Zh: "目录里没有它固定版本的启动命令或地址：请按它的仓库手动设置。"}
		}
	}
	markArchived(&it, s.Archived)
	return it, nil
}
