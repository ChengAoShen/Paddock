package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"paddock/internal/agentd"
	"paddock/internal/masking"
	"paddock/internal/store"
)

// ---- context packs ----

// specs turns a request into line specs.
func (r SplitRequest) specs() []LineSpec {
	lines := append([]LineSpec(nil), r.Lines...)
	if len(r.Messages) > 0 || len(r.Ranges) > 0 || len(r.Files) > 0 || (r.Goal != "" && len(r.Items) == 0) {
		lines = append(lines, LineSpec{Name: r.Name, Goal: r.Goal, Messages: r.Messages, Ranges: r.Ranges, Files: r.Files, Items: r.Items})
	} else {
		for _, it := range r.Items {
			lines = append(lines, LineSpec{Goal: it, Items: []string{it}})
		}
	}
	for i := range lines {
		if lines[i].Agent == "" && i < len(r.Agents) {
			lines[i].Agent, lines[i].Model, lines[i].Device, lines[i].Mode = r.Agents[i].Agent, r.Agents[i].Model, r.Agents[i].Device, r.Agents[i].Mode
			if lines[i].Name == "" {
				lines[i].Name = r.Agents[i].Name
			}
		}
		if lines[i].Agent == "" {
			lines[i].Agent, lines[i].Model = r.Agent, firstNonEmpty(lines[i].Model, r.Model)
		}
	}
	return lines
}

// Preview builds the context packs a split would start.
func (svc *splitSvc) Preview(ctx context.Context, id string, r SplitRequest) (Preview, error) {
	src, meta, err := svc.h.source(id)
	if err != nil {
		return Preview{}, err
	}
	if r.From != "" {
		if _, err := svc.msgIn(id, r.From); err != nil {
			return Preview{}, badRequest(err)
		}
	}
	packs := r.Packs
	if len(packs) == 0 {
		specs := r.specs()
		if len(specs) == 0 {
			return Preview{}, badRequest(errors.New("select what to split off: lines, packs, messages, ranges, items or files"))
		}
		if packs, err = svc.buildPacks(ctx, src, meta, specs, r.From); err != nil {
			return Preview{}, err
		}
	}
	for i := range packs {
		packs[i] = maskPack(packs[i])
	}
	return Preview{Session: id, From: r.From, Packs: packs}, nil
}

func (svc *splitSvc) msgIn(session, id string) (store.Message, error) {
	m, err := svc.h.db.Message(id)
	if err != nil {
		return m, fmt.Errorf("no message %s", id)
	}
	if m.Session != session {
		return m, fmt.Errorf("message %s is not in session %s", id, session)
	}
	return m, nil
}

const (
	excerptMax = 4000  // runes per excerpt
	packMax    = 40000 // runes of excerpts per pack
	diffMax    = 20000 // bytes of diff per pack
)

