package translate

import (
	"encoding/json"
	"strings"
	"testing"
)

const toolImageTurn = `{"model":"m","max_tokens":100,"messages":[
	{"role":"user","content":"look"},
	{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Read","input":{"file_path":"a.png"}}]},
	{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":[
		{"type":"text","text":"the file"},
		{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}]}]}]}`

// An image a tool returned reaches a Responses or Chat upstream as an
// image, not the word "[image]".
func TestToolResultImagesGoAsImages(t *testing.T) {
	var m MsgRequest
	if err := json.Unmarshal([]byte(toolImageTurn), &m); err != nil {
		t.Fatal(err)
	}
	r, _ := json.Marshal(MessagesToResponses(m))
	if !strings.Contains(string(r), `"output":[{"type":"input_text","text":"the file`) || !strings.Contains(string(r), `"type":"input_image","image_url":"data:image/png;base64,iVBORw0KGgo="`) {
		t.Errorf("responses: %s", r)
	}
	c, _ := json.Marshal(MessagesToChat(m))
	tool := strings.Index(string(c), `"role":"tool"`)
	img := strings.Index(string(c), `"url":"data:image/png;base64,iVBORw0KGgo="`)
	if tool < 0 || img < tool {
		t.Errorf("chat: %s", c)
	}
}
