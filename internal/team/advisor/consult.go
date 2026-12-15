package advisor

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"paddock/internal/team"
	"regexp"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/store"
)

// ---- consulting ----

// consultJob is one consultation of a team's advisor.
type consultJob struct {
	team     string
	kind     string        // consult, review or person
	asker    store.Session // the working agent that asks (none for the person)
	about    store.Session // whose work it is about
	question string
	context  string
}

// consultAnswer is the advisor's answer.
type consultAnswer struct {
	Text    string // without the verdict line
	Model   string
	Verdict string // approve, revise or "" (none given)
	Err     error
}

// objects says whether the answer stops the asker: a review's revise, or
// a plain "do not proceed".
func (a consultAnswer) objects() bool {
	if a.Verdict != "" {
		return a.Verdict == "revise"
	}
	l := strings.ToLower(a.Text)
	return strings.Contains(l, "do not proceed") || strings.Contains(l, "don't proceed") || strings.Contains(a.Text, "不要继续")
}

func (svc *Svc) advLock(teamID string) *sync.Mutex {
	v, _ := svc.adv.LoadOrStore(teamID, &sync.Mutex{})
	return v.(*sync.Mutex)
}

func consultToken() string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return "c-" + hex.EncodeToString(b[:])
}

// consultAsync runs a consultation in the background.
func (svc *Svc) consultAsync(job consultJob) <-chan consultAnswer {
	h := svc.h
	ch := make(chan consultAnswer, 1)
	h.Go(func() {
		ch <- svc.consultNow(h.Context(), job)
	})
	return ch
}

// consultNow puts one consultation to the team's advisor and waits for its
// answer: one at a time per advisor, the others queue behind it.
func (svc *Svc) consultNow(ctx context.Context, job consultJob) consultAnswer {
	h := svc.h
	mu := svc.advLock(job.team)
	mu.Lock()
	defer mu.Unlock()
	c, ok := h.AdvisorOf(job.team)
	if !ok {
		return consultAnswer{Err: errors.New("the team has no advisor")}
	}
	meta, err := h.Manager().Session(c.Session)
	if err != nil {
		return consultAnswer{Err: errors.New("the advisor's conversation is gone")}
	}
	if !agents.ProcessAlive(meta.Status) {
		if meta, err = h.Manager().Resume(ctx, c.Session); err != nil {
			return consultAnswer{Err: fmt.Errorf("the advisor could not start: %w", err)}
		}
	}
	model := team.FirstNonEmpty(meta.Model, c.Model, meta.Agent)
	token := consultToken()
	if err := h.Manager().Prompt(ctx, c.Session, agentd.PromptRequest{Origin: agentd.OriginAdvisor, Text: svc.consultMessage(job, token)}); err != nil {
		return consultAnswer{Model: model, Err: err}
	}
	text, err := svc.awaitAnswer(ctx, c.Session, token)
	if m, e := h.Manager().Session(c.Session); e == nil && m.Model != "" {
		model = m.Model
	}
	h.UpdateAdvisorRecord(job.team, func(r *team.AdvisorRecord) { r.Total++ })
	ans := consultAnswer{Model: model, Err: err}
	ans.Text, ans.Verdict = splitVerdict(text)
	h.TeamEvent(job.team, "advisor", map[string]string{"kind": job.kind, "session": job.asker.ID, "verdict": ans.Verdict})
	return ans
}