func (svc *splitSvc) buildPacks(ctx context.Context, src store.Session, meta agentd.Meta, specs []LineSpec, from string) ([]ContextPack, error) {
	hist, _ := svc.h.db.History(src.ID)
	lang := langOf(hist)
	// The session's changes, once for every pack (files from the current
	// state only: a split from history starts from that checkpoint).
	var diff map[string]string
	diffFor := func() map[string]string {
		if diff == nil {
			diff = map[string]string{}
			if from == "" && svc.h.inRepo(src.ID, meta) {
				if cps, err := svc.h.m.Checkpoints(src.ID); err == nil && len(cps) > 0 {
					if d, err := svc.h.m.Diff(src.ID, cps[0].N); err == nil {
						diff = splitDiff(d)
					}
				}
			}
		}
		return diff
	}
	var packs []ContextPack
	for i, s := range specs {
		p := ContextPack{Name: strings.TrimSpace(s.Name), Goal: strings.TrimSpace(s.Goal), Items: s.Items, Agent: s.Agent, Model: s.Model,
			Device: s.Device, Mode: s.Mode, Prompt: s.Prompt}
		files := append([]string(nil), s.Files...)
		var picked []store.Message
		total := 0
		add := func(e Excerpt) {
			if t := strings.TrimSpace(e.Text); t != "" && total < packMax {
				e.Text = clipRunes(t, min(excerptMax, packMax-total))
				total += utf8.RuneCountInString(e.Text)
				p.Excerpts = append(p.Excerpts, e)
			}
		}
		for _, mid := range s.Messages {
			m, err := svc.msgIn(src.ID, mid)
			if err != nil {
				return nil, badRequest(err)
			}
			picked = append(picked, m)
			add(Excerpt{Message: m.ID, Role: m.Role, Text: excerptText(m)})
			for _, b := range m.Content {
				for _, path := range b.Paths {
					files = addUnique(files, path)
				}
			}
		}
		for _, rg := range s.Ranges {
			m, err := svc.msgIn(src.ID, rg.Message)
			if err != nil {
				return nil, badRequest(err)
			}
			rs := []rune(m.Text())
			a, b := max(0, rg.Start), min(len(rs), rg.End)
			if rg.End <= 0 {
				b = len(rs)
			}
			if a >= b {
				return nil, badRequest(fmt.Errorf("empty range %d..%d in message %s", rg.Start, rg.End, rg.Message))
			}
			add(Excerpt{Message: m.ID, Role: m.Role, Text: string(rs[a:b])})
			picked = append(picked, store.Message{Role: m.Role, Content: []store.Block{{Type: "text", Text: string(rs[a:b])}}})
		}
		p.Decisions = dedupe(append(append([]string(nil), s.Decisions...), func() []string {
			if len(s.Decisions) > 0 {
				return nil
			}
			return decisionsIn(picked)
		}()...))
		p.Questions = dedupe(append(append([]string(nil), s.Questions...), func() []string {
			if len(s.Questions) > 0 {
				return nil
			}
			return questionsIn(picked)
		}()...))
		p.Files = dedupe(files)
		if len(p.Files) > 0 {
			d := diffFor()
			var parts []string
			n := 0
			for _, f := range p.Files {
				if chunk, ok := d[f]; ok && n+len(chunk) <= diffMax {
					parts = append(parts, chunk)
					n += len(chunk)
				}
			}
			p.Diff = strings.Join(parts, "")
		}
		if p.Goal == "" {
			switch {
			case len(s.Items) > 0:
				p.Goal = strings.Join(s.Items, "; ")
			case len(p.Excerpts) > 0:
				p.Goal = firstLine(p.Excerpts[0].Text, 200)
			case len(p.Files) > 0:
				p.Goal = "Work on " + strings.Join(p.Files, ", ")
			}
		}
		if p.Name == "" {
			p.Name = lineName(lang, p.Goal, i)
		}
		if p.Goal == "" {
			p.Goal = p.Name
		}
		packs = append(packs, p)
	}
	return packs, nil
}

