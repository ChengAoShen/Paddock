package routing

import (
	"strings"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// Every column starts right under its heading, however short: no empty
// band above the shorter ones.
func TestFlowColumnsTopAligned(t *testing.T) {
	var g client.FlowGraph
	g.Cols[client.ColAsk] = []client.FlowNode{{ID: "a:1"}}
	g.Cols[client.ColRoute] = []client.FlowNode{{ID: "r:1"}, {ID: "r:2"}}
	for i := range 6 {
		g.Cols[client.ColAccount] = append(g.Cols[client.ColAccount], client.FlowNode{ID: "c:" + string(rune('a'+i))})
	}
	at, _, _ := flowLayout(&g, 1100)
	for _, id := range []string{"a:1", "r:1", "c:a"} {
		if at[id].y != flowPadY {
			t.Errorf("%s starts at %v, want %v", id, at[id].y, float32(flowPadY))
		}
	}
	if at["r:2"].y != flowPadY+nodeH+nodeGap {
		t.Errorf("second row at %v", at["r:2"].y)
	}
}

// A used-up window is said once: the red line, no bar of it as well.
func TestUsedUpWindowOnce(t *testing.T) {
	nui.SetLang("en")
	now := time.Now()
	for _, tc := range []struct {
		name      string
		windows   []client.QuotaWindow
		bars      []string // window names drawn as bars
		noBarsFor string
	}{
		{"only week", []client.QuotaWindow{{Kind: "week", UsedPercent: 100, ResetAt: now.Add(40 * time.Hour)}}, nil, "This week"},
		{"5h used, week left", []client.QuotaWindow{{Kind: "5h", UsedPercent: 100, ResetAt: now.Add(time.Hour)}, {Kind: "week", UsedPercent: 40}}, []string{"This week"}, "5 hours"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := client.Account{Windows: tc.windows, RestUntil: now.Add(time.Hour)}
			tt := nuitest.Window(t, func() { quotaOf(&a, false).draw() }, 220, 120)
			nuitest.Settle(tt)
			used, bar := 0, 0
			for _, s := range tt.Texts() {
				switch {
				case strings.HasPrefix(s, tc.noBarsFor+" · Used up"):
					used++
				case s == tc.noBarsFor:
					bar++
				}
			}
			if used == 0 || bar != 0 {
				t.Fatalf("%s: red line %d, bar %d in %q", tc.noBarsFor, used, bar, tt.Texts())
			}
			for _, b := range tc.bars {
				if !tt.HasText(b) {
					t.Errorf("bar %q missing: %q", b, tt.Texts())
				}
			}
		})
	}
}
