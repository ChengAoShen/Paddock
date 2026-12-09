package gateway

import (
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// The routing log sends its reasons as codes beside the words, and the
// words are made from the codes: a client that knows the codes says the
// same in its own language (the Routing page's 原因 column showed the
// English words).
func TestRouteEntriesCarryReasonCodes(t *testing.T) {
	down := &sync.Map{}
	g, gw := newGateway(t, vendors(t, down))
	ask(t, gw.URL, "group/auto", nil, `[{"role":"user","content":"rename foo to bar"}]`)
	e := g.Routes()[0]
	if len(e.TierCodes) == 0 || signalsText(e.TierCodes) != e.TierReason {
		t.Errorf("tier codes %+v for %q", e.TierCodes, e.TierReason)
	}
	if len(e.ReasonCodes) != 1 || !reflect.DeepEqual(e.ReasonCodes[0], code(ReasonFirstBy, "smart")) || e.Reason != "first by smart" {
		t.Errorf("reason %q codes %+v", e.Reason, e.ReasonCodes)
	}
	dc := e.DecisionCode
	if dc == nil || dc.Group != "fast" || dc.Model != e.Upstream || dc.Account != e.Account || !reflect.DeepEqual(dc.Why, code(DecStrategy, "smart")) {
		t.Fatalf("decision code %+v", dc)
	}
	if decision(e.Tier, e.TierReason, dc) != e.Decision {
		t.Errorf("decision %q not made from its code", e.Decision)
	}

	// best with its strongest down: passed over, and a failover
	down.Store("key-big", true)
	ask(t, gw.URL, "group/best", nil, hi)
	e = g.Routes()[0]
	if e.DecisionCode == nil || e.DecisionCode.Why.Code != DecPassed || e.DecisionCode.Why.Args[0] != "claude-opus-5-5" ||
		e.ReasonCodes[0].Code != ReasonFailover || e.ReasonCodes[0].Args[0] != "1" {
		t.Errorf("failover entry %+v", e)
	}
	// on the wire
	b, _ := json.Marshal(e)
	for _, k := range []string{`"reason_codes":[{"code":"failover","args":["1"]}]`, `"decision_code":{"group":"best"`, `"why":{"code":"passed"`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("%s not in %s", k, b)
		}
	}
	// every signal and reason has words
	for _, c := range []string{SigBackgroundModel, SigBackground, SigEffort, SigContext, SigLongPrompt, SigVeryShortPrompt, SigShortPrompt,
		SigLongCode, SigImages, SigNoTools, SigTurns, SigHeavyWords, SigLightWord, SigNone} {
		if signalText(code(c, "x")) == c && c != SigImages {
			t.Errorf("signal %s has no words", c)
		}
	}
	for _, c := range []string{ReasonFailover, ReasonSticky, ReasonFirstBy, ReasonOthersResting, ReasonWaited, ReasonModelGone, ReasonNoProvider} {
		if reasonText(code(c, "x", "y")) == c {
			t.Errorf("reason %s has no words", c)
		}
	}
}
