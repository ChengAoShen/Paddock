package secretary

import "testing"

// The Bot's reasoning effort chosen in Settings reaches the conversation
// the Hub creates for it.
func TestSecretaryEffortReachesTheSession(t *testing.T) {
	e := newEnv(t)
	st := e.enableSecretary(t, SecretarySettings{Effort: "low"})
	if st.Effort != "low" {
		t.Fatalf("state effort %q", st.Effort)
	}
	meta, err := e.m.Session(st.Session)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Effort != "low" {
		t.Fatalf("session effort %q, want low (%+v)", meta.Effort, meta)
	}
}
