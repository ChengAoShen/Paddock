package team

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"paddock/internal/agentd"
	"paddock/internal/masking"
	"paddock/internal/store"
)

// Smart split suggestions (docs/archive/CONCEPTS-愿景-2026-11.md §5.1 "智能拆分建议"): a cheap model
// (through the gateway) reads the conversation and proposes the lines of
// work tangled in it, each with a recommended agent / model / machine
// from the installed agents, the online machines and the quotas left.
// The answer is strict JSON, validated; a bad answer is retried with the
// error, and heuristics stand in when the model cannot be had. Answers
// are cached per conversation head.

// SuggestRequest asks for split suggestions.
type SuggestRequest struct {
	// Max proposals, 2–5 (default 5).
	Max int `json:"max,omitempty"`
	// Lang of the line names: "zh", "en", … (default: the person's).
	Lang string `json:"lang,omitempty"`
	// Messages limits the reading to these messages (default the whole
	// current branch).
	Messages []string `json:"messages,omitempty"`
	// Refresh asks the model again even when an answer is cached.
	Refresh bool `json:"refresh,omitempty"`
}

// Proposal is one suggested line.
type Proposal struct {
	Name      string   `json:"name"` // 2–6 characters, in the person's language
	Goal      string   `json:"goal"`
	Kind      string   `json:"kind,omitempty"` // ui | backend | research | experiment | tests | docs | ops | bugs | other
	Messages  []string `json:"messages"`
	Files     []string `json:"files"`
	Decisions []string `json:"decisions"`
	Questions []string `json:"questions"`
	Agent     string   `json:"agent,omitempty"`
	Model     string   `json:"model,omitempty"`
	Device    string   `json:"device,omitempty"`
	Why       string   `json:"why,omitempty"` // why that agent / machine
}

// Suggestion is the proposals for a conversation at its head.
type Suggestion struct {
	Session   string     `json:"session"`
	Head      string     `json:"head"`
	Lang      string     `json:"lang"`
	Source    string     `json:"source"` // model | heuristic
	Model     string     `json:"model,omitempty"`
	Attempts  int        `json:"attempts,omitempty"`
	Cached    bool       `json:"cached,omitempty"`
	Error     string     `json:"error,omitempty"` // why the model's answer was not used
	Proposals []Proposal `json:"proposals"`
}

const kvSuggest = "split/suggest/" // + session → {key, suggestion}

// suggestCache keeps answers in memory too (one entry per session).
var suggestCache sync.Map // session → cachedSuggestion

type cachedSuggestion struct {
	Key        string     `json:"key"`
	Suggestion Suggestion `json:"suggestion"`
}

// SuggestSplit proposes how to split a conversation.
func (svc *splitSvc) SuggestSplit(ctx context.Context, id string, r SuggestRequest) (Suggestion, error) {
	src, meta, err := svc.h.source(id)
	if err != nil {
		return Suggestion{}, err
	}
	hist, err := svc.h.db.History(id)
	if err != nil {
		return Suggestion{}, err
	}
	if len(r.Messages) > 0 {
		keep := map[string]bool{}
		for _, m := range r.Messages {
			keep[m] = true
		}
		var sel []store.Message
		for _, m := range hist {
			if keep[m.ID] {
				sel = append(sel, m)
			}
		}
		hist = sel
	}
	if len(hist) == 0 {
		return Suggestion{}, badRequest(errors.New("nothing in the conversation to split"))
	}
	if r.Max <= 0 || r.Max > 5 {
		r.Max = 5
	}
	if r.Max < 2 {
		r.Max = 2
	}
	lang := firstNonEmpty(r.Lang, langOf(hist))
	key := suggestKey(src.Head, lang, r)
	if !r.Refresh {
		if c, ok := svc.cachedSuggestion(id); ok && c.Key == key {
			s := c.Suggestion
			s.Cached = true
			return s, nil
		}
	}
	env := svc.splitEnv(ctx, meta)
	out := Suggestion{Session: id, Head: src.Head, Lang: lang}
	model := svc.h.model("cheap")
	props, attempts, err := svc.askSplit(ctx, model, hist, lang, r.Max, env)
	out.Attempts = attempts
	if err == nil {
		out.Source, out.Model, out.Proposals = "model", model, props
	} else {
		svc.h.log.Info("split suggest: heuristics", "session", id, "err", err)
		out.Source, out.Error, out.Proposals = "heuristic", err.Error(), heuristicSplit(hist, lang, r.Max)
	}
	for i := range out.Proposals {
		env.recommend(&out.Proposals[i], meta)
		if lang == "zh" {
			out.Proposals[i].Why = whyZh(out.Proposals[i].Why)
		}
	}
	if out.Source == "model" {
		// Only what cost something is cached: heuristics are free and a
		// later request may reach the model.
		c := cachedSuggestion{Key: key, Suggestion: out}
		suggestCache.Store(id, c)
		if b, err := json.Marshal(c); err == nil {
			_ = svc.h.db.PutKV(kvSuggest+id, string(b))
		}
	}
	svc.splitEvent(src, "split_suggested", map[string]any{"session": id, "head": out.Head, "source": out.Source, "proposals": out.Proposals})
	return out, nil
}

