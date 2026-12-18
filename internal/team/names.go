package team

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"paddock/internal/store"
)

// Agent names (CONCEPTS-愿景-2026-11 (git history) §3): every agent, sub-agents included, has a
// name a person recognizes, like 后端, 测试 or 代码审查 — never a vendor
// or an id. Where a name comes from, in order: the person (NameUser), the
// delegating agent (delegate's name, NameDelegate), generated once from
// the task description with a cheap model (NameAuto, async and best
// effort), and until then "工作 Agent N" (NameFallback). Internal
// sub-agents are named from their type or description (NameSubagent).
// Names are unique within a tree (a team, else the session's family);
// a taken one gets "·2", "·3", ... Once set a name stays; only the person
// renames (PATCH /v1/sessions/{id}), except that a fallback name is
// replaced by the generated one when it arrives.

// workerName is a new teammate's name and where it came from.
type workerName struct {
	Name, Source string
	// By is who delegated the task (a session id, or "you").
	By string
}

// nameSep joins a taken name and its number: 后端·2.
const nameSep = "·"

// NormName tidies a name: trimmed, inner whitespace collapsed, wrapping
// quotes and trailing punctuation dropped.
func NormName(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, "\"'`“”‘’「」《》[]()（）")
	s = strings.TrimRight(s, ".。,，:：;；!！?？")
	return strings.TrimSpace(s)
}

// takenNames are the names in use in a tree, by lower case; except is a
// session left out (the one being renamed).
func (h *Hub) takenNames(x store.Session, except string) map[string]bool {
	taken := map[string]bool{strings.ToLower(store.ToHuman): true, "*": true}
	for _, y := range h.treeOf(x) {
		if y.ID != except && y.Name != "" {
			taken[strings.ToLower(y.Name)] = true
		}
	}
	return taken
}

// treeOf is the sessions a name must be unique among: the team's, or for
// a session in no team its family (from its root down).
func (h *Hub) treeOf(x store.Session) []store.Session {
	if x.Team != "" {
		all, _ := h.db.TeamSessions(x.Team)
		return all
	}
	root := x
	for i := 0; i < 64 && root.Parent != "" && root.Parent != root.ID; i++ {
		p, err := h.db.Session(root.Parent)
		if err != nil {
			break
		}
		root = p
	}
	if root.ID == "" {
		return nil
	}
	out := []store.Session{root}
	seen := map[string]bool{root.ID: true}
	for i := 0; i < len(out) && len(out) < 10000; i++ {
		kids, _ := h.db.Children(out[i].ID)
		for _, k := range kids {
			if !seen[k.ID] {
				seen[k.ID] = true
				out = append(out, k)
			}
		}
	}
	return out
}

// uniqueIn returns want, or want·2, want·3, ... whichever is free.
func uniqueIn(taken map[string]bool, want string) string {
	want = NormName(want)
	if want == "" {
		want = "Agent"
	}
	if !taken[strings.ToLower(want)] {
		return want
	}
	for i := 2; ; i++ {
		n := want + nameSep + fmt.Sprint(i)
		if !taken[strings.ToLower(n)] {
			return n
		}
	}
}

// UniqueName is want made unique within a team.
func (h *Hub) UniqueName(team, want string) string {
	return uniqueIn(h.takenNames(store.Session{Team: team}, ""), want)
}

// fallbackName is the first free "工作 Agent N" in Chinese ("Worker N"
// otherwise): lang is the app's or the person's (sessionLang).
func fallbackName(taken map[string]bool, lang string) string {
	f := "Worker %d"
	if lang == "zh" {
		f = "工作 Agent %d"
	}
	for i := 1; ; i++ {
		n := fmt.Sprintf(f, i)
		if !taken[strings.ToLower(n)] {
			return n
		}
	}
}

// vendorWords are names of vendors, products and models: never a role
// name.
var vendorWords = []string{"claude", "codex", "anthropic", "openai", "chatgpt", "gpt", "gemini", "google", "antigravity",
	"opencode", "qwen", "deepseek", "kimi", "moonshot", "glm", "zhipu", "mistral", "llama", "grok", "copilot", "cursor",
	"haiku", "sonnet", "opus", "o3", "o4"}

var idLike = regexp.MustCompile(`^[0-9a-f]{6,}$|^[a-z0-9-]+_[0-9a-f]{6,}$|^(toolu|call|sess)_`)

