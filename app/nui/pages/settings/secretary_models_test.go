package settings

import (
	"encoding/json"
	"testing"

	"paddock/app/client"
)

// The Bot's model list is the new-conversation picker's for the chosen
// program (client.OwnModels), the pool's groups after it.
func TestSecretaryModelsAreTheProgramsOwn(t *testing.T) {
	w := &client.Workspace{
		Programs: []client.Program{{ID: "claude", Name: "Claude Code", Installed: true}, {ID: "codex", Name: "Codex", Installed: true}},
		Models:   []client.ModelInfo{{ID: "gpt-5"}, {ID: "group/best", Group: true}},
	}
	got := secretaryModels(w, "claude", "")
	own := client.OwnModels(w, "claude")
	if len(got) != len(own)+1 || got[len(got)-1].ID != "group/best" {
		t.Fatalf("claude: %+v, own %+v", got, own)
	}
	for _, m := range got {
		if m.ID == "gpt-5" {
			t.Errorf("another vendor's pool model %q offered", m.ID)
		}
	}
	// The program the Hub named by its display name counts as chosen.
	if p := secretaryProgram(w, "", "Codex"); p != "codex" {
		t.Errorf("program by name: %q", p)
	}
	if p := secretaryProgram(w, "claude", "Codex"); p != "claude" {
		t.Errorf("chosen program: %q", p)
	}
}

func TestSecretaryEffortJSON(t *testing.T) {
	b, _ := json.Marshal(client.SecretarySettings{Effort: "high"})
	var back client.SecretarySettings
	if err := json.Unmarshal(b, &back); err != nil || back.Effort != "high" {
		t.Fatalf("round trip: %v %+v", err, back)
	}
	if b, _ := json.Marshal(client.SecretarySettings{}); json.Valid(b) && string(b) != "" {
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if _, has := m["effort"]; has {
			t.Errorf("empty effort is sent: %s", b)
		}
	}
}
