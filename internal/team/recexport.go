package team

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"paddock/internal/convimport"
	"paddock/internal/masking"
	"paddock/internal/store"
)

// Exports of a conversation, or of its tree (tree=1: it and everything
// below it):
//
//	markdown  the current branch of each, readable; tool calls folded
//	json      lossless: a convimport.Bundle with every message of every
//	          branch (importable again)
//	html      a share bundle: one self-contained page (no network, inline
//	          styles and images) with the current branch, the other branches
//	          folded, and the JSON bundle embedded
//
// Secrets (API keys, tokens, private keys, passwords in URLs) are masked
// always (internal/masking), whatever the privacy switch says.

// exportItem is one conversation being exported.
type exportItem struct {
	row  store.ConvRow
	sess store.Session
	msgs []store.Message // all, oldest first
	head string
}

func (h *Hub) exportItems(id string, tree bool) ([]exportItem, error) {
	if _, err := h.conversation(id); err != nil {
		return nil, err
	}
	ids := []string{id}
	if tree {
		var err error
		if ids, err = h.db.Subtree(id); err != nil {
			return nil, err
		}
	}
	var out []exportItem
	for _, s := range ids {
		row, err := h.db.Conversation(s)
		if err != nil {
			continue
		}
		if row.DeletedAt.IsZero() || s == id {
			sess, _ := h.db.Session(s)
			msgs, err := h.db.Messages(s)
			if err != nil {
				return nil, err
			}
			out = append(out, exportItem{row: row, sess: sess, msgs: msgs, head: sess.Head})
		}
	}
	return out, nil
}

// Bundle builds the lossless export of a conversation (or its tree).
func (h *Hub) bundle(items []exportItem) convimport.Bundle {
	b := convimport.Bundle{Format: convimport.BundleFormat, Version: convimport.BundleVersion, Exported: time.Now().UTC()}
	if len(items) > 0 {
		b.Root = items[0].row.ID
	}
	for _, it := range items {
		bc := convimport.BundleConversation{Session: it.sess, Project: it.row.Project, ProjectName: it.row.ProjectName,
			Archived: it.row.Archived, Imported: it.row.Imported, SourceID: it.row.SourceID, Head: it.head, Messages: it.msgs}
		if p, err := h.db.ProjectByID(it.row.Project); err == nil {
			bc.ProjectRepo = p.Repo
		}
		if u := h.db.GetUsage(it.row.ID); u.Used > 0 || u.InputTokens > 0 || u.OutputTokens > 0 {
			bc.Usage = &u
		}
		b.Conversations = append(b.Conversations, bc)
	}
	return b
}

var slugRe = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func exportName(it exportItem, ext string) string {
	s := strings.Trim(slugRe.ReplaceAllString(firstNonEmpty(it.row.Title, it.row.Name, it.row.ID), "-"), "-")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	return firstNonEmpty(s, it.row.ID) + "." + ext
}

