package translate

import (
	"errors"
	"strings"
	"testing"
)

// A response.failed carries its error inside the response; the code and
// message reach the gateway, which tells an overflow or a used-up plan
// from a hiccup by them.
func TestResponsesStreamFailedKeepsItsError(t *testing.T) {
	err := DecodeResponsesStream(strings.NewReader(sse(
		`{"type":"response.created","response":{"id":"r1"}}`,
		`{"type":"response.failed","response":{"id":"r1","status":"failed","error":{"code":"context_length_exceeded","message":"Your input exceeds the context window of this model."}}}`)),
		"m", NewEmitter(&Accumulator{}))
	var ue *UpstreamError
	if !errors.As(err, &ue) || ue.Code != "context_length_exceeded" || !strings.Contains(ue.Message, "context window") {
		t.Fatalf("got %v", err)
	}
}
