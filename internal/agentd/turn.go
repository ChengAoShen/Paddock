package agentd

import (
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/worktree"
)

func (s *Session) loop() {
	for {
		select {
		case <-s.wake:
		case <-s.quit:
			return
		}
		for {
			s.autoCompact() // between turns, before the next prompt
			if s.mcpReload() {
				break // started again for its MCP servers: the new program takes the prompt
			}
			p, ok := s.next()
			if !ok {
				break
			}
			s.turn(p)
		}
	}
}

// turn runs one prompt: checkpoint the tree, send the prompt, wait for
// the agent to end the turn.
func (s *Session) turn(p PromptRecord) {
	defer func() {
		s.mu.Lock()
		s.endTurnLocked()
		s.mu.Unlock()
	}()
	s.mu.Lock()
	s.meta.Turns++
	n := s.meta.Turns
	meta := s.meta
	c := s.client
	ctx := s.promptCtxLocked()
	if s.meta.Title == "" {
		s.meta.Title = PromptTitle(p.Text)
	}
	s.mu.Unlock()
	// Working from the moment the prompt is taken: the checkpoint below
	// takes its time in a large folder (41 s in one), and a conversation
	// that showed nothing meanwhile was sent the message again.
	s.setStatus(StatusRunning, "")
	// A ReadOnly Bot (a side thread, an advisor): its turns change nothing to
	// go back to (an advisor works in its lead's folder: those are the lead's).
	if !GrantsOf(meta).ReadOnly && worktree.IsRepo(meta.Dir) {
		cp, created, err := worktree.Snapshot(meta.Dir, meta.ID, fmt.Sprintf("before turn %d: %s", n, firstLine(p.Text, 60)))
		if err != nil {
			s.publish(EventNotice, map[string]string{"message": "checkpoint failed: " + err.Error()})
		} else if created {
			s.publish(EventCheckpoint, cp)
		}
	}
	blocks, err := s.blocks(p, c.Info())
	if err != nil {
		s.publish(EventError, map[string]string{"message": err.Error()})
		s.setStatus(StatusIdle, "")
		return
	}
	if x := s.m.extension(); x != nil {
		if pre := x.PromptPrefix(meta.ID); pre != "" {
			p.Context = pre
		}
	}
	if notes := s.takeNotes(); notes != "" {
		if p.Context != "" {
			p.Context += "\n\n"
		}
		p.Context += notes
	}
	if p.Context != "" {
		blocks = append([]acp.ContentBlock{acp.TextBlock(p.Context)}, blocks...)
	}
	s.goalTurnStarted(p)
	s.publish(EventPrompt, p)
	s.setStatus(StatusRunning, "")
	started := time.Now()
	res, err := c.Prompt(ctx, meta.ACPSession, blocks)
	end := map[string]any{}
	// Out of allowance: the gateway ended the turn (whatever the agent
	// made of it) and the session waits until the allowance is back.
	var wait *AllowanceWait
	// A question the pool's Claude Code asks: the gateway ended the turn,
	// and the person answers it (claudeask.go).
	var asked *gatewayClaudeQuestion
	if cancelled := err == nil && res.StopReason == acp.StopCancelled; !cancelled {
		wait = s.allowanceAfter(started)
		if wait == nil {
			asked = s.claudeQuestionTurn(started)
		}
		if asked == nil {
			s.compatAfter(started, p)
		}
	}
	if asked != nil {
		end["error_kind"] = ErrorKindClaudeQuestion
		end["question"] = asked.ID
	}
	if wait != nil {
		end["error_kind"] = ErrorKindAllowance
		end["allowance"] = wait
		if err == nil {
			end["error"] = wait.Message
		}
	}
	if err != nil && asked != nil {
		end["error"] = err.Error() // said by the question's line, not shown
	} else if err != nil {
		end["error"] = err.Error()
		if refusal(err) {
			end["error_kind"] = acp.ErrorKindAccount
			s.refused(p, err)
		} else if wait == nil && quotaError(err.Error()) {
			// Refused for want of allowance, and nothing holds the
			// session until it is back (the vendor's own limit on the
			// program's own sign-in): it says so and waits for the person.
			o := s.exhausted(err.Error(), "turn")
			o.Running = true
			end["error_kind"] = ErrorKindQuota
			end["outage"] = o
			s.setOutage(o)
		}
	} else {
		if wait == nil && res.StopReason != acp.StopCancelled {
			s.clearOutage(started)
		}
		s.mu.Lock()
		if s.adopt { // the user let it go on, and it did: on the sign-in it has now
			s.adopt = false
			s.m.adoptSignIn(&s.meta)
		}
		s.mu.Unlock()
		end["stop_reason"] = res.StopReason
		// Copilot CLI ends a cancelled turn with the whole conversation's
		// tokens: not the turn's, so not counted as its.
		total := res.StopReason == acp.StopCancelled && agentcfg.Cap(s.agent.ID).CancelUsageTotal
		if res.Usage != nil && !total {
			end["usage"] = res.Usage // the turn's tokens, from agents that tell them
		}
	}
	s.mu.Lock()
	s.endTurnLocked() // what is sent from now on is for the next turn
	s.mu.Unlock()
	// Idle before the turn's end is told: one who acts on turn_end (a
	// restore, the next prompt) finds the session no longer running.
	s.mu.Lock()
	stopped := s.stopped
	s.mu.Unlock()
	if wait != nil && !stopped {
		s.waitForAllowance(wait) // before idle: nothing queued starts meanwhile
	}
	if !stopped {
		s.setStatus(StatusIdle, "")
	}
	s.endTurnCalls() // what the turn left open ends with it (opencalls.go)
	s.publish(EventTurnEnd, end)
	s.save()
	if asked != nil && !stopped {
		s.claudeAsks(*asked)
	}
	if !stopped {
		s.afterTurn() // another way to its model, now the turn is over
	}
	if !stopped {
		var reason string
		if res != nil {
			reason = res.StopReason
		}
		errText, _ := end["error"].(string)
		s.goalTurnEnded(p, reason, errText)
		s.flushNotes()
		if err == nil && res.StopReason == acp.StopEndTurn {
			s.mu.Lock()
			s.compactCheck = true // autoCompact looks at the context now
			s.mu.Unlock()
		}
	}
}

