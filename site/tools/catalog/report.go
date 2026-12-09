package main

// REPORT.md: what a refresh changed, what waits for a person, and what it
// asked against its budget. In CI it is the pull request's text.

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"paddock/internal/library"
)

type repoReview struct {
	repo, pin, head, since, pushed string
	skills                         []skillDiff
}

// quiet says no listed skill's folder changed.
func (r repoReview) quiet() bool {
	for _, s := range r.skills {
		if !s.unchanged || s.missing {
			return false
		}
	}
	return true
}

// lost says a listed skill is not at HEAD.
func (r repoReview) lost() bool {
	for _, s := range r.skills {
		if s.missing {
			return true
		}
	}
	return false
}

type versionLine struct{ name, was, now, since string }

type report struct {
	day                                                                   string
	accepted, added, removed, renamed, archived, licence, watch, problems []string
	reviews                                                               []repoReview
	versions                                                              []versionLine
	stars, pushed                                                         int
	notFetched                                                            int
	queries, points, remaining, raw, registry                             int
	// from the catalogs before and after
	items0, items1, newIDs, goneIDs, repinned int
}

// noteFetch counts a SKILL.md that was not fetched.
func (r *report) noteFetch(err error) {
	r.notFetched++
	if err != nil && !errors.Is(err, errBudget) {
		r.problems = append(r.problems, "取 SKILL.md："+err.Error())
	}
}

func (r *report) compare(old, cur library.Catalog) {
	was := map[string]library.CatalogItem{}
	for _, it := range old.Items {
		was[it.ID] = it
	}
	r.items0, r.items1 = len(old.Items), len(cur.Items)
	seen := map[string]bool{}
	for _, it := range cur.Items {
		seen[it.ID] = true
		o, ok := was[it.ID]
		switch {
		case !ok:
			r.newIDs++
		case o.Install.Commit != it.Install.Commit || o.Install.Command != it.Install.Command || !slices.Equal(o.Install.Args, it.Install.Args):
			r.repinned++
		}
	}
	for id := range was {
		if !seen[id] {
			r.goneIDs++
		}
	}
}

func short(sha string) string { return sha[:min(7, len(sha))] }

func (r *report) String() string {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	list := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		p("\n## %s\n", title)
		for _, l := range lines {
			p("- %s", l)
		}
	}
	p("# 扩展目录每周刷新 %s\n", r.day)
	p("固定的提交和版本都没有自动移动。要接受的，把下面「接受」后的写法（多个用逗号隔开）填进 Actions › Catalog › Run workflow 的 accept，或在本机运行 `go run ./site/tools/catalog -accept '<写法>'`。\n")
	left := "未知"
	if r.remaining >= 0 {
		left = fmt.Sprint(r.remaining)
	}
	p("请求：GitHub GraphQL %d/%d 次（%d/%d 点，令牌还剩 %s 点）；GitHub REST 0 次；raw.githubusercontent.com %d/%d 个文件；npm/PyPI %d/%d 次。\n",
		r.queries, maxQueries, r.points, maxPoints, left, r.raw, maxRaw, r.registry, maxRegistry)
	var loud, quiet []repoReview
	for _, rr := range r.reviews {
		if rr.quiet() {
			quiet = append(quiet, rr)
		} else {
			loud = append(loud, rr)
		}
	}
	p("- 目录条目：%d → %d（新增 %d，移除 %d，安装用的提交或命令变了 %d）。", r.items0, r.items1, r.newIDs, r.goneIDs, r.repinned)
	p("- 自动更新：stars %d 条，最近推送日期 %d 条。", r.stars, r.pushed)
	p("- 等人复核：%d 个技能仓库的 HEAD 变了（其中 %d 个列出的技能有改动），%d 个 MCP 有新版本。固定的提交和版本都没有动。", len(r.reviews), len(loud), len(r.versions))
	if r.notFetched > 0 {
		p("- %d 个 SKILL.md 没有取（超过每次 %d 个文件的上限或取失败），下次刷新再取。", r.notFetched, maxRaw)
	}
	list("已接受（固定提交或版本已移动）", r.accepted)

	if len(loud) > 0 {
		p("\n## 要复核：列出的技能有改动\n")
		p("读完改动再接受；接受后安装会用新的提交。\n")
		for _, rr := range loud {
			p("### %s `%s` → `%s`\n", rr.repo, short(rr.pin), short(rr.head))
			p("推送于 %s，%s 起等待。比较：https://github.com/%s/compare/%s...%s\n", rr.pushed, rr.since, rr.repo, rr.pin, rr.head)
			for _, s := range rr.skills {
				if s.unchanged && !s.missing {
					continue
				}
				dir := s.dir
				if dir == "" {
					dir = "（仓库根目录）"
				}
				if s.missing {
					p("- `%s`（%s）：HEAD 里没有了。接受前先从数据里删掉这个技能，或改成它的新路径。", dir, s.name)
					continue
				}
				var parts []string
				if s.skillChanged {
					switch {
					case s.notFetched:
						parts = append(parts, "SKILL.md 改了（没有取到内容）")
					case s.gonePin:
						parts = append(parts, fmt.Sprintf("SKILL.md 是新的（%d 行）", s.plus))
					default:
						parts = append(parts, fmt.Sprintf("SKILL.md 改了（+%d −%d 行）", s.plus, s.minus))
					}
				}
				if len(s.added) > 0 {
					parts = append(parts, "新增 "+strings.Join(s.added, "、"))
				}
				if len(s.removed) > 0 {
					parts = append(parts, "删除 "+strings.Join(s.removed, "、"))
				}
				if ch := slices.DeleteFunc(slices.Clone(s.changed), func(n string) bool { return n == "SKILL.md" }); len(ch) > 0 {
					parts = append(parts, "改动 "+strings.Join(ch, "、"))
				}
				p("- `%s`（%s）：%s", dir, s.name, strings.Join(parts, "；"))
				for _, l := range s.risky {
					p("  - **新增的风险行** %s", l)
				}
			}
			if rr.lost() {
				p("\n先在清单里删掉 HEAD 里没有了的技能（或改成新路径），再接受：`%s@%s`\n", rr.repo, rr.head)
			} else {
				p("\n接受：`%s@%s`\n", rr.repo, rr.head)
			}
		}
	}
	if len(quiet) > 0 {
		p("\n## HEAD 变了，列出的技能文件夹都没变\n")
		p("只是仓库别处有改动；接受只是把固定提交挪到新的 HEAD。\n")
		var names []string
		for _, rr := range quiet {
			p("- %s `%s` → `%s`（推送于 %s）", rr.repo, short(rr.pin), short(rr.head), rr.pushed)
			names = append(names, rr.repo+"@"+rr.head)
		}
		p("\n全部接受：`%s`", strings.Join(names, ", "))
	}
	if len(r.versions) > 0 {
		p("\n## MCP 有新版本（固定版本没有动）\n")
		p("| 服务 | 固定 | 最新 | 起始 | 接受 |")
		p("|---|---|---|---|---|")
		for _, v := range r.versions {
			p("| %s | %s | %s | %s | `%s@%s` |", v.name, v.was, v.now, v.since, v.name, v.now)
		}
	}
	list("新条目（added 记为今天）", r.added)
	list("已移除", r.removed)
	list("归档", r.archived)
	list("改名", r.renamed)
	list("许可证", r.licence)
	list("值得留意", r.watch)
	list("问题", r.problems)
	p("\n---\n每周的处理步骤见 `site/tools/catalog/README.md`。")
	return b.String()
}
