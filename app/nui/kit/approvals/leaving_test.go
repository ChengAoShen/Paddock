package approvals

import (
	"paddock/app/nui"
	"testing"
	"time"

	"paddock/app/client"
)

// An answered card stays away while the workspace still lists it (the Hub
// has not answered yet), and is forgotten once it is gone: it no longer
// came back on the next frame as if the press were lost.
func TestAnsweredCardStaysAway(t *testing.T) {
	a := &nui.App{}
	pageStateOf(a).leaving.Set(map[string]time.Time{"a1": time.Now()})
	w := &client.Workspace{Approvals: []client.Approval{{ID: "a1"}, {ID: "a2"}}}
	forgetLeft(a, w)
	if got := Waiting(a, w, nil); len(got) != 1 || got[0].ID != "a2" {
		t.Fatalf("waiting %+v", got)
	}
	if !Leaving(a, "a1") {
		t.Fatal("forgotten while still listed")
	}
	w.Approvals = w.Approvals[1:]
	forgetLeft(a, w)
	if Leaving(a, "a1") {
		t.Error("kept after the workspace dropped it")
	}
}

// A mode request with no time asks until the task ends, as agentd grants
// it, not "for 0 min".
func TestModeAskWithoutTime(t *testing.T) {
	nui.SetLang("en")
	if got := modeAsk(client.Approval{Kind: "mode", Mode: "edits", Minutes: 30}); got != "Asks for "+modeLabel("edits")+" for 30 min" {
		t.Errorf("30 min: %q", got)
	}
	if got := modeAsk(client.Approval{Kind: "mode", Mode: "edits"}); got != "Asks for "+modeLabel("edits")+" until the task ends" {
		t.Errorf("no time: %q", got)
	}
	nui.SetLang("zh")
	defer nui.SetLang("en")
	if got := modeAsk(client.Approval{Kind: "mode", Mode: "edits"}); got != "申请 "+modeLabel("edits")+"，到任务结束" {
		t.Errorf("zh: %q", got)
	}
}