func suggestKey(head, lang string, r SuggestRequest) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%d|%s", head, lang, r.Max, strings.Join(r.Messages, ","))))
	return hex.EncodeToString(sum[:12])
}

func (svc *splitSvc) cachedSuggestion(id string) (cachedSuggestion, bool) {
	if v, ok := suggestCache.Load(id); ok {
		return v.(cachedSuggestion), true
	}
	v, err := svc.h.db.GetKV(kvSuggest + id)
	if err != nil {
		return cachedSuggestion{}, false
	}
	var c cachedSuggestion
	if json.Unmarshal([]byte(v), &c) != nil {
		return c, false
	}
	suggestCache.Store(id, c)
	return c, true
}

// ---- the model ----

const suggestSystem = `You split a long conversation between a person and an AI coding agent into parallel lines of work (workstreams) that different agents can carry on independently.

Answer with ONE JSON object and nothing else (no prose, no code fences):
{"workstreams":[{"name":"...","goal":"...","kind":"...","messages":["<message id>"],"files":["<path>"],"decisions":["..."],"questions":["..."],"agent":"<agent id>","device":"<machine>","why":"..."}]}

Rules:
- 2 to %d workstreams; each a real, separable line of work found in the conversation (e.g. a UI part, a backend API, a performance investigation, leftover issues). Do not invent work that is not there.
- name: a short role name of 2 to 6 characters in %s (e.g. %s).
- goal: one or two sentences, concrete, in the same language.
- kind: one of ui, backend, research, experiment, tests, docs, ops, bugs, other.
- messages: ids (the [m…] labels) of the messages relevant to that line.
- files: paths relevant to that line, from the conversation.
- decisions: decisions and constraints already made that the line must respect.
- questions: open questions for that line.
- agent: the best suited installed agent id from the list; device: a machine name from the list ("local" is this machine). Prefer agents whose quota is not tight. Experiments that need a GPU or long runs go to a server when there is one.
- why: a few words on that choice.`

