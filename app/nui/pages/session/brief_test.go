package session

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

func TestTeamBrief(t *testing.T) {
	brief, task, ok := teamBrief("You are \"lead\", the lead of a Paddock agent team.\nUse the tools.\n\n## Task\n\nDraw the picture\n\n## Task\n\nkept")
	if !ok || task != "Draw the picture\n\n## Task\n\nkept" || brief != "You are \"lead\", the lead of a Paddock agent team.\nUse the tools." {
		t.Fatalf("brief %q task %q ok %v", brief, task, ok)
	}
	if _, task, ok := teamBrief("You are right.\n\n## Task\n\nx"); ok || task == "x" {
		t.Fatal("a person's own message was split")
	}
}

// What the team bus hands an agent is Paddock's: its line says who wrote
// and, for a report, how it stands (in either language); a message the
// person wrote through the team is theirs.
func TestBusDelivery(t *testing.T) {
	one := "[Paddock team bus] You have a new message.\n\n--- report from 后端 ---\nReport (done): added the endpoint\n(branch b, worktree w)\n\nReply with the paddock send_message tool (to: \"后端\") when an answer is needed."
	m := sysRe.FindStringSubmatch(one)
	if m == nil || m[1] != "team bus" {
		t.Fatalf("not Paddock's: %q", m)
	}
	msgs := busMessages(one[len(m[0]):])
	if len(msgs) != 1 || msgs[0].kind != "report" || msgs[0].from != "后端" || msgs[0].text != "Report (done): added the endpoint\n(branch b, worktree w)" {
		t.Fatalf("messages %+v", msgs)
	}
	if got := busLabel(msgs); got != "后端 reported: done" {
		t.Errorf("label %q", got)
	}
	nui.SetLang("zh")
	if got := busLabel(msgs); got != "后端 汇报：已完成" {
		t.Errorf("zh label %q", got)
	}
	nui.SetLang("en")
	two := "[Paddock team bus] You have 2 new messages.\n\n--- message from lead ---\nhi\n\n--- message from Tests (to everyone) ---\nyo\n\nReply with the paddock send_message tool (to: \"Tests\") when an answer is needed."
	m = sysRe.FindStringSubmatch(two)
	if got := busLabel(busMessages(two[len(m[0]):])); got != "2 messages from Lead, Tests" {
		t.Errorf("label %q", got)
	}
	if got := busLabel([]busMsg{{kind: "message", from: "lead"}}); got != "Message from Lead" {
		t.Errorf("label %q", got)
	}
	mine := "[Paddock team bus] You have a new message.\n\n--- message from you ---\nplease also add docs\n\nReply with the paddock send_message tool (to: \"you\") when an answer is needed."
	m = sysRe.FindStringSubmatch(mine)
	if msgs := busMessages(mine[len(m[0]):]); !fromPerson(msgs) || msgs[0].text != "please also add docs" {
		t.Errorf("the person's message: %+v", msgs)
	}
	// Since 0.0.7 the delivery is a "[Paddock team]" note.
	now := "[Paddock team] You have a new message.\n\n--- message from you ---\nplease also add docs\n\nReply with the paddock send_message tool (to: \"you\") when an answer is needed."
	if n, ok := client.ReadPaddockNote(now); !ok || !n.Messages || !fromPerson(busMessages(n.Body)) {
		t.Errorf("a delivery of now: %+v", n)
	}
	for _, s := range []string{"[Paddock team] The person moved you", "[Paddock] Parts of this work were split off", "[Paddock side question] x"} {
		if sysRe.FindStringSubmatch(s) == nil {
			t.Errorf("not Paddock's: %q", s)
		}
	}
}
