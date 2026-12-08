package agentd

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// A rule body with a field a rule does not have (pattern, action, scope)
// is refused, naming the field and the valid ones: dropped, it would have
// been a rule matching every Bash call.
func TestRuleBodyRejectsUnknownFields(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/rules", strings.NewReader(`{"tool":"Bash","pattern":"ls*","action":"allow","scope":"global"}`))
	if _, ok := decodeRule(w, r); ok || w.Code != 400 {
		t.Fatalf("accepted: %v %d", ok, w.Code)
	}
	if b := w.Body.String(); !strings.Contains(b, `pattern`) || !strings.Contains(b, "command, dir, url") {
		t.Fatalf("the error does not name the field and the valid ones: %s", b)
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/v1/rules", strings.NewReader(`{"tool":"Bash","command":"ls*","decision":"allow"}`))
	if x, ok := decodeRule(w, r); !ok || x.Command != "ls*" {
		t.Fatalf("a valid rule was refused: %d %s", w.Code, w.Body)
	}
}
