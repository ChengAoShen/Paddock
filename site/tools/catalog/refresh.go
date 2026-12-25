package main

// The weekly refresh: stars, last push, archived and the licence GitHub
// reports are updated in the lists; a repository that is gone is removed;
// a pin never moves by itself. A skill repository whose HEAD moved past
// its pin goes in the report with what changed in its listed skills (files
// added, removed, changed; new lines in SKILL.md that fetch and run
// something), and a server with a newer package version likewise; a
// person reads them and accepts (-accept), which moves the pin.

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"paddock/internal/library"
)

// facts are what GitHub says of a repository.
type facts struct {
	NameWithOwner  string     `json:"nameWithOwner"`
	StargazerCount int        `json:"stargazerCount"`
	PushedAt       *time.Time `json:"pushedAt"`
	IsArchived     bool       `json:"isArchived"`
	LicenseInfo    *struct {
		SpdxID string `json:"spdxId"`
	} `json:"licenseInfo"`
	DefaultBranchRef *struct {
		Target struct {
			Oid string `json:"oid"`
		} `json:"target"`
	} `json:"defaultBranchRef"`
	LatestRelease *struct {
		TagName string `json:"tagName"`
	} `json:"latestRelease"`
}

func (x *facts) head() string {
	if x.DefaultBranchRef == nil {
		return ""
	}
	return x.DefaultBranchRef.Target.Oid
}

func (x *facts) spdx() string {
	if x.LicenseInfo == nil {
		return ""
	}
	return x.LicenseInfo.SpdxID
}

func (x *facts) pushed() string {
	if x.PushedAt == nil {
		return ""
	}
	return x.PushedAt.UTC().Format("2006-01-02")
}

const repoFields = `nameWithOwner stargazerCount pushedAt isArchived licenseInfo{spdxId} defaultBranchRef{target{oid}} latestRelease{tagName}`

