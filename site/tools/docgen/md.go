package main

import (
	"fmt"
	"html"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// heading is an h2 or h3 of a page, for the page's headings beside it.
type heading struct {
	level    int
	id, text string // text is HTML
}

// section is a page's text under one h2 (the intro before the first has
// no id), for the search index.
type section struct {
	id, head, text string
}

// renderer turns one page's Markdown into HTML.
type renderer struct {
	p    *page
	l    lang
	root string // the repository's root, where the pictures are read
	docs string // from the page to the docs' root
	up   string // from the page to the site's root
	b    strings.Builder
	sec  *section
	text strings.Builder // the plain text of the current section
}

var (
	reHeading = regexp.MustCompile(`^(#{1,3})\s+(.*?)(?:\s+\{#([a-z0-9-]+)\})?\s*$`)
	reItem    = regexp.MustCompile(`^(\s*)([-*]|\d+\.)\s+(.*)$`)
	reImage   = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)\)`)
	reLink    = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	reBold    = regexp.MustCompile(`\*\*(.+?)\*\*`)
	reEm      = regexp.MustCompile(`(^|[^\w*])\*([^\s*](?:[^*]*[^\s*])?)\*([^\w*]|$)`)
	reTag     = regexp.MustCompile(`<[^>]+>`)
	reSpace   = regexp.MustCompile(`\s+`)
)

// render fills p from its Markdown.
func render(p *page, src string, l lang, root string) error {
	r := &renderer{p: p, l: l, root: root, docs: strings.Repeat("../", p.depth())}
	r.up = r.docs + "../"
	if l.id == "zh" {
		r.up += "../"
	}
	p.ids = map[string]bool{}
	r.sec = &section{}
	if err := r.blocks(strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")); err != nil {
		return err
	}
	r.endSection()
	if p.title == "" {
		return fmt.Errorf("no # title")
	}
	p.body = r.b.String()
	return nil
}

func (r *renderer) endSection() {
	if r.sec == nil {
		return
	}
	t := strings.TrimSpace(reSpace.ReplaceAllString(r.text.String(), " "))
	if rs := []rune(t); len(rs) > 600 {
		t = string(rs[:600]) + "…"
	}
	r.sec.text = t
	if r.sec.id != "" || t != "" {
		r.p.sections = append(r.p.sections, *r.sec)
	}
	r.text.Reset()
}

// plain is the text of some HTML.
func plain(h string) string { return html.UnescapeString(reTag.ReplaceAllString(h, "")) }

// out writes HTML to the page and its text to the current section.
func (r *renderer) out(h string) {
	r.b.WriteString(h)
	r.text.WriteString(plain(h) + " ")
}

func (r *renderer) blocks(lines []string) error {
	var para []string
	flush := func() error {
		if len(para) == 0 {
			return nil
		}
		s := strings.Join(para, " ")
		para = nil
		// a picture alone is a figure, its alt text the caption
		if m := reImage.FindStringSubmatch(s); m != nil && strings.TrimSpace(s) == m[0] {
			return r.figure(m[1], m[2])
		}
		h, err := r.inline(s)
		if err != nil {
			return err
		}
		if r.p.desc == "" {
			d := []rune(strings.TrimSpace(plain(h)))
			if len(d) > 160 {
				d = append(d[:157], '…')
			}
			r.p.desc = string(d)
		}
		r.out("<p>" + h + "</p>\n")
		return nil
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		t := strings.TrimSpace(line)
		switch {
		case t == "":
			if err := flush(); err != nil {
				return err
			}
		case strings.HasPrefix(t, "```"):
			if err := flush(); err != nil {
				return err
			}
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			r.out("<pre><code>" + html.EscapeString(strings.Join(code, "\n")) + "</code></pre>\n")
		case strings.HasPrefix(t, "#") && reHeading.MatchString(t):
			if err := flush(); err != nil {
				return err
			}
			if err := r.heading(reHeading.FindStringSubmatch(t)); err != nil {
				return err
			}
		case t == "{{agents-table}}":
			if err := flush(); err != nil {
				return err
			}
			r.out(agentsTable(r.l))
		case strings.HasPrefix(t, "|"):
			if err := flush(); err != nil {
				return err
			}
			var rows []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
				rows = append(rows, strings.TrimSpace(lines[i]))
			}
			i--
			if err := r.table(rows); err != nil {
				return err
			}
		case strings.HasPrefix(t, ">"):
			if err := flush(); err != nil {
				return err
			}
			var note []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">"); i++ {
				note = append(note, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), ">")))
			}
			i--
			h, err := r.inline(strings.Join(note, " "))
			if err != nil {
				return err
			}
			r.out("<div class=\"note\"><p>" + h + "</p></div>\n")
		case reItem.MatchString(line) && len(para) == 0:
			n, err := r.list(lines[i:])
			if err != nil {
				return err
			}
			i += n - 1
		default:
			para = append(para, t)
		}
	}
	return flush()
}

