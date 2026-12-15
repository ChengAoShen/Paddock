package browser

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A store install pairs with a code Paddock shows: the code gives the
// bridge's address and the token once; a wrong one, a used one, an old
// one or one from a web page does not; five wrong tries end it.
func TestPairCode(t *testing.T) {
	eb, _, tok := startPanel(t)
	b := eb.b
	code, exp, err := b.NewPairCode(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(code, strings.Split(code, "-")[0]+"-") || len(strings.Split(code, "-")) != 3 || exp.Before(time.Now().Add(9*time.Minute)) {
		t.Fatalf("code %q expires %v", code, exp)
	}
	pair := func(c, origin string) (int, string) {
		body, _ := json.Marshal(map[string]string{"code": c})
		return doPanel(t, eb, panelReq{method: http.MethodPost, path: "/ext/pair", body: string(body), origin: origin})
	}
	// From a web page: refused before the code is looked at.
	if st, _ := pair(code, "https://evil.example"); st != http.StatusForbidden {
		t.Fatalf("web page: %d", st)
	}
	if st, _ := pair("0000-0000", extOrigin); st != http.StatusForbidden {
		t.Fatalf("wrong code: %d", st)
	}
	// Typed loosely: lower case, without the port, O for 0.
	letters := strings.ToLower(strings.Join(strings.Split(code, "-")[1:], " "))
	letters = strings.ReplaceAll(letters, "0", "o")
	st, out := pair(letters, extOrigin)
	if st != http.StatusOK {
		t.Fatalf("right code: %d %s", st, out)
	}
	var got struct{ BridgeURL, Token string }
	_ = json.Unmarshal([]byte(out), &struct {
		BridgeURL *string `json:"bridgeUrl"`
		Token     *string `json:"token"`
	}{&got.BridgeURL, &got.Token})
	if got.Token != tok || got.BridgeURL != eb.ExtWSURL() {
		t.Fatalf("paired %+v", got)
	}
	if st, _ := pair(code, extOrigin); st != http.StatusForbidden {
		t.Fatalf("used twice: %d", st)
	}

	// Expired.
	code, _, _ = b.NewPairCode(time.Now().Add(-PairTTL - time.Minute))
	if st, _ := pair(code, extOrigin); st != http.StatusForbidden {
		t.Fatalf("expired: %d", st)
	}
	// Five wrong tries end it.
	code, _, _ = b.NewPairCode(time.Now())
	for range pairTries {
		pair("ZZZZ-ZZZZ", extOrigin)
	}
	if st, _ := pair(code, extOrigin); st != http.StatusForbidden {
		t.Fatalf("after five wrong tries: %d", st)
	}
}
