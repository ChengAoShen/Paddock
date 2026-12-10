package providers

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"strconv"
)

// /wham/usage tells the credits a ChatGPT account holds; with some left,
// a used-up window holds it back no more.
func TestCodexUsageCredits(t *testing.T) {
	a := &Account{}
	reset := time.Now().Add(48 * time.Hour).Unix()
	body := `{"plan_type":"plus","credits":{"has_credits":true,"unlimited":false,"balance":"350"},
		"rate_limit":{"secondary_window":{"used_percent":100,"limit_window_seconds":2592000,"reset_at":` + itoa(reset) + `}}}`
	if err := applyCodexUsage(a, strings.NewReader(body)); err != nil {
		t.Fatal(err)
	}
	c, ok := a.State.Credits()
	if !ok || !c.On || c.Balance != 350 {
		t.Fatalf("credits %+v %v", c, ok)
	}
	if spent, _ := a.State.Spent("gpt-5.5"); spent {
		t.Error("credits left: spent")
	}
	// a number for the balance, and none left
	if err := applyCodexUsage(a, strings.NewReader(`{"credits":{"has_credits":true,"balance":0}}`)); err != nil {
		t.Fatal(err)
	}
	if c, _ := a.State.Credits(); c.On || !c.Told {
		t.Errorf("balance 0: %+v", c)
	}
	if spent, _ := a.State.Spent("gpt-5.5"); !spent {
		t.Error("no credits: not spent")
	}
}

// Each reply's x-codex-credits-* headers tell them too.
func TestCodexHeaderCredits(t *testing.T) {
	h := http.Header{}
	if _, ok := codexHeaderCredits(h); ok {
		t.Error("nothing said: read")
	}
	h.Set("x-codex-credits-has-credits", "True")
	h.Set("x-codex-credits-unlimited", "0")
	h.Set("x-codex-credits-balance", "12.5")
	c, ok := codexHeaderCredits(h)
	if !ok || !c.On || c.Balance != 12.5 {
		t.Errorf("%+v %v", c, ok)
	}
	h.Set("x-codex-active-limit", "codex_image")
	if _, ok := codexHeaderCredits(h); ok {
		t.Error("the image allowance's headers read as the account's")
	}
	p := &CodexProvider{}
	a := &Account{}
	h.Del("x-codex-active-limit")
	p.Observe(a, &http.Response{Header: h})
	if c, ok := a.State.Credits(); !ok || !c.On {
		t.Errorf("Observe: %+v %v", c, ok)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