// awaitAnswer waits for the turn that answers the consultation marked
// token and returns what the advisor said in it.
func (svc *Svc) awaitAnswer(ctx context.Context, id, token string) (string, error) {
	h := svc.h
	deadline := time.NewTimer(consultTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	idle := 0
	for {
		h.Flush()
		if hist, err := h.Store().History(id); err == nil {
			turn := -1
			for _, m := range hist {
				if m.Role == "user" && strings.Contains(m.Text(), token) {
					turn = m.Turn
				}
			}
			if turn >= 0 {
				var parts []string
				done, failed := false, ""
				for _, m := range hist {
					if m.Role != "assistant" || m.Turn != turn {
						continue
					}
					if t := strings.TrimSpace(m.Text()); t != "" {
						parts = append(parts, t)
					}
					if m.StopReason != "" {
						done = true
						if r, ok := strings.CutPrefix(m.StopReason, "error: "); ok {
							failed = r
						}
					}
				}
				// A turn that said nothing stores no message: the session
				// idle twice in a row after the question ends it too.
				if meta, err := h.Manager().Session(id); err == nil && meta.Status == agentd.StatusIdle && len(meta.Queue) == 0 {
					idle++
				} else {
					idle = 0
				}
				if done || idle >= 3 {
					// A failed turn (an upstream error, out of allowance) is
					// no answer, whatever text it left; nor is an upstream
					// error the program wrote as its reply.
					text := strings.Join(parts, "\n\n")
					if failed != "" {
						return "", errors.New(failed)
					}
					if upstreamError(text) {
						return "", errors.New(team.FirstLine(text, 300))
					}
					return text, nil
				}
			}
		}
		if meta, err := h.Manager().Session(id); err == nil && (meta.Status == agentd.StatusError || meta.Status == agentd.StatusExited || meta.Status == agentd.StatusStopped) {
			return "", fmt.Errorf("the advisor stopped (%s)", team.FirstNonEmpty(meta.Error, meta.Status))
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-deadline.C:
			return "", errors.New("the advisor did not answer in time")
		case <-tick.C:
		}
	}
}

// upstreamErrRe is how the programs write an upstream failure as their
// whole reply: Claude Code's "API Error: 529 …", Codex's "stream error: …"
// or "unexpected status 429 …".
var upstreamErrRe = regexp.MustCompile(`(?i)^(api error\b|stream error\b|unexpected status \d{3}\b|request failed\b)`)

// upstreamError: the reply is only an upstream error (short, one
// paragraph, in the programs' form), not an answer.
func upstreamError(text string) bool {
	text = strings.TrimSpace(text)
	return text != "" && len(text) < 2000 && !strings.Contains(text, "\n\n") && upstreamErrRe.MatchString(text)
}

var verdictRe = regexp.MustCompile(`(?i)^[\s>*_` + "`" + `]*verdict\s*[:：]\s*[*_` + "`" + `]*\s*(approve|revise)\b`)

// splitVerdict takes the verdict line (the last "VERDICT: approve|revise"
// line) out of an answer.
func splitVerdict(text string) (string, string) {
	lines := strings.Split(strings.TrimRight(text, "\n "), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if m := verdictRe.FindStringSubmatch(lines[i]); m != nil {
			rest := append(append([]string{}, lines[:i]...), lines[i+1:]...)
			return strings.TrimSpace(strings.Join(rest, "\n")), strings.ToLower(m[1])
		}
	}
	return strings.TrimSpace(text), ""
}

// consultMessage is what the advisor is given: who asks, the task, what
// Paddock sees of the work, and the question last.
func (svc *Svc) consultMessage(job consultJob, token string) string {
	h := svc.h
	var b strings.Builder
	who := "The person supervising the team"
	if job.asker.ID != "" {
		who = fmt.Sprintf("%q (%s)", team.Label(job.asker), team.Describe(job.asker))
	}
	switch job.kind {
	case "review":
		fmt.Fprintf(&b, "[Paddock review] %s — %s reports its task done; Paddock asks you to review the result first.\n", token, who)
	default:
		fmt.Fprintf(&b, "[Paddock review] %s — %s asks for your advice.\n", token, who)
	}
	about := job.about
	if about.ID == "" {
		about = job.asker
	}
	task := about.TaskText
	if task == "" && job.team != "" {
		if t, err := h.Store().Team(job.team); err == nil {
			if tk, err := h.Store().Task(t.TaskID()); err == nil {
				task = team.FirstNonEmpty(tk.Description, tk.Title)
			}
		}
	}
	if task != "" {
		b.WriteString("\n## The task\n\n" + capText(task, consultTaskMax) + "\n")
	}
	if about.ID != "" {
		name := team.Label(about)
		b.WriteString("\n## What Paddock sees of " + name + "'s work\n")
		if stat, diff := svc.workDiff(about.ID); stat != "" {
			b.WriteString("\n### Changes so far\n\n" + stat + "\n")
			if diff != "" {
				b.WriteString("\n```diff\n" + diff + "\n```\n")
			}
		} else {
			b.WriteString("\nNo changes to its files yet.\n")
		}
		if plan := svc.planOf(about.ID); plan != "" {
			b.WriteString("\n### Its plan\n\n" + plan)
		}
		if talk := svc.lastTalk(about.ID); talk != "" {
			b.WriteString("\n### Its last messages\n\n" + talk + "\n")
		}
	}
	if strings.TrimSpace(job.context) != "" {
		b.WriteString("\n## Context it gives\n\n" + capText(strings.TrimSpace(job.context), consultExtraMax) + "\n")
	}
	b.WriteString("\n## Question\n\n" + strings.TrimSpace(job.question))
	return b.String()
}

func capText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "\n[…cut: " + fmt.Sprint(len(s)-n) + " more characters]"
}

