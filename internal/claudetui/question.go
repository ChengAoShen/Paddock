package claudetui

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A question Claude Code draws in place of its prompt (Asking): which
// organization to use, whether to move the history over, whether to make
// auto mode the default. Paddock never answers one by itself: the screen
// is kept as it is, its words and its numbered options are handed to the
// person, and only the number they pick is pressed (Answer).

// QuestionShown begins the error a turn ends in when Claude Code shows a
// question in place of its prompt: nothing is typed into it.
const QuestionShown = "Claude Code asks a question in place of its prompt"

// AskedMark begins the message of the error the gateway answers with
// while an account's Claude Code waits on the person's answer to such a
// question: "paddock_claude_question <id>: …". A driver in front of the
// gateway knows the turn ended for it by this mark.
const AskedMark = "paddock_claude_question"

// QuestionSettle is how long a question stays drawn before it is taken as
// asked: a screen being redrawn can match for a moment.
var QuestionSettle = time.Second

// AnswerWait bounds how long the question may stay on screen after its
// number was pressed.
var AnswerWait = 5 * time.Second

// QuestionError is a question Claude Code shows in place of its prompt;
// Text is its words as the screen shows them.
type QuestionError struct{ Text string }

func (e *QuestionError) Error() string { return QuestionShown + ": " + words(e.Text) }

// AsQuestion is the question err is, or nil.
func AsQuestion(err error) *QuestionError {
	var q *QuestionError
	if errors.As(err, &q) {
		return q
	}
	return nil
}

// ErrQuestionChanged is an answer that found another screen than the
// question it answers: nothing was pressed.
var ErrQuestionChanged = errors.New("Claude Code's screen no longer shows that question; nothing was pressed")

// Option is a numbered row of a question.
type Option struct {
	N     int    `json:"n"`
	Label string `json:"label"`
}

var optionRow = regexp.MustCompile(`^\s*(?:[❯›>]\s*)?(\d)[.)]\s+(\S.*?)\s*$`)

// QuestionText is the question on screen: the rows under the screen's
// last rule (the prompt's place), the box lines gone, blank rows at either
// end dropped.
func (d *Driver) QuestionText() string {
	rows := strings.Split(strings.TrimRight(d.T.Now(), " \n"), "\n")
	from := max(0, len(rows)-30)
	for i := len(rows) - 1; i >= from; i-- {
		if promptRow.MatchString(rows[i]) {
			from = i + 1
			break
		}
	}
	var out []string
	for _, r := range rows[from:] {
		r = strings.TrimRight(strings.Map(func(c rune) rune {
			if c >= 0x2500 && c <= 0x259F || c >= 0x23BA && c <= 0x23BD {
				return ' '
			}
			return c
		}, r), " ")
		if strings.TrimSpace(r) == "" && (len(out) == 0 || strings.TrimSpace(out[len(out)-1]) == "") {
			continue
		}
		out = append(out, r)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// ParseQuestion splits a question's text into its words and its options:
// only rows numbered 1, 2, … one after another (at most 9, each one key),
// at least two; else none, and the question is shown as its words alone.
// Its footer (Enter to confirm · Esc to cancel) is left out.
func ParseQuestion(text string) (message string, opts []Option) {
	var said []string
	for _, row := range strings.Split(text, "\n") {
		if m := optionRow.FindStringSubmatch(row); m != nil {
			n, _ := strconv.Atoi(m[1])
			opts = append(opts, Option{N: n, Label: m[2]})
			continue
		}
		if askFoot.MatchString(row) {
			continue
		}
		said = append(said, strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(row), "❯›")))
	}
	message = strings.TrimSpace(strings.Join(said, "\n"))
	for i, o := range opts {
		if o.N != i+1 {
			return message, nil
		}
	}
	if len(opts) < 2 {
		return message, nil
	}
	return message, opts
}

// sameQuestion says two readings of a question are the same question: the
// same words, wherever its pointer (❯) stands.
func sameQuestion(a, b string) bool {
	norm := func(s string) string { return words(strings.NewReplacer("❯", " ", "›", " ").Replace(s)) }
	return norm(a) == norm(b)
}

// Answer presses option n of the question whose text was want, as the
// person picked it: its number key, never arrows. When the screen shows
// another question, or none, nothing is pressed (ErrQuestionChanged). It
// returns once the question is gone from the screen.
func (d *Driver) Answer(n int, want string) error {
	if !d.Asking() || !sameQuestion(d.QuestionText(), want) {
		return ErrQuestionChanged
	}
	_, opts := ParseQuestion(want)
	if n < 1 || n > len(opts) {
		return fmt.Errorf("the question has no option %d", n)
	}
	if err := d.T.Keys(strconv.Itoa(n)); err != nil {
		return err
	}
	by := time.After(AnswerWait)
	for {
		if !d.Asking() || !sameQuestion(d.QuestionText(), want) {
			return nil
		}
		select {
		case <-d.T.Changed():
		case <-time.After(100 * time.Millisecond):
		case <-d.T.Exited():
			return nil
		case <-by:
			return fmt.Errorf("Claude Code still shows the question after %d was pressed", n)
		}
	}
}

// Settled waits, up to wait, for Claude Code to show its prompt or another
// question after an answer: what the answer set off is written before the
// process is let go.
func (d *Driver) Settled(wait time.Duration) {
	by := time.After(wait)
	var at time.Time
	for {
		if d.Asking() || strings.HasPrefix(d.Prompt(), "❯") {
			if at.IsZero() {
				at = time.Now()
			} else if time.Since(at) >= QuestionSettle {
				return
			}
		} else {
			at = time.Time{}
		}
		select {
		case <-d.T.Changed():
		case <-time.After(100 * time.Millisecond):
		case <-d.T.Exited():
			return
		case <-by:
			return
		}
	}
}
