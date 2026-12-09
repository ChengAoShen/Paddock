package pool

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

// Anthropic's rejected unified window says when it renews: a 429 with it
// is the plan used up until then, read from headers as Go keys them
// (canonical: "Anthropic-Ratelimit-Unified-Reset").
func TestClassifyUnifiedReset(t *testing.T) {
	reset := time.Now().Add(3 * time.Hour).Truncate(time.Second)
	h := http.Header{}
	h.Set("anthropic-ratelimit-unified-status", "rejected")
	h.Set("anthropic-ratelimit-unified-reset", strconv.FormatInt(reset.Unix(), 10))
	f, at := Classify(429, h, []byte(`{"type":"error","error":{"type":"rate_limit_error","message":"limited"}}`))
	if f != FailQuota || !at.Equal(reset) {
		t.Fatalf("%v until %v, want quota until %v", f, at, reset)
	}
}
