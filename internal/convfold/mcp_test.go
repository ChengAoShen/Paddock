package convfold

import (
	"encoding/json"
	"testing"
	"time"
)

// A program started again on changed MCP servers is one quiet line, in
// the page's language.
func TestMCPNotice(t *testing.T) {
	data, _ := json.Marshal(map[string]any{"message": "MCP servers updated: excalidraw added", "note": "mcp",
		"mcp": map[string]any{"added": []string{"excalidraw"}}})
	two, _ := json.Marshal(map[string]any{"note": "mcp",
		"mcp": map[string]any{"added": []string{"a", "b"}, "removed": []string{"c"}}})
	for _, tc := range []struct {
		lang string
		data json.RawMessage
		want string
	}{
		{"en", data, "MCP servers updated: excalidraw added"},
		{"zh", data, "MCP 服务器已更新：新增 excalidraw"},
		{"en", two, "MCP servers updated: a, b added; c removed"},
		{"zh", two, "MCP 服务器已更新：新增 a、b；移除 c"},
	} {
		c := New(Translator(tc.lang))
		c.Apply(AgentdEvent{Seq: 1, Time: time.Now(), Kind: "notice", Data: tc.data}, nil)
		items := c.Items()
		if len(items) != 1 || items[0].Text != tc.want || items[0].Note == nil || items[0].Note.Kind != "mcp" || items[0].Note.Title != tc.want {
			t.Errorf("%s: %+v, want %q", tc.lang, items, tc.want)
		}
	}
}