// roleName checks a name an agent (or the model) proposed: a short role
// name, not a vendor, model, agent id or session id. It returns the tidied
// name.
func (h *Hub) roleName(s string) (string, bool) {
	s = NormName(s)
	n := utf8.RuneCountInString(s)
	if n == 0 || n > 24 || strings.ContainsAny(s, "\n\t") {
		return "", false
	}
	low := strings.ToLower(s)
	if low == store.ToHuman || low == "*" || idLike.MatchString(low) {
		return "", false
	}
	for _, a := range h.m.Agents() {
		if strings.EqualFold(s, a.ID) || strings.EqualFold(s, a.Name) {
			return "", false
		}
	}
	words := strings.FieldsFunc(low, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for _, w := range words {
		for _, v := range vendorWords {
			if !strings.HasPrefix(w, v) {
				continue
			}
			// "gpt", "gpt助手", "claudebot"; not "golang" for "go".
			if rest := w[len(v):]; rest == "" || len(v) > 3 || !isASCIILetter(rest[0]) {
				return "", false
			}
		}
	}
	for _, v := range vendorWords {
		if len(v) > 3 && strings.Contains(low, v) {
			return "", false
		}
	}
	return s, true
}

// genericRoles say nothing about the work: not used as names.
var genericRoles = map[string]bool{"worker": true, "agent": true, "subagent": true, "sub-agent": true, "helper": true,
	"assistant": true, "general-purpose": true, "general": true, "default": true, "task": true}

// delegateName picks a delegated teammate's name: the person's (from the
// API), the delegating agent's name (or role) when it is a real role
// name, else a fallback to be replaced by a generated one (auto is set).
func (h *Hub) delegateName(me store.Session, r DelegateRequest) (nm workerName, auto bool) {
	nm.By = me.ID
	if r.byUser {
		nm.By = store.ToHuman
	}
	taken := h.takenNames(me, "")
	if r.byUser && NormName(r.Name) != "" {
		nm.Name, nm.Source = uniqueIn(taken, r.Name), store.NameUser
		return nm, false
	}
	for _, c := range []string{r.Name, r.Role} {
		if genericRoles[strings.ToLower(NormName(c))] {
			continue
		}
		if s, ok := h.roleName(c); ok {
			nm.Name, nm.Source = uniqueIn(taken, s), store.NameDelegate
			return nm, false
		}
	}
	nm.Name, nm.Source = fallbackName(taken, h.personLang(me.ID, r.Task)), store.NameFallback
	return nm, true
}

// nameTimeout bounds one name generation.
var nameTimeout = 45 * time.Second

// generateName asks a cheap model for a role name for a task (replaced in
// tests).
var generateName = func(ctx context.Context, h *Hub, task string) (string, error) {
	if h.opts.Gateway == "" {
		return "", errors.New("no gateway")
	}
	model := h.Model("cheap")
	if model == "" {
		return "", errors.New("no model")
	}
	sys := "You name AI coding agents by the role they play in a team. Reply with only the name: 2 to 6 Chinese characters " +
		"when the task is in Chinese (e.g. 后端, 前端, 测试, 代码审查, 数据库迁移), otherwise one or two words (e.g. Backend, Tests, Review). " +
		"Never a vendor, product or model name (no Claude, Codex, GPT, ...), never an id, no quotes, no punctuation."
	return h.Complete(ctx, model, sys, "Task:\n\n"+Truncate(task, 4000), nil)
}

// autoName generates a name for session id from its task in the
// background; it replaces the name only while that is still a fallback.
func (h *Hub) autoName(id, task string) {
	if strings.TrimSpace(task) == "" {
		return
	}
	h.bg.Add(1)
	go func() {
		defer h.bg.Done()
		ctx, cancel := context.WithTimeout(h.ctx, nameTimeout)
		defer cancel()
		out, err := generateName(ctx, h, task)
		if err != nil {
			h.log.Debug("agent name not generated", "session", id, "err", err)
			return
		}
		if i := strings.IndexAny(out, "\r\n"); i >= 0 {
			out = out[:i]
		}
		name, ok := h.roleName(out)
		if !ok || genericRoles[strings.ToLower(name)] {
			h.log.Debug("generated agent name rejected", "session", id, "name", out)
			return
		}
		h.setName(id, name, store.NameAuto, func(x store.Session) bool { return x.NameSource == store.NameFallback })
	}()
}

// setName renames a session (unique in its tree) when ok allows it, and
// announces it on the team's events (kind "renamed").
func (h *Hub) setName(id, want, source string, ok func(store.Session) bool) (store.Session, error) {
	// After the events queued so far: the session's creation event carries
	// the title made with the old name. (Never called by the importer.)
	h.Flush()
	x, err := h.db.Session(id)
	if err != nil {
		return x, err
	}
	if ok != nil && !ok(x) {
		return x, nil
	}
	h.nameMu.Lock()
	defer h.nameMu.Unlock()
	name := uniqueIn(h.takenNames(x, id), want)
	prev := x.Name
	allowed := true
	// agentd has the title too, and the store copies it from the
	// session's events: agentd's changes first.
	if t, changed := renamedTitle(x.Title, prev, name); changed && (ok == nil || ok(x)) {
		if _, err := h.m.SetTitle(context.Background(), id, t); err != nil {
			h.log.Debug("title not changed in agentd", "session", id, "err", err)
		}
	}
	x, err = h.db.UpdateSession(id, func(y *store.Session) {
		if ok != nil && !ok(*y) {
			allowed = false
			return
		}
		y.Name, y.NameSource = name, source
		if t, changed := renamedTitle(y.Title, prev, name); changed {
			y.Title = t
		}
	})
	if err != nil || !allowed {
		return x, err
	}
	if prev != name {
		h.TeamEvent(x.Team, "renamed", map[string]string{"session": id, "name": name, "previous": prev, "name_source": source})
	}
	return x, nil
}

// renamedTitle follows a rename in a title that starts with the old name:
// a delegated agent's title is "<name>: <task>", and its first name is
// often a fallback ("工作 Agent 1: 修复登录") replaced by the generated
// one later.
func renamedTitle(title, prev, name string) (string, bool) {
	rest, ok := strings.CutPrefix(title, prev+": ")
	if prev == "" || prev == name || !ok {
		return title, false
	}
	return name + ": " + rest, true
}

// Rename is the person renaming an agent (PATCH /v1/sessions/{id}).
func (h *Hub) Rename(id, name string) (store.Session, error) {
	name = NormName(name)
	if name == "" {
		return store.Session{}, BadRequest(errors.New("give a name"))
	}
	if utf8.RuneCountInString(name) > 40 {
		return store.Session{}, BadRequest(errors.New("the name is too long (at most 40 characters)"))
	}
	if strings.EqualFold(name, store.ToHuman) || name == "*" {
		return store.Session{}, BadRequest(fmt.Errorf("%q is reserved", name))
	}
	if _, err := h.db.Session(id); errors.Is(err, store.ErrNotFound) {
		x := h.EnsureRow(id)
		if x.Agent == "" {
			return store.Session{}, NotFound(fmt.Errorf("no session %s", id))
		}
	}
	return h.setName(id, name, store.NameUser, nil)
}

// subagentName names an internal sub-agent (Claude Code's Task / Agent
// tool, Codex sub-tasks) from its type, or else its description; "" when
// neither says anything yet.
func subagentName(info subagentInfo) string {
	if t := NormName(info.Type); t != "" && !genericRoles[strings.ToLower(t)] {
		return t
	}
	d := NormName(info.Description)
	if d == "" || info.Placeholder {
		return ""
	}
	if utf8.RuneCountInString(d) > 24 {
		d = string([]rune(d)[:24]) + "…"
	}
	return d
}

// subagentNaming is the name to give sub-agent id of row now: its own
// (want, made unique) when it has none yet or a fallback; a fallback when
// it has none and want is empty; else "" (keep the name it has).
func (h *Hub) subagentNaming(row store.Session, id string, prev store.Session, want string) (string, string) {
	if prev.Name != "" && prev.NameSource != store.NameFallback && prev.NameSource != "" {
		return "", ""
	}
	if prev.Name != "" && prev.NameSource == "" {
		return "", "" // named before sources were kept
	}
	h.nameMu.Lock()
	defer h.nameMu.Unlock()
	taken := h.takenNames(store.Session{ID: id, Team: row.Team, Parent: row.ID}, id)
	switch {
	case want != "":
		return uniqueIn(taken, want), store.NameSubagent
	case prev.Name == "":
		return fallbackName(taken, h.sessionLang(row.ID)), store.NameFallback
	}
	return "", ""
}

func isASCIILetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// defaultLeadName is a team lead's name when the person gives none, in
// the app's language: 负责人 in Chinese (主控 before 0.0.23), lead
// otherwise. The Hub keeps it as
// it is shown; the pages do not translate names.
func defaultLeadName(lang string) string {
	if lang == "zh" {
		return "负责人"
	}
	return "lead"
}

// systemLeadName is a lead name the Hub gave (defaultLeadName), in any
// language.
func systemLeadName(name string) bool {
	return strings.EqualFold(name, "lead") || name == "负责人" || name == "主控"
}

// sessionLang is the language the person writes to session id in ("zh",
// "en"), where no app request says it.
func (h *Hub) sessionLang(id string) string {
	hist, _ := h.db.Messages(id)
	return LangOf(hist)
}

// personLang is the language the person writes to session id in; when
// they wrote it nothing yet (an agent's own session), text's.
func (h *Hub) personLang(id, text string) string {
	hist, _ := h.db.Messages(id)
	var b strings.Builder
	for _, m := range hist {
		if m.Role == "user" {
			b.WriteString(m.Text())
		}
	}
	if strings.IndexFunc(b.String(), unicode.IsLetter) < 0 {
		b.Reset()
		b.WriteString(text)
	}
	return textLang(b.String())
}

// textLang is "zh" when much of text is Han script, else "en".
func textLang(text string) string {
	han, letters := 0, 0
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			han++
			letters++
		case unicode.IsLetter(r):
			letters++
		}
	}
	if letters > 0 && han*5 >= letters {
		return "zh"
	}
	return "en"
}

// LangOf guesses the person's language from their messages: "zh" when
// much of it is Han script, else "en".
func LangOf(hist []store.Message) string {
	han, letters := 0, 0
	for _, m := range hist {
		if m.Role != "user" {
			continue
		}
		for _, r := range m.Text() {
			switch {
			case unicode.Is(unicode.Han, r):
				han++
				letters++
			case unicode.IsLetter(r):
				letters++
			}
		}
	}
	if letters > 0 && han*5 >= letters {
		return "zh"
	}
	return "en"
}
