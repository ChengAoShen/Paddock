package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
)

// outDirs are docgen's own: it makes them afresh each run.
var outDirs = []string{"site/docs", "site/zh/docs"}

// lang is one language of the docs: where its sources are, where its
// pages go, and the words around a page.
type lang struct {
	id    string // en, zh
	html  string // the <html lang>
	other string // the other language's id
	out   string // its pages, from the repository's root
	site  string // the site's root page of this language, from the site's root
	w     map[string]string
}

var langs = []lang{
	{id: "en", html: "en", other: "zh", out: "site/docs", site: "", w: map[string]string{
		"docs": "Docs", "title": "Paddock Docs", "search": "Search the docs", "toc": "On this page",
		"prev": "Previous", "next": "Next", "edit": "Edit this page on GitHub", "menu": "Menu",
		"download": "Download", "langname": "English", "langshort": "EN", "language": "Language",
		"x": "Paddock on X", "foot": "Paddock is not affiliated with any agent or model vendor.",
		"home": "Home", "changelog": "Changelog",
	}},
	{id: "zh", html: "zh-CN", other: "en", out: "site/zh/docs", site: "zh/", w: map[string]string{
		"docs": "文档", "title": "Paddock 文档", "search": "搜索文档", "toc": "本页内容",
		"prev": "上一页", "next": "下一页", "edit": "在 GitHub 上编辑本页", "menu": "目录",
		"download": "下载", "langname": "简体中文", "langshort": "中", "language": "语言",
		"x": "Paddock 的 X 账号", "foot": "Paddock 不隶属于任何 Agent 或模型厂商。",
		"home": "首页", "changelog": "更新日志",
	}},
}

func langByID(id string) lang {
	for _, l := range langs {
		if l.id == id {
			return l
		}
	}
	panic(id)
}

// group is a heading in the sidebar and its pages, in order.
type group struct {
	name  map[string]string // by language
	slugs []string
}

// readNav reads site/docs-src/nav.txt: "== English | 中文" starts a group,
// every other line that is not empty or a # comment is a page's slug.
func readNav(path string) ([]group, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var gs []group
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "=="):
			en, zh, ok := strings.Cut(strings.TrimSpace(line[2:]), "|")
			if !ok {
				return nil, fmt.Errorf("%s: %q: want == English | 中文", path, line)
			}
			gs = append(gs, group{name: map[string]string{"en": strings.TrimSpace(en), "zh": strings.TrimSpace(zh)}})
		default:
			if len(gs) == 0 {
				return nil, fmt.Errorf("%s: %q comes before any group", path, line)
			}
			gs[len(gs)-1].slugs = append(gs[len(gs)-1].slugs, line)
		}
	}
	return gs, sc.Err()
}

// page is one Markdown file made into HTML.
type page struct {
	slug, group string
	title       string
	desc        string
	body        string // the article's HTML, the title's h1 included
	toc         []heading
	sections    []section
	ids         map[string]bool // its headings' ids
	links       []string        // the other pages it links to: slug or slug#id
}

// depth is how many folders below the docs' root the page is.
func (p *page) depth() int {
	if p.slug == "index" {
		return 0
	}
	return 1
}

// href is the page's address from the docs' root.
func href(slug string) string {
	if slug == "index" {
		return ""
	}
	return slug + "/"
}

// build makes every page of both languages; the map's keys are paths
// from the repository's root (root).
func build(root string) (map[string][]byte, error) {
	src := filepath.Join(root, "site", "docs-src")
	gs, err := readNav(filepath.Join(src, "nav.txt"))
	if err != nil {
		return nil, err
	}
	var order []string
	groupOf := map[string]int{}
	for i, g := range gs {
		for _, s := range g.slugs {
			if _, dup := groupOf[s]; dup {
				return nil, fmt.Errorf("nav.txt: %s twice", s)
			}
			groupOf[s] = i
			order = append(order, s)
		}
	}
	out := map[string][]byte{}
	for _, l := range langs {
		// every Markdown file of the language is in the nav
		files, _ := filepath.Glob(filepath.Join(src, l.id, "*.md"))
		for _, f := range files {
			s := strings.TrimSuffix(filepath.Base(f), ".md")
			if _, ok := groupOf[s]; !ok {
				return nil, fmt.Errorf("%s is not in nav.txt", f)
			}
		}
		pages := map[string]*page{}
		for _, s := range order {
			b, err := os.ReadFile(filepath.Join(src, l.id, s+".md"))
			if err != nil {
				return nil, err
			}
			p := &page{slug: s, group: gs[groupOf[s]].name[l.id]}
			if err := render(p, string(b), l, root); err != nil {
				return nil, fmt.Errorf("%s/%s.md: %w", l.id, s, err)
			}
			pages[s] = p
		}
		// the links between pages: each one's page and heading exist
		for _, s := range order {
			if err := checkLinks(pages[s], pages); err != nil {
				return nil, fmt.Errorf("%s/%s.md: %w", l.id, s, err)
			}
		}
		var index []entry
		for i, s := range order {
			p := pages[s]
			var prev, next *page
			if i > 0 {
				prev = pages[order[i-1]]
			}
			if i+1 < len(order) {
				next = pages[order[i+1]]
			}
			out[filepath.Join(l.out, href(s), "index.html")] = []byte(layout(l, gs, pages, p, prev, next))
			for _, sec := range p.sections {
				u := href(s)
				if sec.id != "" {
					u += "#" + sec.id
				}
				index = append(index, entry{Page: p.title, Head: sec.head, URL: u, Text: sec.text})
			}
		}
		b, err := json.Marshal(index)
		if err != nil {
			return nil, err
		}
		out[filepath.Join(l.out, "search.json")] = append(b, '\n')
	}
	return out, nil
}