func (h *Hub) serveExport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	format := strings.ToLower(firstNonEmpty(q.Get("format"), "markdown"))
	items, err := h.exportItems(r.PathValue("id"), boolParam(q.Get("tree"), false))
	if err != nil {
		reply(w, nil, err)
		return
	}
	mask := true // always, whatever Settings › Privacy says: an export leaves the machine
	var data []byte
	var mime, ext string
	switch format {
	case "markdown", "md":
		data, mime, ext = []byte(h.exportMarkdown(items, mask)), "text/markdown; charset=utf-8", "md"
	case "json":
		data, mime, ext = h.exportJSON(items, mask), "application/json", "json"
	case "html", "share":
		data, mime, ext = []byte(h.exportHTML(items, mask)), "text/html; charset=utf-8", "html"
	default:
		reply(w, nil, badRequest(fmt.Errorf("format must be markdown, json or html, not %q", format)))
		return
	}
	name := exportName(items[0], ext)
	if boolParam(q.Get("envelope"), false) {
		reply(w, map[string]any{"name": name, "mime": mime, "text": string(data), "masked": mask}, nil)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, asciiName(name), urlEscape(name)))
	if ext == "html" {
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func asciiName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 128 && r != '"' && r != '\\' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func urlEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// newMasker is a throwaway masker for one export.
func newMasker() *masking.Masker { return masking.New(nil, masking.Options{}) }

func (h *Hub) exportJSON(items []exportItem, mask bool) []byte {
	b := h.bundle(items)
	b.Masked = mask
	data := jsonBody(b)
	if mask {
		if out, _, err := newMasker().MaskJSON(data); err == nil {
			var v any
			if json.Unmarshal(out, &v) == nil {
				data = jsonBody(v)
			}
		}
	}
	return data
}

// branchOf is the path from the root to leaf, as indexes into msgs.
func branchOf(msgs []store.Message, leaf string) []store.Message {
	byID := map[string]store.Message{}
	for _, m := range msgs {
		byID[m.ID] = m
	}
	var out []store.Message
	seen := map[string]bool{}
	for id := leaf; id != "" && !seen[id]; {
		m, ok := byID[id]
		if !ok {
			break
		}
		seen[id] = true
		out = append(out, m)
		id = m.Parent
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// otherBranches are the leaves not on the current branch, each with the
// part of its branch that is not shared with an earlier one.
func otherBranches(msgs []store.Message, head string) [][]store.Message {
	children := map[string]int{}
	for _, m := range msgs {
		children[m.Parent]++
	}
	shown := map[string]bool{}
	for _, m := range branchOf(msgs, head) {
		shown[m.ID] = true
	}
	var out [][]store.Message
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if children[m.ID] > 0 || shown[m.ID] {
			continue
		}
		var part []store.Message
		for _, x := range branchOf(msgs, m.ID) {
			if !shown[x.ID] {
				part = append(part, x)
				shown[x.ID] = true
			}
		}
		if len(part) > 0 {
			out = append(out, part)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i][0].Created.Before(out[j][0].Created) })
	return out
}

func (h *Hub) currentBranch(it exportItem) []store.Message {
	head := it.head
	if head == "" && len(it.msgs) > 0 {
		head = it.msgs[len(it.msgs)-1].ID
	}
	return branchOf(it.msgs, head)
}

func who(m store.Message) string {
	if m.Role == "user" {
		return "User"
	}
	if m.Role == "system" {
		return "System"
	}
	s := "Assistant"
	if m.Agent != "" {
		s += " (" + m.Agent
		if m.Model != "" {
			s += " / " + m.Model
		}
		s += ")"
	}
	return s
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "\n…"
	}
	return s
}

func fence(s string) string {
	f := "```"
	for strings.Contains(s, f) {
		f += "`"
	}
	return f + "\n" + s + "\n" + f
}

func headerLines(it exportItem) []string {
	var l []string
	agent := firstNonEmpty(it.row.Agent, "?")
	if it.row.Model != "" {
		agent += " / " + it.row.Model
	}
	l = append(l, "Agent: "+agent)
	if it.row.ProjectName != "" {
		l = append(l, "Project: "+it.row.ProjectName)
	}
	l = append(l, "Device: "+firstNonEmpty(it.row.Device, "local"))
	if it.row.Dir != "" {
		l = append(l, "Directory: "+it.row.Dir)
	}
	if it.row.Imported != "" {
		l = append(l, "Imported from: "+it.row.Imported)
	}
	l = append(l, "Started: "+it.row.Created.Format(time.RFC3339), "Updated: "+it.row.Updated.Format(time.RFC3339), "Conversation: "+it.row.ID)
	return l
}

