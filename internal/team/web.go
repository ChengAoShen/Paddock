package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"paddock/internal/mcpbus"
)

const userAgent = "Mozilla/5.0 (compatible; Paddock/0.3; +web_fetch)"

// SearchResult is one web search hit.
type SearchResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet,omitempty"`
}

// Searcher is a web search backend.
type Searcher interface {
	Name() string
	Search(ctx context.Context, query string, n int) ([]SearchResult, error)
}

// DefaultSearcher picks a backend: Brave Search when BRAVE_API_KEY is
// set, else DuckDuckGo's HTML endpoint (no key needed).
func DefaultSearcher(c *http.Client) Searcher {
	if k := os.Getenv("BRAVE_API_KEY"); k != "" {
		return &Brave{Key: k, HTTP: c}
	}
	return &DuckDuckGo{HTTP: c}
}

// DuckDuckGo searches html.duckduckgo.com (no API key).
type DuckDuckGo struct {
	HTTP *http.Client
	Base string // default https://html.duckduckgo.com/html/
}

func (d *DuckDuckGo) Name() string { return "duckduckgo" }

func (d *DuckDuckGo) Search(ctx context.Context, q string, n int) ([]SearchResult, error) {
	base := d.Base
	if base == "" {
		base = "https://html.duckduckgo.com/html/"
	}
	req, err := http.NewRequestWithContext(ctx, "POST", base, strings.NewReader(url.Values{"q": {q}}.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)
	res, err := d.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("duckduckgo: %s", res.Status)
	}
	doc, err := html.Parse(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var out []SearchResult
	var walk func(*html.Node)
	walk = func(nd *html.Node) {
		if len(out) >= n {
			return
		}
		if nd.Type == html.ElementNode && hasClass(nd, "result") && !hasClass(nd, "result--ad") {
			var r SearchResult
			eachNode(nd, func(c *html.Node) {
				switch {
				case c.DataAtom == atom.A && hasClass(c, "result__a") && r.URL == "":
					r.Title = strings.TrimSpace(textOf(c))
					r.URL = ddgTarget(attr(c, "href"))
				case hasClass(c, "result__snippet") && r.Snippet == "":
					r.Snippet = strings.TrimSpace(collapse(textOf(c)))
				}
			})
			if r.URL != "" {
				out = append(out, r)
			}
			return
		}
		for c := nd.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return out, nil
}

// ddgTarget unwraps DuckDuckGo's redirect links (//duckduckgo.com/l/?uddg=...).
func ddgTarget(href string) string {
	if strings.HasPrefix(href, "//") {
		href = "https:" + href
	}
	u, err := url.Parse(href)
	if err != nil {
		return href
	}
	if t := u.Query().Get("uddg"); t != "" {
		return t
	}
	return href
}

// Brave uses the Brave Search API.
type Brave struct {
	Key  string
	HTTP *http.Client
}

func (b *Brave) Name() string { return "brave" }

func (b *Brave) Search(ctx context.Context, q string, n int) ([]SearchResult, error) {
	u := "https://api.search.brave.com/res/v1/web/search?" + url.Values{"q": {q}, "count": {fmt.Sprint(n)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Subscription-Token", b.Key)
	req.Header.Set("Accept", "application/json")
	res, err := b.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("brave: %s", res.Status)
	}
	var v struct {
		Web struct {
			Results []struct {
				Title       string `json:"title"`
				URL         string `json:"url"`
				Description string `json:"description"`
			} `json:"results"`
		} `json:"web"`
	}
	if err := json.NewDecoder(res.Body).Decode(&v); err != nil {
		return nil, err
	}
	var out []SearchResult
	for _, r := range v.Web.Results {
		out = append(out, SearchResult{Title: r.Title, URL: r.URL, Snippet: stripTags(r.Description)})
	}
	return out, nil
}

func (h *Hub) webSearch(ctx context.Context, q string, n int) (mcpbus.Result, error) {
	if strings.TrimSpace(q) == "" {
		return mcpbus.Errorf("give a query"), nil
	}
	if n <= 0 || n > 20 {
		n = 8
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := h.opts.Search.Search(ctx, q, n)
	if err != nil {
		return mcpbus.Errorf("web search (%s): %v", h.opts.Search.Name(), err), nil
	}
	if len(res) == 0 {
		return mcpbus.Text("No results."), nil
	}
	var b strings.Builder
	for i, r := range res {
		fmt.Fprintf(&b, "%d. %s\n   %s\n", i+1, r.Title, r.URL)
		if r.Snippet != "" {
			fmt.Fprintf(&b, "   %s\n", r.Snippet)
		}
	}
	return mcpbus.Text(b.String()), nil
}

func (h *Hub) webFetch(ctx context.Context, raw string, max int) (mcpbus.Result, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return mcpbus.Errorf("give an http(s) URL"), nil
	}
	if max <= 0 {
		max = 20000
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	text, err := Fetch(ctx, h.opts.HTTP, u.String())
	if err != nil {
		return mcpbus.Errorf("fetch %s: %v", raw, err), nil
	}
	if len(text) > max {
		text = text[:max] + fmt.Sprintf("\n\n…(truncated; %d characters in all — ask with a larger max_chars for more)", len(text))
	}
	return mcpbus.Text(text), nil
}

// Fetch downloads a page and returns readable text: HTML is reduced to
// its main content as markdown-ish text; text and JSON come back as is.
func Fetch(ctx context.Context, c *http.Client, u string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain,application/json;q=0.9,*/*;q=0.5")
	res, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return "", fmt.Errorf("%s", res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return "", err
	}
	mt, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if mt == "" {
		mt = http.DetectContentType(body)
		mt, _, _ = mime.ParseMediaType(mt)
	}
	switch {
	case mt == "text/html" || mt == "application/xhtml+xml":
		return Readable(string(body), res.Request.URL)
	case strings.HasPrefix(mt, "text/") || strings.Contains(mt, "json") || strings.Contains(mt, "xml") || strings.Contains(mt, "javascript"):
		return string(body), nil
	}
	return "", fmt.Errorf("%s content (%d bytes) is not text", mt, len(body))
}

// Readable extracts a page's main content (readability-style: drop
// navigation and chrome, prefer <article> / <main> / the densest block)
// as markdown-ish text with the title, headings, lists, links and code.
func Readable(page string, base *url.URL) (string, error) {
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		return "", err
	}
	var title string
	eachNode(doc, func(n *html.Node) {
		if n.DataAtom == atom.Title && title == "" {
			title = strings.TrimSpace(textOf(n))
		}
	})
	drop := map[atom.Atom]bool{atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Svg: true, atom.Nav: true,
		atom.Footer: true, atom.Header: true, atom.Aside: true, atom.Form: true, atom.Iframe: true, atom.Button: true,
		atom.Template: true, atom.Select: true}
	var prune func(*html.Node)
	prune = func(n *html.Node) {
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			if c.Type == html.CommentNode || (c.Type == html.ElementNode && (drop[c.DataAtom] || attr(c, "aria-hidden") == "true" ||
				attr(c, "hidden") != "" || hasClass(c, "sidebar") || hasClass(c, "nav") || hasClass(c, "menu") || hasClass(c, "cookie") || attr(c, "role") == "navigation")) {
				n.RemoveChild(c)
			} else {
				prune(c)
			}
			c = next
		}
	}
	prune(doc)
	root := pickMain(doc)
	var b strings.Builder
	if title != "" {
		b.WriteString("# " + title + "\n\n")
	}
	render(&b, root, base)
	out := tidy(b.String())
	if strings.TrimSpace(out) == "" {
		return "", errors.New("no readable text on the page")
	}
	return out, nil
}

func pickMain(doc *html.Node) *html.Node {
	var best *html.Node
	bestLen := 0
	eachNode(doc, func(n *html.Node) {
		if n.DataAtom == atom.Article || n.DataAtom == atom.Main || attr(n, "role") == "main" {
			if l := len(collapse(textOf(n))); l > bestLen {
				best, bestLen = n, l
			}
		}
	})
	if best != nil && bestLen > 200 {
		return best
	}
	// Densest block: the element whose direct paragraphs hold most text.
	eachNode(doc, func(n *html.Node) {
		if n.Type != html.ElementNode || (n.DataAtom != atom.Div && n.DataAtom != atom.Section && n.DataAtom != atom.Td) {
			return
		}
		l := 0
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.DataAtom == atom.P || c.DataAtom == atom.Pre || c.DataAtom == atom.Ul || c.DataAtom == atom.Ol || c.DataAtom == atom.Blockquote {
				l += len(collapse(textOf(c)))
			}
		}
		if l > bestLen {
			best, bestLen = n, l
		}
	})
	if best != nil && bestLen > 200 {
		return best
	}
	var body *html.Node
	eachNode(doc, func(n *html.Node) {
		if n.DataAtom == atom.Body && body == nil {
			body = n
		}
	})
	if body != nil {
		return body
	}
	return doc
}

func render(b *strings.Builder, n *html.Node, base *url.URL) {
	switch n.Type {
	case html.TextNode:
		b.WriteString(collapse(n.Data))
		return
	case html.ElementNode:
	default:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			render(b, c, base)
		}
		return
	}
	children := func() {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			render(b, c, base)
		}
	}
	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		level := int(n.Data[1] - '0')
		b.WriteString("\n\n" + strings.Repeat("#", level) + " " + strings.TrimSpace(collapse(textOf(n))) + "\n\n")
	case atom.P, atom.Div, atom.Section, atom.Article, atom.Main, atom.Table, atom.Blockquote, atom.Figure, atom.Dl:
		b.WriteString("\n\n")
		children()
		b.WriteString("\n\n")
	case atom.Br:
		b.WriteString("\n")
	case atom.Tr:
		b.WriteString("\n")
		children()
	case atom.Td, atom.Th:
		children()
		b.WriteString(" | ")
	case atom.Li:
		b.WriteString("\n- ")
		children()
	case atom.Dt:
		b.WriteString("\n")
		children()
		b.WriteString(": ")
	case atom.Pre:
		b.WriteString("\n\n```\n" + strings.Trim(textOf(n), "\n") + "\n```\n\n")
	case atom.Code:
		b.WriteString("`" + textOf(n) + "`")
	case atom.A:
		t := strings.TrimSpace(collapse(textOf(n)))
		href := attr(n, "href")
		if t == "" {
			return
		}
		if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(href, "javascript:") {
			b.WriteString(t)
			return
		}
		if base != nil {
			if u, err := base.Parse(href); err == nil {
				href = u.String()
			}
		}
		b.WriteString("[" + t + "](" + href + ")")
	case atom.Img:
		if alt := attr(n, "alt"); alt != "" {
			b.WriteString("[image: " + alt + "]")
		}
	case atom.Strong, atom.B:
		b.WriteString("**")
		children()
		b.WriteString("**")
	default:
		children()
	}
}

func tidy(s string) string {
	lines := strings.Split(s, "\n")
	var out []string
	blank := 0
	for _, l := range lines {
		l = strings.TrimRight(strings.TrimLeft(l, " \t"), " \t|")
		if strings.TrimSpace(l) == "" || l == "-" {
			blank++
			if blank > 1 {
				continue
			}
			l = ""
		} else {
			blank = 0
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func eachNode(n *html.Node, fn func(*html.Node)) {
	fn(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		eachNode(c, fn)
	}
}

func textOf(n *html.Node) string {
	var b strings.Builder
	eachNode(n, func(c *html.Node) {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	})
	return b.String()
}

func collapse(s string) string {
	f := strings.Join(strings.Fields(s), " ")
	if f == "" {
		if s != "" {
			return " "
		}
		return ""
	}
	if s[0] == ' ' || s[0] == '\n' || s[0] == '\t' {
		f = " " + f
	}
	if c := s[len(s)-1]; c == ' ' || c == '\n' || c == '\t' {
		f += " "
	}
	return f
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, class string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

func stripTags(s string) string {
	doc, err := html.Parse(strings.NewReader(s))
	if err != nil {
		return s
	}
	return strings.TrimSpace(collapse(textOf(doc)))
}