// askSplit asks the model, validating its answer and retrying with the
// error, up to three attempts.
func (svc *splitSvc) askSplit(ctx context.Context, model string, hist []store.Message, lang string, maxN int, env splitEnv) ([]Proposal, int, error) {
	if svc.h.opts.Gateway == "" || model == "" {
		return nil, 0, errors.New("no cheap model through the gateway")
	}
	ids := map[string]bool{}
	for _, m := range hist {
		ids[m.ID] = true
	}
	sys := fmt.Sprintf(suggestSystem, maxN, langName(lang), langExamples(lang))
	user := env.describe() + "\n\nThe conversation (each message labelled with its id):\n\n" + labelled(hist, 60000)
	var lastErr error
	prev := ""
	for attempt := 1; attempt <= 3; attempt++ {
		prompt := user
		if lastErr != nil {
			prompt += fmt.Sprintf("\n\nYour previous answer was rejected: %v\nPrevious answer:\n%s\n\nAnswer again with valid JSON that follows every rule.", lastErr, truncate(prev, 4000))
		}
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		text, err := svc.h.complete(cctx, model, sys, prompt, nil)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return nil, attempt, err
			}
			lastErr = err
			if strings.Contains(err.Error(), "gateway 4") || strings.Contains(err.Error(), "not configured") {
				return nil, attempt, err // a client error will not get better
			}
			continue
		}
		props, err := parseProposals(text, ids, maxN)
		if err == nil {
			return props, attempt, nil
		}
		lastErr, prev = err, text
	}
	return nil, 3, fmt.Errorf("the model's answers were not usable: %w", lastErr)
}

// parseProposals reads and validates a model's answer.
func parseProposals(text string, ids map[string]bool, maxN int) ([]Proposal, error) {
	raw := extractJSON(text)
	if raw == "" {
		return nil, errors.New("no JSON object in the answer")
	}
	var ans struct {
		Workstreams []Proposal `json:"workstreams"`
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&ans); err != nil {
		return nil, fmt.Errorf("invalid JSON: %v", err)
	}
	ws := ans.Workstreams
	if len(ws) < 2 {
		return nil, fmt.Errorf("%d workstreams; give 2 to %d", len(ws), maxN)
	}
	if len(ws) > maxN {
		ws = ws[:maxN]
	}
	names := map[string]bool{}
	for i := range ws {
		p := &ws[i]
		p.Name, p.Goal = strings.TrimSpace(p.Name), strings.TrimSpace(p.Goal)
		if n := utf8.RuneCountInString(p.Name); n < 2 || n > 6 {
			return nil, fmt.Errorf("workstream %d: name %q has %d characters; it must have 2 to 6", i+1, p.Name, n)
		}
		if names[p.Name] {
			return nil, fmt.Errorf("workstream %d: name %q is used twice", i+1, p.Name)
		}
		names[p.Name] = true
		if p.Goal == "" {
			return nil, fmt.Errorf("workstream %d (%s): no goal", i+1, p.Name)
		}
		p.Kind = strings.ToLower(strings.TrimSpace(p.Kind))
		if !validKind[p.Kind] {
			p.Kind = workKind(p.Name + " " + p.Goal)
		}
		// Unknown message ids are dropped, not fatal.
		var keep []string
		for _, m := range p.Messages {
			if m = strings.Trim(strings.TrimSpace(m), "[]"); ids[m] {
				keep = addUnique(keep, m)
			}
		}
		p.Messages = keep
		p.Files, p.Decisions, p.Questions = nonNil(dedupe(p.Files)), nonNil(dedupe(p.Decisions)), nonNil(dedupe(p.Questions))
		if p.Messages == nil {
			p.Messages = []string{}
		}
	}
	return ws, nil
}

func nonNil(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}

// extractJSON finds the JSON object in a model's text (code fences and
// prose around it are tolerated).
func extractJSON(text string) string {
	text = strings.TrimSpace(text)
	if i := strings.Index(text, "```"); i >= 0 {
		rest := text[i+3:]
		rest = strings.TrimPrefix(rest, "json")
		if j := strings.Index(rest, "```"); j >= 0 {
			text = strings.TrimSpace(rest[:j])
		}
	}
	start := strings.Index(text, "{")
	if start < 0 {
		return ""
	}
	depth, inStr, esc := 0, false, false
	for i := start; i < len(text); i++ {
		c := text[i]
		switch {
		case esc:
			esc = false
		case inStr && c == '\\':
			esc = true
		case c == '"':
			inStr = !inStr
		case inStr:
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return text[start : i+1]
			}
		}
	}
	return ""
}