func (h *Hub) exportMarkdown(items []exportItem, mask bool) string {
	var b strings.Builder
	for i, it := range items {
		level := "#"
		if i > 0 {
			level = "##"
			b.WriteString("\n---\n\n")
		}
		title := firstNonEmpty(it.row.Title, it.row.Name, it.row.ID)
		if it.row.Name != "" && it.row.Name != title {
			title = it.row.Name + ": " + title
		}
		fmt.Fprintf(&b, "%s %s\n\n", level, title)
		for _, l := range headerLines(it) {
			fmt.Fprintf(&b, "- %s\n", l)
		}
		b.WriteString("\n")
		for _, m := range h.currentBranch(it) {
			fmt.Fprintf(&b, "%s# %s · %s\n\n", level, who(m), m.Created.Format("2006-01-02 15:04"))
			for _, c := range m.Content {
				switch c.Type {
				case "text":
					b.WriteString(strings.TrimSpace(c.Text) + "\n\n")
				case "thinking":
					if t := strings.TrimSpace(c.Thinking); t != "" {
						fmt.Fprintf(&b, "<details><summary>Thinking</summary>\n\n%s\n\n</details>\n\n", t)
					}
				case "reasoning":
					if t := strings.TrimSpace(c.Text); t != "" {
						fmt.Fprintf(&b, "<details><summary>Reasoning</summary>\n\n%s\n\n</details>\n\n", t)
					}
				case "tool_use":
					in := strings.TrimSpace(string(c.Input))
					if in == "" || in == "null" {
						fmt.Fprintf(&b, "**Tool** `%s`\n\n", c.Name)
					} else {
						fmt.Fprintf(&b, "**Tool** `%s`\n\n%s\n\n", c.Name, fence(clip(in, 4000)))
					}
				case "tool_result":
					if t := strings.TrimSpace(c.Content); t != "" {
						label := "Result"
						if c.IsError {
							label = "Error"
						}
						fmt.Fprintf(&b, "<details><summary>%s</summary>\n\n%s\n\n</details>\n\n", label, fence(clip(t, 4000)))
					}
				case "image":
					b.WriteString("*[image]*\n\n")
				case "resource":
					fmt.Fprintf(&b, "*[file: %s]*\n\n", c.Name)
				}
			}
		}
		if n := len(otherBranches(it.msgs, it.head)); n > 0 {
			fmt.Fprintf(&b, "*%d other branch(es) of this conversation are not shown; the JSON export has them all.*\n\n", n)
		}
	}
	out := b.String()
	if mask {
		out, _ = newMasker().MaskText(out)
	}
	return out
}

const shareCSS = `:root{color-scheme:light dark;--fg:#1d1d1f;--bg:#fff;--mute:#6e6e73;--line:#e5e5ea;--user:#f2f2f7;--code:#f5f5f7}
@media (prefers-color-scheme:dark){:root{--fg:#f5f5f7;--bg:#1c1c1e;--mute:#98989d;--line:#38383a;--user:#2c2c2e;--code:#2c2c2e}}
body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif}
main{max-width:860px;margin:0 auto;padding:32px 20px 64px}h1{font-size:24px;margin:0 0 8px}h2{font-size:19px;margin:40px 0 8px}
.meta{color:var(--mute);font-size:13px;margin:0 0 24px;padding:0;list-style:none}.meta li{display:inline;margin-right:14px}
.msg{border-top:1px solid var(--line);padding:14px 0}.msg.user{background:var(--user);border-radius:10px;padding:12px 14px;border:0;margin:10px 0}
.who{font-size:12px;color:var(--mute);margin-bottom:4px}.text{white-space:pre-wrap;word-wrap:break-word}
pre{background:var(--code);border-radius:8px;padding:10px;overflow:auto;font:12.5px/1.45 ui-monospace,SFMono-Regular,Menlo,monospace;white-space:pre-wrap;word-wrap:break-word}
details{margin:6px 0}summary{cursor:pointer;color:var(--mute);font-size:13px}.tool{font:12.5px ui-monospace,Menlo,monospace}
img{max-width:100%;border-radius:8px}.branch{border-left:3px solid var(--line);padding-left:12px;margin:16px 0}footer{color:var(--mute);font-size:12px;margin-top:48px}`