func (r *renderer) heading(m []string) error {
	level := len(m[1])
	h, err := r.inline(m[2])
	if err != nil {
		return err
	}
	if level == 1 {
		if r.p.title != "" {
			return fmt.Errorf("a second # title")
		}
		r.p.title = plain(h)
		r.b.WriteString("<h1>" + h + "</h1>\n")
		r.text.WriteString(r.p.title + " ")
		return nil
	}
	id := m[3]
	if id == "" {
		id = slug(plain(h))
	}
	if r.p.ids[id] {
		return fmt.Errorf("heading id %q twice", id)
	}
	r.p.ids[id] = true
	r.p.toc = append(r.p.toc, heading{level: level, id: id, text: h})
	if level == 2 {
		r.endSection()
		r.sec = &section{id: id, head: plain(h)}
	}
	fmt.Fprintf(&r.b, "<h%d id=\"%s\">%s<a class=\"hash\" href=\"#%s\" aria-hidden=\"true\" tabindex=\"-1\">#</a></h%d>\n", level, id, h, id, level)
	r.text.WriteString(plain(h) + " ")
	return nil
}

// slug is an id made from a heading's text.
func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, c := range strings.ToLower(s) {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			b.WriteRune(c)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// cells are a table row's cells; \| is a | inside one.
func cells(row string) []string {
	const bar = "\x00"
	row = strings.ReplaceAll(row, `\|`, bar)
	row = strings.TrimSuffix(strings.TrimPrefix(row, "|"), "|")
	cs := strings.Split(row, "|")
	for i := range cs {
		cs[i] = strings.ReplaceAll(strings.TrimSpace(cs[i]), bar, "|")
	}
	return cs
}

func (r *renderer) table(rows []string) error {
	if len(rows) < 2 || strings.Trim(rows[1], "|-: ") != "" {
		return fmt.Errorf("a table needs a header row and a |---| row: %q", rows[0])
	}
	var b strings.Builder
	b.WriteString("<div class=\"table\"><table>\n<thead><tr>")
	for _, c := range cells(rows[0]) {
		h, err := r.inline(c)
		if err != nil {
			return err
		}
		b.WriteString("<th>" + h + "</th>")
	}
	b.WriteString("</tr></thead>\n<tbody>\n")
	for _, row := range rows[2:] {
		b.WriteString("<tr>")
		for _, c := range cells(row) {
			h, err := r.inline(c)
			if err != nil {
				return err
			}
			b.WriteString("<td>" + h + "</td>")
		}
		b.WriteString("</tr>\n")
	}
	b.WriteString("</tbody></table></div>\n")
	r.out(b.String())
	return nil
}

// list writes the list that starts at lines[0], one level of lists inside
// its items, and says how many lines it took.
func (r *renderer) list(lines []string) (int, error) {
	type item struct {
		text    []string
		sub     []string
		subList string
	}
	tag := "ul"
	if m := reItem.FindStringSubmatch(lines[0]); m[2] != "-" && m[2] != "*" {
		tag = "ol"
	}
	var items []*item
	n := 0
	for n < len(lines) {
		line := lines[n]
		t := strings.TrimSpace(line)
		if t == "" {
			// the list goes on past a blank line only with another item
			j := n + 1
			if j < len(lines) {
				if m := reItem.FindStringSubmatch(lines[j]); m != nil && m[1] == "" {
					n++
					continue
				}
			}
			break
		}
		m := reItem.FindStringSubmatch(line)
		indent := len(line) - len(strings.TrimLeft(line, " "))
		switch {
		case m != nil && m[1] == "":
			items = append(items, &item{text: []string{m[3]}})
		case len(items) == 0:
			return n, fmt.Errorf("a list's continuation without an item: %q", line)
		case m != nil && indent >= 2:
			it := items[len(items)-1]
			it.subList = "ul"
			if m[2] != "-" && m[2] != "*" {
				it.subList = "ol"
			}
			it.sub = append(it.sub, m[3])
		case indent >= 2:
			it := items[len(items)-1]
			if len(it.sub) > 0 {
				it.sub[len(it.sub)-1] += " " + t
			} else {
				it.text = append(it.text, t)
			}
		default:
			// a line not indented ends the list
			goto done
		}
		n++
	}
done:
	var b strings.Builder
	b.WriteString("<" + tag + ">\n")
	for _, it := range items {
		h, err := r.inline(strings.Join(it.text, " "))
		if err != nil {
			return n, err
		}
		b.WriteString("<li>" + h)
		if len(it.sub) > 0 {
			b.WriteString("<" + it.subList + ">")
			for _, s := range it.sub {
				sh, err := r.inline(s)
				if err != nil {
					return n, err
				}
				b.WriteString("<li>" + sh + "</li>")
			}
			b.WriteString("</" + it.subList + ">")
		}
		b.WriteString("</li>\n")
	}
	b.WriteString("</" + tag + ">\n")
	r.out(b.String())
	return n, nil
}

// figure is a picture of the site's (/img/…) with its caption.
func (r *renderer) figure(alt, src string) error {
	if !strings.HasPrefix(src, "/img/") {
		return fmt.Errorf("a picture must be one of the site's, /img/…: %s", src)
	}
	f, err := os.Open(filepath.Join(r.root, "site", filepath.FromSlash(src)))
	if err != nil {
		return err
	}
	defer f.Close()
	c, _, err := image.DecodeConfig(f)
	if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	a := html.EscapeString(alt)
	fmt.Fprintf(&r.b, "<figure><img src=\"%s%s\" alt=\"%s\" width=\"%d\" height=\"%d\" loading=\"lazy\"><figcaption>%s</figcaption></figure>\n",
		r.up, strings.TrimPrefix(src, "/"), a, c.Width, c.Height, a)
	return nil
}

// inline is one line's HTML: code, keys, links, bold, *em*.
func (r *renderer) inline(s string) (string, error) {
	var b strings.Builder
	parts := strings.Split(s, "`")
	if len(parts)%2 == 0 {
		return "", fmt.Errorf("an unclosed ` in %q", s)
	}
	for i, part := range parts {
		if i%2 == 1 {
			b.WriteString("<code>" + html.EscapeString(part) + "</code>")
			continue
		}
		t := html.EscapeString(part)
		t = strings.NewReplacer("&lt;kbd&gt;", "<kbd>", "&lt;/kbd&gt;", "</kbd>", "&lt;br&gt;", "<br>").Replace(t)
		if reImage.MatchString(t) {
			return "", fmt.Errorf("a picture inside text: %q", s)
		}
		var err error
		t = reLink.ReplaceAllStringFunc(t, func(m string) string {
			sm := reLink.FindStringSubmatch(m)
			u, ext, e := r.target(html.UnescapeString(sm[2]))
			if e != nil {
				err = e
			}
			if ext {
				return fmt.Sprintf("<a href=\"%s\" target=\"_blank\" rel=\"noopener\">%s</a>", html.EscapeString(u), sm[1])
			}
			return fmt.Sprintf("<a href=\"%s\">%s</a>", html.EscapeString(u), sm[1])
		})
		if err != nil {
			return "", err
		}
		for range 2 { // twice: one match takes the character between two
			t = reEm.ReplaceAllString(t, "$1<em>$2</em>$3")
		}
		b.WriteString(t)
	}
	// bold last, over the whole line: it may hold `code`
	return reBold.ReplaceAllString(b.String(), "<strong>$1</strong>"), nil
}

// target is where a link goes from this page, and whether it leaves the
// site. A page's slug (with #id) is another page of the docs; /… is the
// site's own; the rest is the web.
func (r *renderer) target(u string) (string, bool, error) {
	switch {
	case strings.HasPrefix(u, "http://"), strings.HasPrefix(u, "https://"), strings.HasPrefix(u, "mailto:"):
		return u, true, nil
	case strings.HasPrefix(u, "/"):
		if _, err := os.Stat(filepath.Join(r.root, "site", filepath.FromSlash(strings.SplitN(u, "#", 2)[0]))); err != nil {
			return "", false, fmt.Errorf("link %s: no such file in site/", u)
		}
		return r.up + strings.TrimPrefix(u, "/"), false, nil
	case strings.HasPrefix(u, "#"):
		r.p.links = append(r.p.links, r.p.slug+u)
		return u, false, nil
	}
	s, id, _ := strings.Cut(u, "#")
	r.p.links = append(r.p.links, u)
	h := r.docs + href(s)
	if id != "" {
		h += "#" + id
	}
	return h, false, nil
}

// checkLinks says which of p's links go to no page or no heading.
func checkLinks(p *page, pages map[string]*page) error {
	for _, u := range p.links {
		s, id, _ := strings.Cut(u, "#")
		q, ok := pages[s]
		if !ok {
			return fmt.Errorf("link to %q: no such page", u)
		}
		if id != "" && !q.ids[id] {
			return fmt.Errorf("link to %q: %s has no heading {#%s}", u, s, id)
		}
	}
	return nil
}