// entry is one section of a page in the search index.
type entry struct {
	Page string `json:"p"`
	Head string `json:"h,omitempty"`
	URL  string `json:"u"`
	Text string `json:"t"`
}

const repo = "https://github.com/ChengAoShen/Paddock"

// The site's two marks, as the home page has them.
const (
	ghMark = `<svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true"><path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z"/></svg>`
	xMark  = `<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M18.24 2.25h3.31l-7.23 8.26 8.5 11.24h-6.65l-5.21-6.82-5.97 6.82H1.68l7.73-8.84L1.25 2.25h6.83l4.71 6.23zm-1.16 17.52h1.83L7.08 4.13H5.12z"/></svg>`
	globe  = `<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.5 2.6 3.8 5.6 3.8 9s-1.3 6.4-3.8 9M12 3c-2.5 2.6-3.8 5.6-3.8 9s1.3 6.4 3.8 9"/></svg>`
	check  = `<svg class="ck" viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 8.5l3 3 6-7"/></svg>`
)

// layout is a whole page: the site's header, the sidebar, the article,
// previous and next, the page's headings, the site's footer.
func layout(l lang, gs []group, pages map[string]*page, p, prev, next *page) string {
	w := l.w
	e := html.EscapeString
	// up is the way from this page to the site's root; docs to the docs'.
	docs := strings.Repeat("../", p.depth())
	up := docs + "../"
	if l.id == "zh" {
		up += "../"
	}
	home := up + l.site
	ol := langByID(l.other)
	otherPage := up + ol.site + "docs/" + href(p.slug)
	title := p.title + " · " + w["title"]
	if p.slug == "index" {
		title = w["title"]
	}
	var b strings.Builder
	f := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	f("<!doctype html>\n<html lang=\"%s\">\n<head>\n<meta charset=\"utf-8\">\n", l.html)
	f("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	f("<title>%s</title>\n<meta name=\"description\" content=\"%s\">\n", e(title), e(p.desc))
	f("<link rel=\"icon\" href=\"%simg/icon-dark.png\">\n", up)
	f("<link rel=\"alternate\" hreflang=\"%s\" href=\"%s\">\n", ol.html, otherPage)
	f("<link rel=\"stylesheet\" href=\"%sstyle.css\">\n<link rel=\"stylesheet\" href=\"%sdocs.css\">\n</head>\n", up, up)
	f("<body class=\"docs\" data-docs=\"%s\" data-lang=\"%s\">\n\n", docs, l.id)

	// the site's header
	f("<nav class=\"top\"><div class=\"wrap\">\n")
	f("  <a class=\"brand\" href=\"%s\"><img src=\"%simg/mark-white.png\" alt=\"\">Paddock</a>\n", home, up)
	f("  <div class=\"links\"><a href=\"%s\">%s</a><a href=\"%s\" aria-current=\"page\">%s</a></div>\n", home, w["home"], docs, w["docs"])
	f("  <span class=\"spacer\"></span>\n")
	enHref, zhHref := up+"docs/"+href(p.slug), up+"zh/docs/"+href(p.slug)
	enOn, zhOn := l.id == "en", l.id == "zh"
	ck := func(on bool) string {
		if on {
			return check
		}
		return ""
	}
	f("  <div class=\"lang-pick\"><button type=\"button\" class=\"lang\" aria-haspopup=\"menu\" aria-expanded=\"false\" aria-label=\"%s\" title=\"%s\">%s<b>%s</b></button>", w["language"], w["language"], globe, w["langshort"])
	f("<div class=\"lang-menu\" role=\"menu\" hidden><a role=\"menuitemradio\" aria-checked=\"%t\" href=\"%s\" hreflang=\"en\" lang=\"en\">English%s</a><a role=\"menuitemradio\" aria-checked=\"%t\" href=\"%s\" hreflang=\"zh-CN\" lang=\"zh-CN\">简体中文%s</a></div></div>\n", enOn, enHref, ck(enOn), zhOn, zhHref, ck(zhOn))
	f("  <a class=\"nav-gh nav-x\" href=\"https://x.com/Paddock_ADE\" target=\"_blank\" rel=\"me noopener\" aria-label=\"%s\" title=\"%s\">%s</a>\n", w["x"], w["x"], xMark)
	f("  <a class=\"nav-gh\" href=\"%s\" target=\"_blank\" rel=\"noopener\" aria-label=\"GitHub\">%s<span>GitHub</span></a>\n", repo, ghMark)
	f("  <a class=\"btn white sm\" href=\"%s#download\">%s</a>\n", home, w["download"])
	f("</div></nav>\n\n")

	f("<div class=\"dwrap\">\n")
	// the sidebar: search, then the groups and their pages
	f("<aside class=\"dside\" id=\"dside\">\n")
	f("  <div class=\"dsearch\"><input type=\"search\" placeholder=\"%s\" aria-label=\"%s\" autocomplete=\"off\" spellcheck=\"false\"><kbd>/</kbd><div class=\"dresults\" role=\"listbox\" hidden></div></div>\n", w["search"], w["search"])
	f("  <nav class=\"dnav\" aria-label=\"%s\">\n", w["docs"])
	for _, g := range gs {
		f("    <p>%s</p>\n", e(g.name[l.id]))
		for _, s := range g.slugs {
			cur := ""
			if s == p.slug {
				cur = " aria-current=\"page\""
			}
			f("    <a href=\"%s%s\"%s>%s</a>\n", docs, href(s), cur, e(pages[s].title))
		}
	}
	f("  </nav>\n</aside>\n\n")

	// the article
	f("<main class=\"dmain\">\n")
	f("<button type=\"button\" class=\"dmenu\" aria-controls=\"dside\" aria-expanded=\"false\"><svg viewBox=\"0 0 16 16\" aria-hidden=\"true\"><path d=\"M2 4h12M2 8h12M2 12h12\"/></svg>%s</button>\n", w["menu"])
	f("<article class=\"prose\">\n<p class=\"dgroup\">%s</p>\n%s</article>\n", e(p.group), p.body)
	f("<nav class=\"dpn\">")
	if prev != nil {
		f("<a class=\"prev\" href=\"%s%s\"><small>%s</small><b>%s</b></a>", docs, href(prev.slug), w["prev"], e(prev.title))
	} else {
		f("<span></span>")
	}
	if next != nil {
		f("<a class=\"next\" href=\"%s%s\"><small>%s</small><b>%s</b></a>", docs, href(next.slug), w["next"], e(next.title))
	}
	f("</nav>\n")
	f("<p class=\"dedit\"><a href=\"%s/edit/main/site/docs-src/%s/%s.md\" target=\"_blank\" rel=\"noopener\">%s</a></p>\n", repo, l.id, p.slug, w["edit"])
	f("</main>\n\n")

	// the page's headings
	f("<aside class=\"dtoc\">")
	if len(p.toc) > 1 {
		f("<p>%s</p>", w["toc"])
		for _, h := range p.toc {
			cls := ""
			if h.level == 3 {
				cls = " class=\"h3\""
			}
			f("<a href=\"#%s\"%s>%s</a>", h.id, cls, h.text)
		}
	}
	f("</aside>\n</div>\n\n")

	// the site's footer
	f("<footer><div class=\"wrap\">\n")
	f("  <span>© 2026 Paddock · MIT</span><a href=\"%schangelog/\">%s</a><a href=\"%s\">%s</a><a href=\"%s\" target=\"_blank\" rel=\"noopener\">GitHub</a><a href=\"https://x.com/Paddock_ADE\" target=\"_blank\" rel=\"me noopener\">X</a>\n", docs, w["changelog"], otherPage, ol.w["langname"], repo)
	f("  <span class=\"spacer\"></span><span>%s</span>\n", w["foot"])
	f("</div></footer>\n\n")
	f("<script src=\"%ssite.js\"></script>\n<script src=\"%sdocs.js\"></script>\n</body>\n</html>\n", up, up)
	return b.String()
}