func (h *Hub) exportHTML(items []exportItem, mask bool) string {
	m := newMasker()
	t := func(s string) string {
		if mask {
			s, _ = m.MaskText(s)
		}
		return html.EscapeString(s)
	}
	var b strings.Builder
	title := firstNonEmpty(items[0].row.Title, items[0].row.Name, items[0].row.ID)
	b.WriteString("<!DOCTYPE html>\n<html><head><meta charset=\"utf-8\">\n")
	b.WriteString(`<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:">` + "\n")
	b.WriteString(`<meta name="viewport" content="width=device-width,initial-scale=1">` + "\n")
	fmt.Fprintf(&b, "<title>%s</title>\n<style>%s</style></head><body><main>\n", t(title), shareCSS)
	images := 0
	renderMsg := func(msg store.Message) {
		cls := "msg"
		if msg.Role == "user" {
			cls += " user"
		}
		fmt.Fprintf(&b, "<div class=\"%s\"><div class=\"who\">%s · %s</div>\n", cls, t(who(msg)), msg.Created.Format("2006-01-02 15:04"))
		for _, c := range msg.Content {
			switch c.Type {
			case "text":
				fmt.Fprintf(&b, "<div class=\"text\">%s</div>\n", t(strings.TrimSpace(c.Text)))
			case "thinking", "reasoning":
				txt := firstNonEmpty(c.Thinking, c.Text)
				if strings.TrimSpace(txt) != "" {
					fmt.Fprintf(&b, "<details><summary>Thinking</summary><div class=\"text\">%s</div></details>\n", t(txt))
				}
			case "tool_use":
				in := strings.TrimSpace(string(c.Input))
				if in == "null" {
					in = ""
				}
				fmt.Fprintf(&b, "<details><summary class=\"tool\">⚙ %s</summary><pre>%s</pre></details>\n", t(c.Name), t(clip(in, 8000)))
			case "tool_result":
				if s := strings.TrimSpace(c.Content); s != "" {
					label := "Result"
					if c.IsError {
						label = "Error"
					}
					fmt.Fprintf(&b, "<details><summary>%s</summary><pre>%s</pre></details>\n", label, t(clip(s, 8000)))
				}
			case "image":
				if uri := h.imageURI(c.Source, &images); uri != "" {
					fmt.Fprintf(&b, "<img alt=\"image\" src=\"%s\">\n", uri)
				} else {
					b.WriteString("<div class=\"who\">[image]</div>\n")
				}
			case "resource":
				fmt.Fprintf(&b, "<div class=\"who\">[file: %s]</div>\n", t(c.Name))
			}
		}
		b.WriteString("</div>\n")
	}
	for i, it := range items {
		tag := "h1"
		if i > 0 {
			tag = "h2"
		}
		name := firstNonEmpty(it.row.Title, it.row.Name, it.row.ID)
		if it.row.Name != "" && it.row.Name != name {
			name = it.row.Name + ": " + name
		}
		fmt.Fprintf(&b, "<%s>%s</%s>\n<ul class=\"meta\">", tag, t(name), tag)
		for _, l := range headerLines(it) {
			fmt.Fprintf(&b, "<li>%s</li>", t(l))
		}
		b.WriteString("</ul>\n")
		for _, msg := range h.currentBranch(it) {
			renderMsg(msg)
		}
		for n, br := range otherBranches(it.msgs, it.head) {
			fmt.Fprintf(&b, "<details class=\"branch\"><summary>Other branch %d (%d messages)</summary>\n", n+1, len(br))
			for _, msg := range br {
				renderMsg(msg)
			}
			b.WriteString("</details>\n")
		}
	}
	// The lossless bundle rides along, for importing the page back.
	data := h.exportJSON(items, mask)
	b.WriteString("<script type=\"application/json\" id=\"paddock-conversations\">")
	b.WriteString(strings.NewReplacer("<", `<`, ">", `>`, "&", `&`).Replace(string(data)))
	b.WriteString("</script>\n")
	fmt.Fprintf(&b, "<footer>Exported from Paddock · %s", time.Now().UTC().Format("2006-01-02 15:04 UTC"))
	if mask {
		b.WriteString(" · secrets masked")
	}
	b.WriteString("</footer>\n</main></body></html>\n")
	return b.String()
}

// shareImageMax caps the images inlined into one share page.
const shareImageMax = 8 << 20

// imageURI inlines an image as a data: URL (attachments are read from
// agentd's store), within shareImageMax for the page.
func (h *Hub) imageURI(src *store.Source, used *int) string {
	if src == nil {
		return ""
	}
	var mime string
	var data []byte
	switch src.Type {
	case "attachment":
		a, b, err := h.m.Attachment(src.Hash)
		if err != nil {
			return ""
		}
		mime, data = a.Mime, b
	case "base64":
		b, err := base64.StdEncoding.DecodeString(src.Data)
		if err != nil {
			return ""
		}
		mime, data = src.MediaType, b
	default:
		return ""
	}
	if !strings.HasPrefix(mime, "image/") || mime == "image/svg+xml" || *used+len(data) > shareImageMax {
		return ""
	}
	*used += len(data)
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}
