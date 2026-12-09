package routing

import (
	"strings"
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Why column says the gateway's reasons in the UI language from the
// codes beside its words (it showed "light: short prompt → …" in English
// in the Chinese UI), and an entry without codes as its words came.
func TestWhySaidFromCodes(t *testing.T) {
	heavy := client.RouteEntry{Tier: "heavy", TierReason: `effort high, "refactor"`, Reason: "first by smart",
		Decision:    `heavy: effort high, "refactor" → claude-opus-5-5 on Claude Max, its quota renews soonest`,
		TierCodes:   []client.ReasonCode{{Code: "effort", Args: []string{"high"}}, {Code: "heavy_words", Args: []string{"refactor", "why"}}},
		ReasonCodes: []client.ReasonCode{{Code: "first_by", Args: []string{"smart"}}},
		DecisionCode: &client.DecisionCode{Group: "best", Model: "claude-opus-5-5", Account: "Claude Max",
			Why: client.ReasonCode{Code: "strategy", Args: []string{"smart"}}}}
	gone := client.RouteEntry{Reason: "fb no longer has sol: left out of its models, the request goes on to the next",
		ReasonCodes: []client.ReasonCode{{Code: "model_gone", Args: []string{"fb", "sol"}}}}
	old := client.RouteEntry{Reason: "fb/x (…1234): upstream says no"}
	cases := []struct {
		lang string
		e    client.RouteEntry
		want string
	}{
		{"zh", heavy, "重度档：推理强度高，提到“refactor”、“why” → Claude Max 上的 claude-opus-5-5，它的额度最先重置"},
		{"en", heavy, `Heavy tier: effort high, says “refactor”, “why” → claude-opus-5-5 on Claude Max, its quota renews soonest`},
		{"zh", gone, "fb 已没有 sol，已从它的模型里去掉"},
		{"zh", old, "fb/x (…1234): upstream says no"},
	}
	for _, c := range cases {
		nui.SetLang(c.lang)
		if got := whyOf(c.e); got != c.want {
			t.Errorf("%s: %q\nwant %q", c.lang, got, c.want)
		}
	}
	nui.SetLang("zh")
	defer nui.SetLang("en")
	if got := tierWhy(heavy); strings.Contains(got, "effort high") {
		t.Errorf("tier tooltip in English: %q", got)
	}
}