// blocks turns a prompt into ACP content. Images go as image blocks when
// the agent takes them; otherwise they are copied into the working tree
// under .paddock/attachments and linked. Files are embedded when the
// agent accepts embedded context and they are small text, else linked.
func (s *Session) blocks(p PromptRecord, info *acp.InitializeResponse) ([]acp.ContentBlock, error) {
	var caps acp.PromptCapabilities
	if info != nil {
		caps = info.AgentCapabilities.PromptCapabilities
	}
	dir := s.Meta().Dir
	var out []acp.ContentBlock
	if p.Text != "" {
		out = append(out, acp.TextBlock(p.Text))
	}
	for _, img := range p.Images {
		a, data, err := s.m.att.Get(img.Hash)
		if err != nil {
			return nil, err
		}
		if caps.Image {
			out = append(out, acp.ImageBlock(base64.StdEncoding.EncodeToString(data), a.Mime))
			continue
		}
		rel := filepath.Join(worktree.DirName, "attachments", filepath.Base(a.Path))
		dst := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return nil, err
		}
		out = append(out, acp.LinkBlock(fileURI(dst), filepath.Base(dst)),
			acp.TextBlock("(Image attached at "+rel+"; this agent cannot take images inline.)"))
	}
	for _, f := range p.Files {
		path, err := acp.Confine(dir, f)
		if err != nil {
			return nil, err
		}
		fi, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		mt := mime.TypeByExtension(filepath.Ext(path))
		if caps.EmbeddedContext && fi.Size() <= 256<<10 {
			if b, err := os.ReadFile(path); err == nil && isText(b) {
				if mt == "" {
					mt = "text/plain"
				}
				out = append(out, acp.ResourceBlock(fileURI(path), mt, string(b)))
				continue
			}
		}
		out = append(out, acp.LinkBlock(fileURI(path), filepath.Base(path)))
	}
	if len(out) == 0 {
		return nil, errors.New("empty prompt")
	}
	return out, nil
}

// What a cancel does with the prompts that wait.
const (
	cancelDrop  = iota // drop them (the turn's owner gives up: a workflow, the CLI)
	cancelPause        // keep them, paused until the user resumes or sends (the Stop button)
	cancelKeep         // keep them going: the next one runs once the turn has stopped
)

// cancel stops the current turn; queue says what becomes of the waiting
// prompts.
func (s *Session) cancel(queue int) error {
	waited := s.endAllowanceWait("cancelled")
	s.mu.Lock()
	if len(s.queue) > 0 && queue != cancelKeep {
		if queue == cancelDrop {
			s.queue = nil
		} else {
			s.paused = true
		}
		s.publishQueueLocked()
	}
	c, sid, running, stop := s.client, s.meta.ACPSession, s.running, s.turnStop
	s.mu.Unlock()
	if waited && !running {
		return nil // no turn ran: the wait was what there was to stop
	}
	if c == nil || sid == "" {
		return errors.New("session not started")
	}
	if running && stop != nil {
		stop() // the turn's prompt: not sent yet, or cancelled once it is out
		return nil
	}
	return c.Cancel(sid)
}

// PromptTitle is a conversation's title made from a prompt: its first
// line, or for a team agent's first prompt the first line of its task (what
// follows "## Task", after Paddock's brief); none for a note of Paddock's
// own ("[Paddock …]": team messages, reports).
func PromptTitle(text string) string {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "[Paddock") {
		return ""
	}
	if strings.HasPrefix(t, "You are ") {
		if _, task, ok := strings.Cut(t, "\n\n## Task\n\n"); ok {
			t = task
		}
	}
	return firstLine(t, 80)
}

func firstLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > max {
		s = string(r[:max]) + "…"
	}
	return s
}

func fileURI(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

func isText(b []byte) bool {
	return !strings.ContainsRune(string(b[:min(len(b), 8000)]), 0)
}