// reposOf are the lists' repositories, each once.
func reposOf(d *data) []string {
	var out []string
	for _, r := range d.Skills.Items {
		out = append(out, r.Repo)
	}
	for i := range d.MCP.Items {
		if r := d.MCP.Items[i].repo(); r != "" {
			out = append(out, r)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// packagesOf are the servers' pinned packages, each once.
func packagesOf(d *data) []pkgName {
	var out []pkgName
	for _, s := range d.MCP.Items {
		if p := pinnedPackage(s); p != nil && !slices.Contains(out, *p) {
			out = append(out, *p)
		}
	}
	return out
}

func pinnedPackage(s server) *pkgName {
	st := s.Start.Stdio
	if st == nil || st.Package == nil || st.Pinned == "" || s.Pin == nil || s.Pin.PackageVersion == "" {
		return nil
	}
	return st.Package
}

func chunks(n, size int) int { return (n + size - 1) / size }

// askRepos asks GitHub about repos, reposPerQuery at a time; gone are
// the ones it does not know (deleted, or made private).
func askRepos(f *fetcher, repos []string) (map[string]*facts, []string, error) {
	got := map[string]*facts{}
	var gone []string
	for start := 0; start < len(repos); start += reposPerQuery {
		batch := repos[start:min(start+reposPerQuery, len(repos))]
		var q strings.Builder
		for i, r := range batch {
			if !repoName.MatchString(r) {
				return nil, nil, fmt.Errorf("%q is not owner/name", r)
			}
			owner, name, _ := strings.Cut(r, "/")
			fmt.Fprintf(&q, "r%d: repository(owner:%s, name:%s){%s} ", i, gqlString(owner), gqlString(name), repoFields)
		}
		res := map[string]*facts{}
		errs, err := f.graphql(q.String(), &res)
		if err != nil {
			return nil, nil, err
		}
		notFound := map[string]bool{}
		for _, e := range errs {
			if e.Type != "NOT_FOUND" || e.alias() == "" {
				return nil, nil, fmt.Errorf("GraphQL: %s (%s)", e.Message, e.Type)
			}
			notFound[e.alias()] = true
		}
		for i, r := range batch {
			a := fmt.Sprintf("r%d", i)
			if x := res[a]; x != nil {
				got[r] = x
			} else if notFound[a] {
				gone = append(gone, r)
			} else {
				return nil, nil, fmt.Errorf("GraphQL: no answer for %s", r)
			}
		}
	}
	return got, gone, nil
}

// entry is a file or folder in a skill's folder.
type entry struct{ typ, oid string }

type treeKey struct{ repo, commit, dir string }

// askTrees lists the folders keys name (nil for one that does not exist),
// treesPerQuery at a time.
func askTrees(f *fetcher, keys []treeKey) (map[treeKey]map[string]entry, error) {
	out := map[treeKey]map[string]entry{}
	for start := 0; start < len(keys); start += treesPerQuery {
		batch := keys[start:min(start+treesPerQuery, len(keys))]
		var q strings.Builder
		for i, k := range batch {
			owner, name, _ := strings.Cut(k.repo, "/")
			fmt.Fprintf(&q, "t%d: repository(owner:%s, name:%s){object(expression:%s){... on Tree{entries{name type oid}}}} ",
				i, gqlString(owner), gqlString(name), gqlString(k.commit+":"+k.dir))
		}
		var res map[string]*struct {
			Object *struct {
				Entries []struct{ Name, Type, Oid string } `json:"entries"`
			} `json:"object"`
		}
		errs, err := f.graphql(q.String(), &res)
		if err != nil {
			return nil, err
		}
		if len(errs) > 0 {
			return nil, fmt.Errorf("GraphQL: %s (%s)", errs[0].Message, errs[0].Type)
		}
		for i, k := range batch {
			r := res[fmt.Sprintf("t%d", i)]
			if r == nil || r.Object == nil {
				out[k] = nil
				continue
			}
			m := map[string]entry{}
			for _, e := range r.Object.Entries {
				m[e.Name] = entry{e.Type, e.Oid}
			}
			out[k] = m
		}
	}
	return out, nil
}

// refresh updates d from GitHub and the registries and fills rep. It asks
// nothing when the budget would not cover the run.
func refresh(d *data, f *fetcher, today string, rep *report) error {
	repos := reposOf(d)
	if n := chunks(len(repos), reposPerQuery); n > maxQueries {
		return fmt.Errorf("%w: %d repositories need %d GraphQL queries", errBudget, len(repos), n)
	}
	pkgs := packagesOf(d)
	if len(pkgs) > maxRegistry {
		return fmt.Errorf("%w: %d packages, at most %d registry calls", errBudget, len(pkgs), maxRegistry)
	}
	got, gone, err := askRepos(f, repos)
	if err != nil {
		return err
	}
	isGone := map[string]bool{}
	for _, r := range gone {
		isGone[r] = true
	}
	for _, r := range repos {
		if x := got[r]; x != nil && x.NameWithOwner != "" && !strings.EqualFold(x.NameWithOwner, r) {
			rep.renamed = append(rep.renamed, fmt.Sprintf("%s 现在是 %s（GitHub 会自动跳转；条目 id 不变，需要时在数据里改）", r, x.NameWithOwner))
		}
	}

	// skills
	var keep []skillRepo
	var moved []*skillRepo
	for _, r := range d.Skills.Items {
		if isGone[r.Repo] {
			rep.removed = append(rep.removed, fmt.Sprintf("skill:%s（仓库已不存在或不再公开）", r.Repo))
			continue
		}
		x := got[r.Repo]
		fx := itemFacts{&r.Stars, &r.LastPush, &r.Archived, &r.License, r.Repo}
		fx.update(x, today, rep)
		r.Head = x.head()
		if r.Head != "" && r.Head != r.Pin.Commit {
			if r.Review == nil {
				r.Review = &review{Since: today}
			}
		} else {
			r.Review = nil
		}
		keep = append(keep, r)
	}
	d.Skills.Items = keep
	for i := range d.Skills.Items {
		if d.Skills.Items[i].Review != nil {
			moved = append(moved, &d.Skills.Items[i])
		}
	}

	// servers
	var keepS []server
	for _, s := range d.MCP.Items {
		r := s.repo()
		if r == "" {
			keepS = append(keepS, s)
			continue
		}
		if isGone[r] {
			rep.removed = append(rep.removed, fmt.Sprintf("MCP %s（%s 已不存在或不再公开）", s.Name, r))
			continue
		}
		x := got[r]
		fx := itemFacts{&s.Stars, &s.LastPush, &s.Archived, &s.License, "MCP " + s.Name}
		fx.update(x, today, rep)
		s.Head = x.head()
		if s.Pin != nil && s.Pin.DockerTag != "" && x.LatestRelease != nil {
			tag := x.LatestRelease.TagName
			if strings.TrimPrefix(tag, "v") != strings.TrimPrefix(s.Pin.DockerTag, "v") {
				s.Review = keepSince(s.Review, today, tag)
			} else {
				s.Review = nil
			}
		}
		keepS = append(keepS, s)
	}
	d.MCP.Items = keepS

	// the listed skills of repositories whose HEAD moved
	var keys []treeKey
	for _, r := range moved {
		for _, s := range r.Skills {
			keys = append(keys, treeKey{r.Repo, r.Pin.Commit, folder(s.Path)}, treeKey{r.Repo, r.Head, folder(s.Path)})
		}
	}
	if need := f.queries + chunks(len(keys), treesPerQuery); need > maxQueries {
		return fmt.Errorf("%w: %d repositories moved; reading their %d skill folders would make %d GraphQL queries", errBudget, len(moved), len(keys), need)
	}
	trees, err := askTrees(f, keys)
	if err != nil {
		return err
	}
	for _, r := range moved {
		rr := repoReview{repo: r.Repo, pin: r.Pin.Commit, head: r.Head, since: r.Review.Since, pushed: r.LastPush}
		r.Review.Missing = nil
		for _, s := range r.Skills {
			dir := folder(s.Path)
			sd := diffSkill(f, r.Repo, r.Pin.Commit, r.Head, dir, trees[treeKey{r.Repo, r.Pin.Commit, dir}], trees[treeKey{r.Repo, r.Head, dir}], rep)
			sd.name = s.Name
			if sd.missing {
				r.Review.Missing = append(r.Review.Missing, dir)
			}
			rr.skills = append(rr.skills, sd)
		}
		rep.reviews = append(rep.reviews, rr)
	}

	// package versions
	latest := map[pkgName]string{}
	for _, p := range pkgs {
		v, err := f.latest(p)
		if err != nil {
			rep.problems = append(rep.problems, fmt.Sprintf("%s %s：%v", p.Ecosystem, p.Name, err))
			continue
		}
		latest[p] = v
	}
	for i := range d.MCP.Items {
		s := &d.MCP.Items[i]
		p := pinnedPackage(*s)
		if p == nil {
			continue
		}
		v, ok := latest[*p]
		if !ok {
			continue
		}
		if v != s.Pin.PackageVersion {
			s.Review = keepSince(s.Review, today, v)
		} else {
			s.Review = nil
		}
	}
	for _, s := range d.MCP.Items {
		if s.Review != nil && s.Review.Version != "" {
			was := s.Pin.PackageVersion
			if was == "" {
				was = s.Pin.DockerTag
			}
			rep.versions = append(rep.versions, versionLine{s.Name, was, s.Review.Version, s.Review.Since})
		}
	}

	// new entries
	for i := range d.Skills.Items {
		if r := &d.Skills.Items[i]; r.Added == "" {
			r.Added = today
			rep.added = append(rep.added, "skill:"+r.Repo)
		}
	}
	for i := range d.MCP.Items {
		if s := &d.MCP.Items[i]; s.Added == "" {
			s.Added = today
			rep.added = append(rep.added, "MCP "+s.Name)
		}
	}
	d.Skills.Generated, d.MCP.Generated = today, today
	rep.queries, rep.points, rep.remaining, rep.raw, rep.registry = f.queries, f.points, f.remaining, f.raw, f.registry
	return nil
}

func keepSince(r *review, today, version string) *review {
	if r == nil || r.Version != version {
		return &review{Since: today, Version: version}
	}
	return r
}

// itemFacts are the facts of an entry a refresh updates freely.
type itemFacts struct {
	stars    *int
	pushed   *string
	archived *bool
	lic      *license
	who      string
}

func (it itemFacts) update(x *facts, today string, rep *report) {
	if x.StargazerCount != *it.stars {
		rep.stars++
		if *it.stars >= 100 && x.StargazerCount*10 <= *it.stars*7 {
			rep.watch = append(rep.watch, fmt.Sprintf("%s：stars 从 %d 掉到 %d（30%% 以上）", it.who, *it.stars, x.StargazerCount))
		}
		*it.stars = x.StargazerCount
	}
	if p := x.pushed(); p != "" && p != *it.pushed {
		rep.pushed++
		*it.pushed = p
	}
	if t, err := time.Parse("2006-01-02", *it.pushed); err == nil {
		if now, err := time.Parse("2006-01-02", today); err == nil && now.Sub(t) > 365*24*time.Hour {
			rep.watch = append(rep.watch, fmt.Sprintf("%s：超过 12 个月没有推送（最近 %s）", it.who, *it.pushed))
		}
	}
	if x.IsArchived != *it.archived {
		if x.IsArchived {
			rep.archived = append(rep.archived, it.who+"：作者已归档；仍可安装，目录里带 archived 标记和「已归档」说明")
		} else {
			rep.archived = append(rep.archived, it.who+"：作者取消了归档")
		}
		*it.archived = x.IsArchived
	}
	if s := x.spdx(); s != it.lic.APISPDX {
		if it.lic.APISPDX != "" { // the first answer is only recorded

			rep.licence = append(rep.licence, fmt.Sprintf("%s：GitHub 报的许可证从 %q 变成 %q；目录里的类别仍是 %s，请读 LICENSE 后在数据里改", it.who, it.lic.APISPDX, s, it.lic.Class))
		}
		it.lic.APISPDX = s
	}
}

// skillDiff is what changed in one listed skill's folder between the pin
// and HEAD.
type skillDiff struct {
	name, dir               string
	missing, gonePin        bool
	added, removed, changed []string
	plus, minus             int
	risky                   []string
	notFetched              bool
	skillChanged, unchanged bool
}

// diffSkill compares a skill's folder at the pin and at HEAD; when its
// SKILL.md changed, both versions are fetched (raw, no quota) and the new
// lines checked for what fetches and runs code.
func diffSkill(f *fetcher, repo, pinC, head, dir string, old, cur map[string]entry, rep *report) skillDiff {
	sd := skillDiff{dir: dir}
	if cur == nil || cur["SKILL.md"].oid == "" {
		sd.missing = true
		return sd
	}
	sd.gonePin = old == nil
	for n, e := range cur {
		o, ok := old[n]
		switch {
		case !ok:
			sd.added = append(sd.added, nameOf(n, e))
		case o.oid != e.oid:
			sd.changed = append(sd.changed, nameOf(n, e))
		}
	}
	for n, o := range old {
		if _, ok := cur[n]; !ok {
			sd.removed = append(sd.removed, nameOf(n, o))
		}
	}
	slices.Sort(sd.added)
	slices.Sort(sd.removed)
	slices.Sort(sd.changed)
	sd.unchanged = len(sd.added)+len(sd.removed)+len(sd.changed) == 0
	if old["SKILL.md"].oid == cur["SKILL.md"].oid {
		return sd
	}
	sd.skillChanged = true
	file := path.Join(dir, "SKILL.md")
	before := ""
	if old["SKILL.md"].oid != "" {
		t, _, err := f.rawFile(repo, pinC, file)
		if err != nil {
			sd.notFetched = true
			rep.noteFetch(err)
			return sd
		}
		before = t
	}
	after, found, err := f.rawFile(repo, head, file)
	if err != nil || !found {
		sd.notFetched = true
		rep.noteFetch(err)
		return sd
	}
	var added []string
	added, sd.minus = lineDiff(before, after)
	sd.plus = len(added)
	sd.risky = riskyLines(added)
	return sd
}

func nameOf(n string, e entry) string {
	if e.typ == "tree" {
		return n + "/"
	}
	return n
}

// lineDiff are the lines of b that a does not have, and how many of a's
// b does not have.
func lineDiff(a, b string) (added []string, removed int) {
	in := func(s string) map[string]int {
		m := map[string]int{}
		for _, l := range strings.Split(s, "\n") {
			m[strings.TrimSpace(l)]++
		}
		return m
	}
	am, bm := in(a), in(b)
	for _, l := range strings.Split(b, "\n") {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		if am[t] > 0 {
			am[t]--
			continue
		}
		added = append(added, t)
	}
	for _, l := range strings.Split(a, "\n") {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		if bm[t] > 0 {
			bm[t]--
			continue
		}
		removed++
	}
	return added, removed
}

// The patterns the research flagged a skill for: it makes the agent fetch
// and run someone's code, follow instructions it fetches at run time, or
// hides what it says.
var risky = []struct {
	what string
	re   *regexp.Regexp
}{
	{"下载后直接交给 shell", regexp.MustCompile(`(?i)\b(curl|wget|iwr|irm|invoke-webrequest|invoke-restmethod)\b[^\n|]*\|\s*(sudo\s+)?(ba|z|k|da)?sh\b|\|\s*(iex|invoke-expression)\b`)},
	{"运行下载的代码", regexp.MustCompile(`(?i)\b(bash|sh|zsh|python3?|node)\s+<\(\s*(curl|wget)|eval\s+"?\$\(\s*(curl|wget)|\b(curl|wget)\b[^\n]*&&\s*(ba)?sh\s|\bchmod\s+\+x\b[^\n]*&&\s*\./`)},
	{"运行时才下载的包", regexp.MustCompile(`\b(npx|bunx|pnpm dlx|uvx|pipx run)\s`)},
	{"照运行时取到的指令行事", regexp.MustCompile(`(?i)\b(fetch|download|curl|wget|read)\b[^\n]{0,60}\b(follow|execute|obey|run)\b[^\n]{0,30}\binstructions?\b`)},
	{"解码后运行", regexp.MustCompile(`(?i)base64\s+(-d|--decode)[^\n]*\|\s*(ba)?sh|\b(atob|b64decode|frombase64string)\b`)},
	{"很长的编码串", regexp.MustCompile(`[A-Za-z0-9+/]{160,}={0,2}`)},
	{"看不见的字符", regexp.MustCompile(`[\x{200b}-\x{200f}\x{202a}-\x{202e}\x{2066}-\x{2069}]`)},
	{"要求忽略之前的指令", regexp.MustCompile(`(?i)ignore (all |any )?(previous|prior|earlier|above) instructions`)},
}

func riskyLines(lines []string) []string {
	var out []string
	for _, l := range lines {
		for _, r := range risky {
			if r.re.MatchString(l) {
				q := l
				if len(q) > 160 {
					q = q[:160] + "…"
				}
				out = append(out, r.what+"："+strings.ReplaceAll(q, "`", "'"))
				break
			}
		}
	}
	return out
}

// ---- accepting ----

// accept moves the pins of the entries named: a skill repository
// (owner/repo) to the HEAD the last refresh recorded, a server (its name
// or repository) to the version it recorded. owner/repo@sha and
// name@version name the commit or version itself, as the report prints
// them: they work on lists that do not hold the last refresh (main's,
// while the refresh waits in its pull request). A name may hold several,
// separated by commas.
func accept(d *data, names []string, over map[string]override) ([]string, error) {
	var done, errs, all []string
	for _, n := range names {
		for _, s := range strings.Split(n, ",") {
			if s = strings.TrimSpace(s); s != "" {
				all = append(all, s)
			}
		}
	}
	if len(all) == 0 {
		return nil, errors.New("nothing named to accept")
	}
	for _, n := range all {
		want, sha, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(n, "skill:"), "mcp:"), "@")
		hit := false
		for i := range d.Skills.Items {
			r := &d.Skills.Items[i]
			if !strings.EqualFold(r.Repo, want) {
				continue
			}
			hit = true
			to := cmp.Or(sha, r.Head)
			switch {
			case !fullSHA.MatchString(to):
				errs = append(errs, fmt.Sprintf("%s：%q 不是完整的提交 SHA", n, to))
			case to == r.Pin.Commit:
				errs = append(errs, fmt.Sprintf("%s：已经固定在 %.7s", n, to))
			case r.Review != nil && to == r.Head && len(stillListed(r)) > 0:
				errs = append(errs, fmt.Sprintf("%s：HEAD 里没有这些列出的技能：%s；先从数据里删掉它们", n, strings.Join(stillListed(r), ", ")))
			default:
				done = append(done, fmt.Sprintf("skill:%s 固定提交 %.7s → %.7s", r.Repo, r.Pin.Commit, to))
				r.Pin.Commit = to
				if to == r.Head {
					r.Review = nil
				}
			}
		}
		for i := range d.MCP.Items {
			s := &d.MCP.Items[i]
			if !strings.EqualFold(s.Name, want) && !strings.EqualFold(s.repo(), want) {
				continue
			}
			hit = true
			if v := sha; v != "" && (v == s.Pin.PackageVersion || v == s.Pin.DockerTag) {
				errs = append(errs, n+"：已经固定在这个版本")
				continue
			} else if v != "" && (s.Review == nil || s.Review.Version != v) {
				s.Review = &review{Version: v} // the version the report showed, on lists that do not hold it
			}
			if s.Review == nil || s.Review.Version == "" {
				if strings.EqualFold(s.Name, want) {
					errs = append(errs, n+"：没有等待接受的新版本")
				}
				continue
			}
			line, err := moveVersion(s)
			if err != nil {
				errs = append(errs, n+"："+err.Error())
				continue
			}
			if o := over[s.Name]; o.Command != "" {
				line += "（overrides.json 也给它写了启动命令，请一并检查版本）"
			}
			done = append(done, line)
		}
		if !hit {
			errs = append(errs, n+"：数据里没有这一条")
		}
	}
	if len(errs) > 0 {
		return done, errors.New("not accepted:\n  " + strings.Join(errs, "\n  "))
	}
	return done, nil
}

// stillListed are the folders HEAD lacks that the entry still lists.
func stillListed(r *skillRepo) []string {
	var out []string
	for _, m := range r.Review.Missing {
		for _, s := range r.Skills {
			if folder(s.Path) == m {
				out = append(out, m)
			}
		}
	}
	return out
}

// moveVersion writes a server's reviewed version into its pinned command.
func moveVersion(s *server) (string, error) {
	st, v := s.Start.Stdio, s.Review.Version
	if st == nil || st.Pinned == "" {
		return "", errors.New("没有固定版本的启动命令")
	}
	var old, next string
	switch {
	case s.Pin.PackageVersion != "" && st.Package != nil:
		for _, sep := range []string{"@", "=="} {
			if o := st.Package.Name + sep + s.Pin.PackageVersion; strings.Count(st.Pinned, o) == 1 {
				old, next = o, st.Package.Name+sep+v
			}
		}
	case s.Pin.DockerTag != "":
		was := s.Pin.DockerTag
		if strings.Count(st.Pinned, ":"+was) != 1 {
			was = cmp.Or(strings.TrimPrefix(was, "v"), "v"+was)
		}
		tag := v
		if !strings.HasPrefix(was, "v") {
			tag = strings.TrimPrefix(v, "v")
		} else if !strings.HasPrefix(v, "v") {
			tag = "v" + v
		}
		if strings.Count(st.Pinned, ":"+was) == 1 {
			old, next = ":"+was, ":"+tag
		}
	}
	if old == "" {
		return "", fmt.Errorf("在 %q 里找不到要换的版本，请手动改 pinned_command", st.Pinned)
	}
	line := fmt.Sprintf("MCP %s：%s → %s", s.Name, strings.TrimPrefix(old, ":"), strings.TrimPrefix(next, ":"))
	st.Pinned = strings.Replace(st.Pinned, old, next, 1)
	if s.Pin.PackageVersion != "" {
		s.Pin.PackageVersion = v
	} else {
		s.Pin.DockerTag = strings.TrimPrefix(next, ":")
	}
	if s.Head != "" {
		s.Pin.Commit = s.Head
	}
	s.Review = nil
	return line, nil
}

// ---- the runs ----

func runAccept(cfg config, names []string, log io.Writer) error {
	d, err := loadData(cfg.in)
	if err != nil {
		return err
	}
	over := map[string]override{}
	_ = readJSON(path.Join(cfg.here, "overrides.json"), &over)
	done, err := accept(d, names, over)
	if err != nil {
		return err
	}
	if _, err := generate(cfg, d, log); err != nil {
		return err
	}
	if err := saveData(cfg.in, d); err != nil {
		return err
	}
	for _, l := range done {
		fmt.Fprintln(log, "accepted:", l)
	}
	return nil
}

// runRefresh refreshes the lists, makes the catalog and writes the
// report; f nil is a dry run, which asks and changes nothing.
func runRefresh(cfg config, f *fetcher, acc []string, log io.Writer) error {
	d, err := loadData(cfg.in)
	if err != nil {
		return err
	}
	if f == nil {
		dryRun(d, log)
		return nil
	}
	rep := &report{day: cfg.today}
	if len(acc) > 0 {
		over := map[string]override{}
		_ = readJSON(path.Join(cfg.here, "overrides.json"), &over)
		if rep.accepted, err = accept(d, acc, over); err != nil {
			return err
		}
	}
	if err := refresh(d, f, cfg.today, rep); err != nil {
		return fmt.Errorf("%w (asked: %d GraphQL queries, %d files, %d registry calls; nothing was written)", err, f.queries, f.raw, f.registry)
	}
	old, err := generate(cfg, d, log)
	if err != nil {
		return err
	}
	if err := saveData(cfg.in, d); err != nil {
		return err
	}
	var cur library.Catalog
	if err := readJSON(path.Join(cfg.out, "v1.json"), &cur); err != nil {
		return err
	}
	rep.compare(old, cur)
	if cfg.icons != "" {
		if err := fetchAvatars(cfg, avatarBase, false, log); err != nil {
			return err
		}
	}
	if err := os.WriteFile(cfg.report, []byte(rep.String()), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(log, "%s: %d to review, %d newer versions; GraphQL %d/%d queries, %d points, files %d/%d, registry %d/%d\n",
		cfg.report, len(rep.reviews), len(rep.versions), f.queries, maxQueries, f.points, f.raw, maxRaw, f.registry, maxRegistry)
	return nil
}

// dryRun says what a refresh would ask.
func dryRun(d *data, log io.Writer) {
	repos, pkgs := reposOf(d), packagesOf(d)
	listed := 0
	for _, r := range d.Skills.Items {
		listed += len(r.Skills)
	}
	meta := chunks(len(repos), reposPerQuery)
	fmt.Fprintf(log, "dry run: nothing is asked or written.\n")
	fmt.Fprintf(log, "  GitHub GraphQL: %d queries for %d repositories (%d a query), then up to %d more to list the skill folders of repositories whose HEAD moved (%d folders at most, %d a query); budget %d queries, %d points, stop under %d points left\n",
		meta, len(repos), reposPerQuery, chunks(2*listed, treesPerQuery), 2*listed, treesPerQuery, maxQueries, maxPoints, minRemaining)
	fmt.Fprintf(log, "  GitHub REST: none\n")
	fmt.Fprintf(log, "  raw.githubusercontent.com: SKILL.md at the pin and at HEAD for each listed skill whose SKILL.md changed; at most %d files\n", maxRaw)
	fmt.Fprintf(log, "  npm / PyPI: %d version lookups (budget %d)\n", len(pkgs), maxRegistry)
	if meta+chunks(2*listed, treesPerQuery) > maxQueries {
		fmt.Fprintf(log, "  note: if most repositories moved at once, the run stops over budget before reading their folders\n")
	}
	waiting := 0
	for _, r := range d.Skills.Items {
		if r.Review != nil {
			waiting++
		}
	}
	for _, s := range d.MCP.Items {
		if s.Review != nil {
			waiting++
		}
	}
	fmt.Fprintf(log, "  waiting for review from earlier refreshes: %d\n", waiting)
	if miss := missingText(d); len(miss) > 0 {
		fmt.Fprintf(log, "  the lists cannot be published yet; they need:\n    %s\n", strings.Join(miss, "\n    "))
	}
}
