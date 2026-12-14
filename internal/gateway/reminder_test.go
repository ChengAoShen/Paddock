package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
	"paddock/internal/translate"
)

// A system or developer message after the first reply stays where it was,
// as a user <system-reminder>, not added to the top-level system: the
// prompt's start, and its cache, stay the same (magpie's responses.go).
func TestLaterInstructionsStayInPlace(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(anthropicUp(t, &seen))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "an", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"k3"}}}})
	for name, req := range map[string][2]string{
		"responses": {"/v1/responses", `{"model":"an/k3","stream":true,"instructions":"base","input":[
			{"type":"message","role":"developer","content":[{"type":"input_text","text":"first"}]},
			{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},
			{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]},
			{"type":"message","role":"developer","content":[{"type":"input_text","text":"mode changed"}]},
			{"type":"message","role":"user","content":[{"type":"input_text","text":"go"}]}]}`},
		"chat": {"/v1/chat/completions", `{"model":"an/k3","stream":true,"messages":[
			{"role":"system","content":"base"},{"role":"developer","content":"first"},
			{"role":"user","content":"hi"},{"role":"assistant","content":"hello"},
			{"role":"system","content":"mode changed"},{"role":"user","content":"go"}]}`},
	} {
		if code, body := post(t, gw.URL+req[0], req[1]); code != 200 {
			t.Fatalf("%s: status %d: %s", name, code, body)
		}
		var m translate.MsgRequest
		json.Unmarshal([]byte(seen.Load().(string)), &m)
		if len(m.System) != 2 || m.System[0].Text != "base" || m.System[1].Text != "first" {
			t.Errorf("%s: system %+v", name, m.System)
		}
		if len(m.Messages) != 3 || m.Messages[2].Role != "user" || len(m.Messages[2].Content) != 2 ||
			m.Messages[2].Content[0].Text != "<system-reminder>\nmode changed\n</system-reminder>" || m.Messages[2].Content[1].Text != "go" {
			t.Errorf("%s: messages %+v", name, m.Messages)
		}
	}
}
