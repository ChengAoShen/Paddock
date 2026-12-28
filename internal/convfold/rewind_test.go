package convfold

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// A rewind takes the undone messages and their work away, from the fold,
// from a mirror that follows it and from one that comes back to it; what
// comes after goes on.
func TestRewind(t *testing.T) {
	c, live, late := New(nil), NewMirror("en", nil), NewMirror("en", nil)
	var d, d2 Differ
	seq := int64(0)
	ev := func(kind, data string) {
		seq++
		c.Apply(AgentdEvent{Seq: seq, Time: time.Unix(seq, 0), Kind: kind, Data: json.RawMessage(data)}, noURL)
		live.Apply(d.Patch(c, false))
	}
	turn := func(text string) (at int64) {
		ev("prompt", fmt.Sprintf(`{"text":%q}`, text))
		at = seq
		ev("update", fmt.Sprintf(`{"update":{"sessionUpdate":"tool_call","toolCallId":"t%d","title":"ls","kind":"execute","status":"completed"}}`, at))
		ev("turn_end", `{"stop_reason":"end_turn"}`)
		return at
	}
	same := func(want ...string) {
		t.Helper()
		late.Apply(d2.Patch(c, false))
		for name, items := range map[string][]Item{"fold": c.Window(), "mirror": live.Window(), "late mirror": late.Window()} {
			var got []string
			for _, it := range items {
				if it.Kind != "tool" {
					got = append(got, it.Text)
				}
			}
			if strings.Join(got, "|") != strings.Join(want, "|") {
				t.Errorf("%s: %q, want %q", name, got, want)
			}
		}
	}
	one := turn("one")
	ev("checkpoint", `{"n":2,"commit":"abc"}`)
	two := turn("two")
	same("one", "Checkpoint 2", "two")
	if it := c.Items()[0]; it.Seq != one {
		t.Errorf("the prompt's event is %d, want %d", it.Seq, one)
	}
	ev("checkpoint", `{"restored":2}`)
	ev("notice", fmt.Sprintf(`{"message":"Rewound to before: two","rewind":{"seq":%d,"restored":2}}`, two))
	same("one", "Rewound, files too")
	turn("three")
	same("one", "Rewound, files too", "three")
	// To before all of it, and an event of a call that is gone.
	ev("notice", fmt.Sprintf(`{"rewind":{"seq":%d}}`, one))
	ev("update", `{"update":{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed"}}`)
	if w := c.Window(); w[0].Text != "Rewound" {
		t.Errorf("after the whole: %+v", w)
	}
}
