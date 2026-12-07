package pricing

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestLookupSpellings(t *testing.T) {
	tb := New(nil, 0)
	for _, m := range []string{"claude-opus-5-5", "claude-opus-5.5", "copilot/claude-opus-5-5", "claude-opus-5-5[1m]", "Claude-Opus-5-5-20261101"} {
		p, ok := tb.Lookup(m)
		if !ok || p.Input != 4 {
			t.Errorf("%s: %+v %v", m, p, ok)
		}
	}
	// claude-opus-5 must not swallow claude-opus-5-5, nor a prefix match mid-word.
	if p, _ := tb.Lookup("claude-opus-5"); p.Input != 5 {
		t.Errorf("opus-5: %+v", p)
	}
	if _, ok := tb.Lookup("hy40"); ok {
		t.Error("hy4 matched hy40")
	}
	if _, ok := tb.Lookup("unknown-model"); ok {
		t.Error("unknown model priced")
	}
}

func TestCostCurrenciesAndCache(t *testing.T) {
	tb := New(map[string]Price{"my-model": {Currency: "CNY", Input: 7.2, Output: 14.4}}, 7.2)
	usd, ok := tb.Cost("my-model", Tokens{Input: 1e6, Output: 1e6, CacheRead: 1e6})
	// 7.2 + 14.4 + 0.72 (cache read defaults to a tenth) CNY = 3.1 USD
	if !ok || !near(usd, 3.1) {
		t.Fatalf("cost %v %v", usd, ok)
	}
	if !near(tb.CNY(usd), 22.32) {
		t.Fatalf("cny %v", tb.CNY(usd))
	}
	usd, _ = tb.Cost("claude-sonnet-5-5", Tokens{Input: 1000, Output: 1000, CacheRead: 10000, CacheWrite: 1000})
	want := (1000*2 + 1000*10 + 10000*0.1 + 1000*2.5) / 1e6
	if !near(usd, want) {
		t.Fatalf("sonnet %v want %v", usd, want)
	}
	// An override replaces a built-in price.
	tb = New(map[string]Price{"claude-opus-5-5": {Input: 1, Output: 1}}, 0)
	if usd, _ := tb.Cost("claude-opus-5-5", Tokens{Input: 1e6}); !near(usd, 1) {
		t.Fatalf("override %v", usd)
	}
}
