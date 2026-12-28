package claudebridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"paddock/internal/claudetui"
	"paddock/internal/translate"
)

// What the person says while the agent works comes beside the results of
// the agent's tools. It is queued in the run's Claude Code as a message of
// the user's, before the results are given: Claude Code tells it to the
// model itself, beside the result it reads next. It never goes into a
// tool's result: words there are the tool's, so the model rightly
// distrusts them, and marking them as the user's would let any page or
// file a tool reads speak for the user.

// userWords parts what came beside the results into the user's own words
// and images, and the client's (clientText), which stays with the results.
func userWords(extra []translate.Block) (words, notes []translate.Block) {
	for _, blk := range extra {
		if blk.Type == "text" && clientText(blk.Text) {
			notes = append(notes, blk)
		} else {
			words = append(words, blk)
		}
	}
	return words, notes
}

// clientText says a text beside the results is Claude Code's own: a
// reminder or a report, what its ToolSearch says, a skill's body.
func clientText(s string) bool {
	return strings.HasPrefix(s, "<system-reminder>") || strings.TrimSpace(s) == "Tool loaded." ||
		strings.HasPrefix(s, "Base directory for this skill:") || imageNote.MatchString(s)
}

// imageNote is Claude Code's line on an image its Read tool gave: where it
// is from, or how it was scaled.
var imageNote = regexp.MustCompile(`^\[Image: (source: |original \d+x\d+, displayed at )`)

// holdWait is how long a -p run may take to hold a message.
var holdWait = 5 * time.Second

// queueWords queues the user's words in the run, which waits on a call,
// each a message of its own, and returns once Claude Code holds them.
func (r *run) queueWords(ctx context.Context, words []translate.Block) error {
	var msgs [][]translate.Block
	for i, blk := range words {
		if i > 0 && (blk.Type == "image" || words[i-1].Type == "image") {
			msgs[len(msgs)-1] = append(msgs[len(msgs)-1], blk) // an image goes with the words beside it
			continue
		}
		msgs = append(msgs, []translate.Block{blk})
	}
	for _, m := range msgs {
		content := userBlocks([]translate.Message{{Role: "user", Content: m}})
		if err := r.queue(ctx, content); err != nil {
			return err
		}
	}
	return nil
}

func (r *run) queue(ctx context.Context, content []map[string]any) error {
	switch p := r.proc.(type) {
	case *tuiProc:
		raw, err := json.Marshal(content)
		if err != nil {
			return err
		}
		var blocks []claudetui.UserBlock
		if err := json.Unmarshal(raw, &blocks); err != nil {
			return err
		}
		pieces, err := p.Pieces(blocks)
		if err != nil {
			return err
		}
		defer p.DropImages()
		return p.Queue(ctx, pieces, holds(p.projects, p.sid))
	case *printProc:
		held := holds(p.projects, p.sid)
		if err := r.send(content); err != nil {
			return err
		}
		for end := time.Now().Add(holdWait); time.Now().Before(end); {
			if held() {
				return nil
			}
			select {
			case <-time.After(20 * time.Millisecond):
			case <-ctx.Done():
				return ctx.Err()
			case <-r.dead:
				return errors.New("run ended")
			}
		}
		return errors.New(claudetui.MessageNotTaken)
	}
	return errors.New("no process")
}

// holds returns a check that says whether Claude Code has written, since
// holds was called, that it holds one more message (a queue-operation row
// in the session's transcript).
func holds(projects, sid string) func() bool {
	path := claudetui.Transcript(projects, sid)
	var at int64
	if fi, err := os.Stat(path); err == nil {
		at = fi.Size()
	}
	return func() bool {
		if path == "" {
			if path = claudetui.Transcript(projects, sid); path == "" {
				return false
			}
		}
		f, err := os.Open(path)
		if err != nil {
			return false
		}
		defer f.Close()
		if _, err := f.Seek(at, io.SeekStart); err != nil {
			return false
		}
		b, _ := io.ReadAll(f)
		whole := bytes.LastIndexByte(b, '\n') + 1
		at += int64(whole)
		for _, line := range bytes.Split(b[:whole], []byte("\n")) {
			var row struct{ Type, Operation string }
			if json.Unmarshal(line, &row) == nil && row.Type == "queue-operation" && row.Operation == "enqueue" {
				return true
			}
		}
		return false
	}
}
