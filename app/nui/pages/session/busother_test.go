package session

import (
	"strings"
	"testing"
)

// A message from another team's agent says so in a tag of its own, not
// in its name, and the reply hints for the agent are left out.
func TestBusMessageFromAnotherTeam(t *testing.T) {
	body := "--- message from 修复登录·alice (another team) (reply to: \"s123\") ---\nis the API frozen?\n\n--- report from Backend (reply to: \"Backend\") ---\nReport (done): handlers in\n\nReply with the paddock send_message tool, to the sender each message names (reply to), when an answer is needed."
	msgs := busMessages(body)
	if len(msgs) != 2 {
		t.Fatalf("%d messages: %+v", len(msgs), msgs)
	}
	if m := msgs[0]; m.from != "修复登录·alice" || !m.other || m.text != "is the API frozen?" {
		t.Errorf("first: %+v", m)
	}
	if m := msgs[1]; m.from != "Backend" || m.other || m.text != "Report (done): handlers in" {
		t.Errorf("second: %+v", m)
	}
	for _, m := range msgs {
		if strings.Contains(m.text, "Reply with") || strings.Contains(m.text, "---") {
			t.Errorf("a message keeps Paddock's lines: %q", m.text)
		}
	}
	if got := busLabel(msgs[:1]); got != "Message from 修复登录·alice (another team)" {
		t.Errorf("label %q", got)
	}
}