// workDiff is a session's changes since its first checkpoint: a stat
// (files, lines added and removed) and the patch, capped.
func (svc *Svc) workDiff(id string) (stat, diff string) {
	h := svc.h
	cps, err := h.Manager().Checkpoints(id)
	if err != nil || len(cps) == 0 {
		return "", ""
	}
	d, err := h.Manager().Diff(id, cps[0].N)
	if err != nil || strings.TrimSpace(d) == "" {
		return "", ""
	}
	return statLines(team.DiffStat(d)), capText(strings.TrimRight(d, "\n"), consultDiffMax)
}

// statLines sums up a diff's changes: "2 file(s), +14 −3" and a line per
// file.
func statLines(files []team.FileChange) string {
	add, del := 0, 0
	for _, f := range files {
		add, del = add+f.Added, del+f.Removed
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d file(s), +%d −%d", len(files), add, del)
	for i, f := range files {
		if i == 40 {
			fmt.Fprintf(&b, "\n… %d more", len(files)-i)
			break
		}
		fmt.Fprintf(&b, "\n- %s +%d −%d", f.Path, f.Added, f.Removed)
	}
	return b.String()
}

// planOf is the session's last plan (its agent's todo list), if it has one.
func (svc *Svc) planOf(id string) string {
	// the log a line at a time, keeping the last plan (a log is tens of MB)
	var last json.RawMessage
	_ = svc.h.EachLog(id, 0, func(e agentd.Event) bool {
		if e.Kind == agentd.EventUpdate && bytes.Contains(e.Data, []byte(`"plan"`)) {
			var n struct {
				Update struct {
					Kind string `json:"sessionUpdate"`
				} `json:"update"`
			}
			if json.Unmarshal(e.Data, &n) == nil && n.Update.Kind == "plan" {
				last = e.Data
			}
		}
		return true
	})
	if last == nil {
		return ""
	}
	var n struct {
		Update struct {
			Entries []struct {
				Content string `json:"content"`
				Status  string `json:"status"`
			} `json:"entries"`
		} `json:"update"`
	}
	if json.Unmarshal(last, &n) != nil {
		return ""
	}
	var b strings.Builder
	for _, e := range n.Update.Entries {
		mark := " "
		switch e.Status {
		case "completed":
			mark = "x"
		case "in_progress":
			mark = "~"
		}
		fmt.Fprintf(&b, "- [%s] %s\n", mark, e.Content)
	}
	return capText(b.String(), consultExtraMax)
}

// lastTalk is the session's last few messages, the turn in progress too.
func (svc *Svc) lastTalk(id string) string {
	h := svc.h
	all, _ := h.MainSoFar(id)
	// Its team brief is Paddock's own words and its task is given apart.
	var hist []store.Message
	for _, m := range all {
		if m.Role == "user" && strings.HasPrefix(m.Text(), "You are \"") && strings.Contains(m.Text(), "\n\n## Task\n\n") {
			continue
		}
		hist = append(hist, m)
	}
	if len(hist) > consultTalkMsgs {
		hist = hist[len(hist)-consultTalkMsgs:]
	}
	if len(hist) == 0 {
		return ""
	}
	return team.Transcript(hist, consultTalkMax)
}
