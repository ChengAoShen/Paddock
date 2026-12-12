package boardtest

import (
	"fmt"
	"testing"

	"paddock/app/nui/pages/board/graph"
)

// The board's right column folds to a narrow edge on the person's click
// (never by itself): the edge counts the approvals waiting and opens the
// column on a click; the canvas takes the room; the choice is kept.
func TestAsideFold(t *testing.T) {
	tt, a := board(t, 1440, 900, "en", "/board")
	const (
		fold = "Fold approvals and team messages"
		show = "Show approvals and team messages"
	)
	open, ok := tt.Find("Approvals and team messages")
	if !ok {
		t.Fatal("no right column")
	}
	if tt.HasText(show) {
		t.Fatal("folded by itself")
	}
	w0 := graph.Debug(a).Root.W
	if err := tt.Click(fold); err != nil {
		t.Fatal(err)
	}
	steps(tt, 10)
	edge, ok := tt.Find(show)
	if !ok {
		t.Fatalf("no folded edge: %q", tt.Texts())
	}
	if edge.W > 60 || edge.W >= open.W {
		t.Errorf("folded edge %v wide (the column was %v)", edge.W, open.W)
	}
	if tt.HasText("Remembered approvals") {
		t.Error("the column's content still shows folded")
	}
	if !tt.HasText("8") {
		t.Errorf("the edge shows no count of approvals: %q", tt.Texts())
	}
	if w := graph.Debug(a).Root.W; w < w0+open.W-edge.W-2 {
		t.Errorf("the canvas %v wide folded, %v open: it did not take the room", w, w0)
	}
	var kept struct {
		Folded bool `json:"aside_folded"`
	}
	if !a.LoadPref("board", &kept) || !kept.Folded {
		t.Error("the fold is not kept")
	}
	steps(tt, 40) // time passes, the sample changes: it stays folded
	if !tt.HasText(show) {
		t.Error("it opened by itself")
	}
	if err := tt.Click(show); err != nil {
		t.Fatal(err)
	}
	steps(tt, 10)
	if !tt.HasText("Remembered approvals") || tt.HasText(show) {
		t.Errorf("a click on the edge did not open the column: %q", tt.Texts())
	}
	kept.Folded = false
	if !a.LoadPref("board", &kept) || kept.Folded {
		t.Error("the opening is not kept")
	}
}

// Pictures of the right column open, folded with approvals waiting, and
// folded with none (zh, wide and narrow).
func TestAsideFoldShots(t *testing.T) {
	if testing.Short() {
		t.Skip("pictures")
	}
	for _, sz := range [][2]int{{1440, 900}, {1180, 800}} {
		tt, _ := board(t, sz[0], sz[1], "zh", "/board")
		shot(t, tt, fmt.Sprintf("aside-open-%d", sz[0]))
		click := func(s string) {
			t.Helper()
			if err := tt.Click(s); err != nil {
				t.Fatal(err)
			}
			steps(tt, 10)
		}
		click("收起审批和团队消息")
		shot(t, tt, fmt.Sprintf("aside-folded-count-%d", sz[0]))
		// None waiting: open, answer them all, fold again.
		click("展开审批和团队消息")
		for range 30 {
			if tt.Click("全部拒绝") != nil && tt.Click("拒绝") != nil {
				break
			}
			steps(tt, 3)
		}
		steps(tt, 10)
		click("收起审批和团队消息")
		shot(t, tt, fmt.Sprintf("aside-folded-none-%d", sz[0]))
		click("展开审批和团队消息")
	}
}
