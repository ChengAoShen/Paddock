package board

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// noted is the sample, noting what is answered and sent; perm is the
// device's permission.
type noted struct {
	*sample.Mock
	perm    string
	answers []client.AnswerInput
	sent    map[string]string
}

func (s *noted) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w != nil && s.perm != "" {
		w.Hub.Perm = s.perm
	}
	return w, err
}

func (s *noted) AnswerWith(ctx context.Context, in client.AnswerInput) error {
	s.answers = append(s.answers, in)
	return s.Mock.AnswerWith(ctx, in)
}

func (s *noted) Prompt(_ context.Context, id string, in client.PromptInput) error {
	if s.sent == nil {
		s.sent = map[string]string{}
	}
	s.sent[id] = in.Text
	return nil
}

func pause(tt *ui.Tester) {
	tt.Advance(time.Second)
	nuitest.Settle(tt)
}

func buttonsNamed(tt *ui.Tester, name string) (out []ui.Rect) {
	for _, x := range tt.AccessAll() {
		if x.Name == name && x.Role == ui.RoleButton {
			out = append(out, x.Bounds)
		}
	}
	return out
}

// Each item says what its agent does and how far it is, and is answered in
// place; a dangerous one is only denied there. A second tap right after an
// answer does not answer the card that moved under the finger.
func TestPhoneNeedCards(t *testing.T) {
	src := &noted{Mock: sample.New(false)}
	_, tt := onPhone(t, src, "en", "/board?view=needs", 402)
	nuitest.Want(t, tt, "Remove the old login fixtures", "rm -rf internal/auth/testdata/legacy", "Task", "So far", "The slider works; the FAQ is left.",
		"Stopped: Kimi Code weekly limit reached; switched to queue", "See details", "Reply", "Answer")
	allow, deny := buttonsNamed(tt, "Allow once"), buttonsNamed(tt, "Deny")
	if len(allow) == 0 || len(deny) != len(allow)+2 { // the dangerous one, and what an agent handles under the list
		t.Fatalf("%d allow, %d deny: the dangerous one is allowed in place?", len(allow), len(deny))
	}
	at := ui.Point{X: allow[0].X + 20, Y: allow[0].Y + 20}
	tt.Scroll(ui.Point{X: 200, Y: 500}, 0, max(0, at.Y-400))
	nuitest.Settle(tt)
	allow = buttonsNamed(tt, "Allow once")
	at = ui.Point{X: allow[0].X + 20, Y: allow[0].Y + 20}
	tt.ClickAt(at)
	nuitest.Settle(tt)
	for range 3 {
		for _, b := range buttonsNamed(tt, "Allow once") {
			tt.ClickAt(ui.Point{X: b.X + 20, Y: b.Y + 20})
		}
	}
	if len(src.answers) != 1 || src.answers[0].Decision != "allow_once" {
		t.Fatalf("answered %+v, want one", src.answers)
	}
	pause(tt)
	nuitest.Click(t, tt, "Allow once")
	if len(src.answers) != 2 {
		t.Fatalf("a moment later: %+v", src.answers)
	}
}

// A stuck agent is answered with words from its card; it leaves the list
// once its conversation was seen.
func TestPhoneNeedReplyAndSeen(t *testing.T) {
	const stuck = "Stopped: Kimi Code weekly limit reached; switched to queue"
	src := &noted{Mock: sample.New(false)}
	_, tt := onPhone(t, src, "en", "/board?view=needs", 402)
	nuitest.Click(t, tt, "Reply")
	nuitest.Settle(tt)
	tt.Type("Use Codex")
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Send")
	pause(tt)
	if src.sent["a-pv-kimi"] != "Use Codex" {
		t.Fatalf("sent %v", src.sent)
	}
	nuitest.Gone(t, tt, stuck)

	src = &noted{Mock: sample.New(false)}
	a, tt := onPhone(t, src, "en", "/board?view=needs", 402)
	nuitest.Want(t, tt, stuck)
	_ = src.SeeSession(t.Context(), "a-pv-kimi")
	a.Refresh()
	pause(tt)
	nuitest.Gone(t, tt, stuck)
	nuitest.Want(t, tt, "Remove the old login fixtures")
}

// A device that may only look has no answers to give.
func TestPhoneNeedCardsViewOnly(t *testing.T) {
	_, tt := onPhone(t, &noted{Mock: sample.New(false), perm: "view"}, "en", "/board?view=needs", 402)
	nuitest.Want(t, tt, "Remove the old login fixtures", "Open conversation")
	for _, s := range []string{"Allow once", "Deny", "Reply"} {
		if n := len(buttonsNamed(tt, s)); n > 0 {
			t.Errorf("%d %q on a device that only looks", n, s)
		}
	}
}