// excerptText is a message's text and a summary of its tool calls.
func excerptText(m store.Message) string {
	var b strings.Builder
	for _, c := range m.Content {
		switch c.Type {
		case "text":
			b.WriteString(strings.TrimSpace(c.Text) + "\n")
		case "tool_use":
			fmt.Fprintf(&b, "[tool: %s", c.Name)
			if len(c.Paths) > 0 {
				b.WriteString(" — " + strings.Join(c.Paths, ", "))
			}
			b.WriteString("]\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// splitDiff cuts a git diff into its files.
func splitDiff(d string) map[string]string {
	out := map[string]string{}
	var cur string
	var b strings.Builder
	flush := func() {
		if cur != "" {
			out[cur] = b.String()
		}
		b.Reset()
	}
	for _, line := range strings.SplitAfter(d, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			flush()
			cur = ""
			if i := strings.LastIndex(line, " b/"); i > 0 {
				cur = strings.TrimSpace(line[i+3:])
			}
		}
		b.WriteString(line)
	}
	flush()
	return out
}

var (
	sentenceRe = regexp.MustCompile(`[^.!?。！？\n]+[.!?。！？]?`)
	decisionRe = regexp.MustCompile(`(?i)\b(must|must not|should|shouldn't|don't|do not|never|always|decided|decision|use|keep|avoid|instead of|constraint|require[sd]?)\b|必须|不要|不能|别|决定|一定|只用|改用|保持|约束|要求|统一`)
)

func sentences(msgs []store.Message, role string) []string {
	var out []string
	for _, m := range msgs {
		if role != "" && m.Role != role {
			continue
		}
		for _, s := range sentenceRe.FindAllString(m.Text(), -1) {
			if s = strings.TrimSpace(s); utf8.RuneCountInString(s) >= 4 {
				out = append(out, clipRunes(s, 300))
			}
		}
	}
	return out
}

// decisionsIn finds what the person decided or required in msgs.
func decisionsIn(msgs []store.Message) []string {
	var out []string
	for _, s := range sentences(msgs, "user") {
		if decisionRe.MatchString(s) && !strings.HasSuffix(s, "?") && !strings.HasSuffix(s, "？") {
			out = append(out, s)
		}
	}
	return limit(out, 12)
}

// questionsIn finds the questions msgs leave open.
func questionsIn(msgs []store.Message) []string {
	var out []string
	for _, s := range sentences(msgs, "") {
		if strings.HasSuffix(s, "?") || strings.HasSuffix(s, "？") {
			out = append(out, s)
		}
	}
	return limit(out, 8)
}

func limit(xs []string, n int) []string {
	if len(xs) > n {
		return xs[:n]
	}
	return xs
}

func dedupe(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func clipRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	rs := []rune(s)
	return string(rs[:n]) + "…"
}

// maskPack masks the secrets in a pack's texts (a throwaway masker: the
// new agent sees placeholders, nothing is restored).
func maskPack(p ContextPack) ContextPack {
	agent, model, device, mode := p.Agent, p.Model, p.Device, p.Mode
	p.Masked = nil
	b, _ := json.Marshal(p)
	out, kinds, err := masking.New(nil, masking.Options{}).MaskJSON(b)
	if err != nil || len(kinds) == 0 {
		return p
	}
	var q ContextPack
	if json.Unmarshal(out, &q) != nil {
		return p
	}
	q.Agent, q.Model, q.Device, q.Mode = agent, model, device, mode
	q.Masked = kinds
	return q
}

// render is the pack as the new agent's initial context.
func (p ContextPack) render(src store.Session, crossMachine bool) string {
	var b strings.Builder
	b.WriteString("[Paddock handoff] This conversation is one line of work split off from a larger conversation (" + describe(src) +
		"). You get only the context for your line, not the whole history.\n\n")
	fmt.Fprintf(&b, "## Your line: %s\n\n### Goal\n%s\n", p.Name, p.Goal)
	list := func(title string, xs []string) {
		if len(xs) > 0 {
			b.WriteString("\n### " + title + "\n")
			for _, x := range xs {
				b.WriteString("- " + x + "\n")
			}
		}
	}
	list("Todo items", p.Items)
	if len(p.Excerpts) > 0 {
		b.WriteString("\n### Relevant excerpts from the original conversation\n")
		for _, e := range p.Excerpts {
			who := "User"
			if e.Role == "assistant" {
				who = "Assistant"
			}
			fmt.Fprintf(&b, "\n#### %s\n%s\n", who, e.Text)
		}
	}
	list("Decisions and constraints", p.Decisions)
	list("Relevant files", p.Files)
	if p.Diff != "" {
		b.WriteString("\n### Changes to these files so far\n```diff\n" + strings.TrimRight(p.Diff, "\n") + "\n```\n")
	}
	list("Open questions", p.Questions)
	if crossMachine {
		b.WriteString("\n(You run on another machine than the original conversation: your checkout starts from the repository's committed state; uncommitted changes there did not come along.)\n")
	}
	b.WriteString("\n[End of context pack.]")
	return b.String()
}