// labelled renders the conversation with message ids, newest kept when
// it is too long.
func labelled(hist []store.Message, maxLen int) string {
	parts := make([]string, 0, len(hist))
	for _, m := range hist {
		who := "User"
		if m.Role == "assistant" {
			who = "Assistant"
		} else if m.Role == "system" {
			who = "System"
		}
		t := excerptText(m)
		if t == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("[%s] %s:\n%s", m.ID, who, clipRunes(t, 1500)))
	}
	out := strings.Join(parts, "\n\n")
	for len(out) > maxLen && len(parts) > 1 {
		parts = parts[1:]
		out = "[…earlier messages omitted…]\n\n" + strings.Join(parts, "\n\n")
	}
	// Secrets stay home even though the gateway may mask too.
	if b, kinds, err := masking.New(nil, masking.Options{}).MaskJSON(mustJSON(out)); err == nil && len(kinds) > 0 {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// ---- language and names ----

// langOf guesses the person's language from their messages: "zh" when
// much of it is Han script, else "en".
func langOf(hist []store.Message) string {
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

func langName(lang string) string {
	switch lang {
	case "zh":
		return "Chinese"
	case "en":
		return "English"
	case "ja":
		return "Japanese"
	}
	return "the language with code " + lang
}

func langExamples(lang string) string {
	if lang == "zh" {
		return `"登录页", "后端接口", "性能调研", "遗留问题"`
	}
	return `"UI", "API", "Perf", "Tests", "Bugs"`
}

var validKind = map[string]bool{"ui": true, "backend": true, "research": true, "experiment": true, "tests": true, "docs": true, "ops": true, "bugs": true, "other": true}

// kinds in the order heuristics prefer them, with their words and names.
var kinds = []struct {
	kind  string
	words []string
	exts  []string
	zh    string
	en    string
}{
	{"ui", []string{"ui", "ux", "frontend", "front-end", "page", "button", "css", "style", "layout", "component", "screen", "react", "界面", "页面", "前端", "按钮", "样式", "布局", "组件", "交互"},
		[]string{".tsx", ".jsx", ".css", ".scss", ".vue", ".svelte", ".html"}, "界面", "UI"},
	{"backend", []string{"api", "backend", "back-end", "server", "endpoint", "database", "db", "sql", "handler", "route", "auth", "后端", "接口", "服务端", "数据库", "鉴权"},
		[]string{".go", ".py", ".rs", ".java", ".sql", ".rb", ".php"}, "后端接口", "API"},
	{"tests", []string{"test", "tests", "testing", "flaky", "coverage", "e2e", "测试", "用例", "覆盖率"}, []string{"_test.go", ".test.ts", ".spec.ts", "_test.py"}, "测试", "Tests"},
	{"experiment", []string{"experiment", "benchmark", "train", "training", "gpu", "cuda", "eval", "run on the server", "实验", "训练", "跑分", "评测", "服务器"}, nil, "实验", "Exper"},
	{"research", []string{"research", "investigate", "compare", "survey", "explore", "evaluate", "why", "调研", "研究", "对比", "调查", "评估", "为什么"}, nil, "调研", "Study"},
	{"docs", []string{"doc", "docs", "readme", "documentation", "guide", "文档", "说明", "注释"}, []string{".md", ".mdx", ".rst", ".txt"}, "文档", "Docs"},
	{"ops", []string{"deploy", "ci", "docker", "release", "build", "pipeline", "k8s", "部署", "上线", "发布", "构建", "流水线"}, []string{"Dockerfile", ".yml", ".yaml", ".toml"}, "部署", "Ops"},
	{"bugs", []string{"bug", "fix", "crash", "error", "regression", "leftover", "todo", "issue", "错误", "崩溃", "修复", "遗留", "问题", "报错"}, nil, "遗留问题", "Bugs"},
}

func workKind(text string) string {
	t := strings.ToLower(text)
	best, n := "other", 0
	for _, k := range kinds {
		c := 0
		for _, w := range k.words {
			if containsWord(t, w) {
				c++
			}
		}
		if c > n {
			best, n = k.kind, c
		}
	}
	return best
}

// containsWord matches ASCII words on word boundaries, CJK as substrings.
func containsWord(t, w string) bool {
	if w == "" {
		return false
	}
	if w[0] >= 0x80 {
		return strings.Contains(t, w)
	}
	for i := 0; ; {
		j := strings.Index(t[i:], w)
		if j < 0 {
			return false
		}
		a, b := i+j, i+j+len(w)
		if (a == 0 || !isWordByte(t[a-1])) && (b == len(t) || !isWordByte(t[b])) {
			return true
		}
		i = a + 1
	}
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func kindName(kind, lang string) string {
	for _, k := range kinds {
		if k.kind == kind {
			if lang == "zh" {
				return k.zh
			}
			return k.en
		}
	}
	if lang == "zh" {
		return "其他"
	}
	return "Other"
}

func fileKind(p string) string {
	base := path.Base(p)
	for _, k := range []string{"tests", "docs", "ui", "ops", "backend"} {
		for _, kk := range kinds {
			if kk.kind != k {
				continue
			}
			for _, e := range kk.exts {
				if strings.HasSuffix(base, e) || base == e {
					return k
				}
			}
		}
	}
	return ""
}

// lineName names a line without a name: from its goal's kind, else
// "线N" / "Line N".
func lineName(lang, goal string, i int) string {
	if k := workKind(goal); k != "other" {
		return kindName(k, lang)
	}
	if lang == "zh" {
		return fmt.Sprintf("线%d", i+1)
	}
	return fmt.Sprintf("Line%d", i+1)
}

// heuristicSplit groups the conversation by kind of work when no model
// can: each message and file goes to the kind its words say.
func heuristicSplit(hist []store.Message, lang string, maxN int) []Proposal {
	type group struct {
		p     Proposal
		score int
		first int
		msgs  []store.Message
	}
	groups := map[string]*group{}
	get := func(kind string, at int) *group {
		g := groups[kind]
		if g == nil {
			g = &group{p: Proposal{Name: kindName(kind, lang), Kind: kind, Messages: []string{}, Files: []string{}}, first: at}
			groups[kind] = g
		}
		return g
	}
	lastKind := ""
	for i, m := range hist {
		text := m.Text()
		k := workKind(text)
		if k == "other" && m.Role == "assistant" && lastKind != "" {
			k = lastKind // an answer belongs with its question
		}
		var files []string
		for _, b := range m.Content {
			files = append(files, b.Paths...)
		}
		for _, f := range files {
			if fk := fileKind(f); fk != "" {
				g := get(fk, i)
				g.p.Files = addUnique(g.p.Files, f)
				g.score++
				if k == "other" {
					k = fk
				}
			}
		}
		if k == "other" {
			continue
		}
		g := get(k, i)
		g.p.Messages = addUnique(g.p.Messages, m.ID)
		g.msgs = append(g.msgs, m)
		g.score += 2
		if m.Role == "user" {
			lastKind = k
			if g.p.Goal == "" {
				g.p.Goal = firstLine(text, 200)
			}
		}
	}
	var list []*group
	for _, g := range groups {
		list = append(list, g)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].first < list[j].first
	})
	if len(list) > maxN {
		list = list[:maxN]
	}
	var out []Proposal
	for _, g := range list {
		g.p.Decisions = nonNil(decisionsIn(g.msgs))
		g.p.Questions = nonNil(questionsIn(g.msgs))
		if g.p.Goal == "" {
			if len(g.p.Files) > 0 {
				g.p.Goal = "Work on " + strings.Join(limit(g.p.Files, 5), ", ")
			} else {
				g.p.Goal = g.p.Name
			}
		}
		out = append(out, g.p)
	}
	// At least two lines: the open questions (or a review of the rest)
	// make the second.
	if len(out) < 2 {
		qs := questionsIn(hist)
		p := Proposal{Kind: "bugs", Name: kindName("bugs", lang), Messages: []string{}, Files: []string{}, Decisions: []string{}, Questions: nonNil(qs)}
		if len(out) == 1 && out[0].Kind == "bugs" {
			p.Kind, p.Name = "tests", kindName("tests", lang)
		}
		if len(qs) > 0 {
			p.Goal = "Resolve the open questions: " + strings.Join(limit(qs, 3), " ")
		} else if lang == "zh" {
			p.Goal = "检查并测试其余工作，补上遗漏的部分"
		} else {
			p.Goal = "Review and test the rest of the work; fill in what is missing"
		}
		if len(out) == 0 {
			var last store.Message
			for _, m := range hist {
				if m.Role == "user" {
					last = m
				}
			}
			main := Proposal{Kind: "other", Name: kindName("other", lang), Goal: firstNonEmpty(firstLine(last.Text(), 200), p.Goal),
				Messages: []string{}, Files: []string{}, Decisions: nonNil(decisionsIn(hist)), Questions: []string{}}
			if last.ID != "" {
				main.Messages = []string{last.ID}
			}
			if lang == "zh" {
				main.Name = "主线"
			} else {
				main.Name = "Main"
			}
			out = append(out, main)
		}
		out = append(out, p)
	}
	return out
}

// ---- recommendations ----

// splitEnv is what a recommendation picks from.
type splitEnv struct {
	agents   []agentd.Agent
	machines []envMachine
	tight    map[string]bool // provider kind → its quota is nearly used up
}

type envMachine struct {
	Name   string
	Kind   string
	Online bool
	GPU    bool
	Load   float64
	CPUs   int
	Agents map[string]bool // installed agents (nil: unknown, assume the Hub's)
}

// splitEnv collects the installed agents, the machines (the nodes API,
// when the nodes layer is installed) and the quotas (the gateway's
// status).
func (svc *splitSvc) splitEnv(ctx context.Context, meta agentd.Meta) splitEnv {
	env := splitEnv{tight: map[string]bool{}}
	for _, a := range svc.h.m.Agents() {
		if a.Installed {
			env.agents = append(env.agents, a)
		}
	}
	env.machines = append(env.machines, envMachine{Name: "local", Kind: "hub", Online: true})
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, "GET", "http://127.0.0.1/v1/nodes", nil)
	req.RemoteAddr = "127.0.0.1:1"
	svc.h.m.Handler().ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		var nodes []struct {
			Name   string `json:"name"`
			Kind   string `json:"kind"`
			Status string `json:"status"`
			Host   string `json:"host"`
			Info   *struct {
				Hostname string  `json:"hostname"`
				CPUs     int     `json:"cpus"`
				Load     float64 `json:"load"`
				Agents   []struct {
					ID        string `json:"id"`
					Installed bool   `json:"installed"`
				} `json:"agents"`
			} `json:"info"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &nodes) == nil {
			for _, n := range nodes {
				if n.Kind == "hub" {
					continue
				}
				m := envMachine{Name: n.Name, Kind: n.Kind, Online: n.Status == "online"}
				id := strings.ToLower(n.Name + " " + n.Host)
				if n.Info != nil {
					m.Load, m.CPUs = n.Info.Load, n.Info.CPUs
					id += " " + strings.ToLower(n.Info.Hostname)
					m.Agents = map[string]bool{}
					for _, a := range n.Info.Agents {
						if a.Installed {
							m.Agents[a.ID] = true
						}
					}
				}
				m.GPU = strings.Contains(id, "gpu") || strings.Contains(id, "cuda") || strings.Contains(id, "a100") || strings.Contains(id, "h100")
				env.machines = append(env.machines, m)
			}
		}
	}
	if svc.h.opts.Gateway != "" {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		greq, _ := http.NewRequestWithContext(cctx, "GET", strings.TrimRight(svc.h.opts.Gateway, "/")+"/paddock/status", nil)
		if res, err := svc.h.opts.HTTP.Do(greq); err == nil {
			var st struct {
				Providers []struct {
					Kind     string `json:"kind"`
					Accounts []struct {
						RestUntil time.Time `json:"rest_until"`
						Windows   map[string]struct {
							UsedPercent float64 `json:"used_percent"`
						} `json:"windows"`
					} `json:"accounts"`
				} `json:"providers"`
			}
			if res.StatusCode == http.StatusOK && json.NewDecoder(res.Body).Decode(&st) == nil {
				for _, p := range st.Providers {
					if len(p.Accounts) == 0 {
						continue
					}
					tight := true
					for _, a := range p.Accounts {
						worst := 0.0
						for _, w := range a.Windows {
							worst = max(worst, w.UsedPercent)
						}
						if a.RestUntil.Before(time.Now()) && worst < 90 {
							tight = false
						}
					}
					if tight {
						env.tight[strings.ToLower(p.Kind)] = true
					}
				}
			}
			res.Body.Close()
		}
	}
	return env
}

// vendors are the provider kinds an agent's models come from.
var vendors = map[string][]string{
	"claude": {"claude", "anthropic"}, "codex": {"codex", "openai", "chatgpt"}, "antigravity": {"gemini", "google", "antigravity"},
	"gemini": {"gemini", "google"}, "copilot": {"copilot"}, "qwen": {"qwen"}, "kimi": {"kimi", "moonshot"},
}

func (e splitEnv) quotaTight(agent string) bool {
	for _, v := range vendors[agent] {
		if e.tight[v] {
			return true
		}
	}
	return false
}

func (e splitEnv) installed(agent string) (agentd.Agent, bool) {
	for _, a := range e.agents {
		if a.ID == agent {
			return a, true
		}
	}
	return agentd.Agent{}, false
}

func (e splitEnv) machine(name string) (envMachine, bool) {
	name = normDevice(name)
	for _, m := range e.machines {
		if m.Name == name {
			return m, true
		}
	}
	return envMachine{}, false
}

// preferred agents per kind of work (docs/archive/CONCEPTS-愿景-2026-11.md §5.1: UI → Antigravity,
// backend → Codex, research → Claude, experiments → a GPU server).
var preferred = map[string][]string{
	"ui":         {"antigravity", "gemini", "claude", "codex"},
	"backend":    {"codex", "claude", "opencode"},
	"research":   {"claude", "gemini", "antigravity", "codex"},
	"experiment": {"codex", "claude"},
	"tests":      {"codex", "claude"},
	"docs":       {"claude", "gemini", "codex"},
	"ops":        {"codex", "claude"},
	"bugs":       {"claude", "codex"},
}

func (e splitEnv) describe() string {
	var b strings.Builder
	b.WriteString("Installed agents:")
	if len(e.agents) == 0 {
		b.WriteString(" (none known)")
	}
	for _, a := range e.agents {
		fmt.Fprintf(&b, "\n- %s (%s)", a.ID, a.Name)
		if e.quotaTight(a.ID) {
			b.WriteString(" — quota nearly used up")
		}
	}
	b.WriteString("\nMachines:")
	for _, m := range e.machines {
		fmt.Fprintf(&b, "\n- %s", m.Name)
		switch {
		case m.Kind == "hub":
			b.WriteString(" (this machine)")
		case !m.Online:
			b.WriteString(" (offline)")
		default:
			if m.GPU {
				b.WriteString(" (GPU server)")
			}
			if m.CPUs > 0 {
				fmt.Fprintf(&b, " (%d CPUs, load %.1f)", m.CPUs, m.Load)
			}
		}
	}
	return b.String()
}

// recommend fills in (or corrects) a proposal's agent, model and device.
func (e splitEnv) recommend(p *Proposal, meta agentd.Meta) {
	if p.Kind == "" {
		p.Kind = workKind(p.Name + " " + p.Goal)
	}
	here := normDevice(firstNonEmpty(meta.Node, "local"))
	// The device: kept when online; experiments go to a GPU server, else
	// the least loaded online node; the rest stay on the session's machine.
	if m, ok := e.machine(p.Device); !ok || !m.Online || p.Device == "" {
		p.Device = here
		if p.Kind == "experiment" {
			var best *envMachine
			for i := range e.machines {
				m := &e.machines[i]
				if !m.Online || m.Kind == "hub" {
					continue
				}
				if best == nil || m.GPU && !best.GPU || m.GPU == best.GPU && m.Load < best.Load {
					best = m
				}
			}
			if best != nil {
				p.Device = best.Name
			}
		}
	}
	p.Device = normDevice(p.Device)
	dev, _ := e.machine(p.Device)
	runs := func(agent string) bool {
		if dev.Kind != "hub" && dev.Agents != nil {
			return dev.Agents[agent]
		}
		_, ok := e.installed(agent)
		return ok
	}
	ok := p.Agent != "" && runs(p.Agent) && !e.quotaTight(p.Agent)
	if !ok {
		chosen, why := "", ""
		cands := append(append([]string(nil), preferred[p.Kind]...), meta.Agent)
		for _, a := range e.agents {
			cands = append(cands, a.ID)
		}
		for pass := 0; pass < 2 && chosen == ""; pass++ {
			for _, a := range cands {
				if a == "" || !runs(a) || pass == 0 && e.quotaTight(a) {
					continue
				}
				chosen = a
				if pass == 1 {
					why = "quota is tight everywhere"
				}
				break
			}
		}
		if chosen == "" {
			chosen = firstNonEmpty(meta.Agent, p.Agent)
		}
		if p.Agent != "" && p.Agent != chosen {
			why = strings.TrimSpace(fmt.Sprintf("%s not usable here; %s", p.Agent, why))
		}
		p.Agent = chosen
		if why == "" {
			why = fmt.Sprintf("%s work suits %s", p.Kind, chosen)
		}
		p.Why = why
	}
	if p.Model == "" {
		if a, ok := e.installed(p.Agent); ok && a.Defaults != nil {
			p.Model = a.Defaults.Model
		} else if p.Agent == meta.Agent {
			p.Model = meta.Model
		}
	}
	if p.Device != here && !strings.Contains(p.Why, p.Device) {
		p.Why = strings.TrimSpace(p.Why + "; runs on " + p.Device)
	}
}

// Spec turns a proposal into a line to split off.
func (p Proposal) Spec() LineSpec {
	return LineSpec{Name: p.Name, Goal: p.Goal, Messages: p.Messages, Files: p.Files, Decisions: p.Decisions, Questions: p.Questions,
		Agent: p.Agent, Model: p.Model, Device: p.Device}
}

// kindZh names a proposal's kind in Chinese.
var kindZh = map[string]string{"ui": "界面", "backend": "后端", "research": "调研", "experiment": "实验",
	"tests": "测试", "docs": "文档", "ops": "运维", "bugs": "修 bug"}

// whyZh puts recommend's reasons into Chinese: the phrases it writes,
// joined by "; ". A reason from the model is already in the person's
// language and passes through.
func whyZh(why string) string {
	var out []string
	for _, part := range strings.Split(why, "; ") {
		var a, b string
		switch {
		case part == "quota is tight everywhere":
			part = "各处额度都紧张"
		case strings.HasSuffix(part, " not usable here"):
			part = strings.TrimSuffix(part, " not usable here") + " 在这里用不了"
		case strings.HasPrefix(part, "runs on "):
			part = "在 " + strings.TrimPrefix(part, "runs on ") + " 上运行"
		default:
			if n, _ := fmt.Sscanf(part, "%s work suits %s", &a, &b); n == 2 {
				k := kindZh[a]
				if k == "" {
					k = a
				}
				part = k + "类工作适合 " + b
			}
		}
		out = append(out, part)
	}
	return strings.Join(out, "；")
}
