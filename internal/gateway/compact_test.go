package gateway

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
	"paddock/internal/translate"
)

func TestResponsesCompactionRoundTrip(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(anthropicUp(t, &seen))
	defer up.Close()
	gw := newGW(t, &config.Config{
		Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"m"}}},
		Groups:    []config.Group{{ID: "coding", Models: []string{"a/m"}}},
	})
	status, body := post(t, gw.URL+"/v1/responses", `{"model":"group/coding","stream":true,"tools":[{"type":"function","name":"unwanted"}],"input":[{"type":"message","role":"user","content":"original task"},{"type":"compaction_trigger"}]}`)
	if status != 200 {
		t.Fatalf("compact returned %d: %s", status, body)
	}
	if raw := seen.Load().(string); !strings.Contains(raw, compactPrompt) || !strings.Contains(raw, "original task") || strings.Contains(raw, "unwanted") {
		t.Fatalf("upstream compaction ask: %s", raw)
	}
	var item translate.RespItem
	var done, outputs int
	events := translate.NewSSEReader(strings.NewReader(body))
	for {
		event, err := events.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch event.Event {
		case "response.output_item.done":
			var out struct {
				Item translate.RespItem `json:"item"`
			}
			if err := json.Unmarshal(event.Data, &out); err != nil {
				t.Fatal(err)
			}
			item = out.Item
			outputs++
		case "response.completed":
			var completed struct {
				Response translate.RespObject `json:"response"`
			}
			if err := json.Unmarshal(event.Data, &completed); err != nil {
				t.Fatal(err)
			}
			if out := completed.Response.Output; len(out) != 1 || out[0].Type != "compaction" || out[0].EncryptedContent != item.EncryptedContent {
				t.Fatalf("unexpected completed output: %s", event.Data)
			}
			done++
		}
	}
	if outputs != 1 || done != 1 || item.Type != "compaction" || item.EncryptedContent == "" {
		t.Fatalf("unexpected compaction stream: %s", body)
	}
	checkpoint, _ := json.Marshal(item)
	status, body = post(t, gw.URL+"/v1/responses", `{"model":"group/coding","input":[`+string(checkpoint)+`,{"type":"message","role":"user","content":"continue"}]}`)
	if raw := seen.Load().(string); status != 200 || !strings.Contains(raw, "Hello world") || strings.Contains(raw, checkpointPrefix) {
		t.Fatalf("replay returned %d: %s, upstream ask: %s", status, body, raw)
	}
}
