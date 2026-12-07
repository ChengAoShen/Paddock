package masking

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

const (
	antKey = "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"
	ghTok  = "ghp_abcdefghijklmnopqrstuvwxyz0123456789AB"
	pem    = "-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA\n-----END RSA PRIVATE KEY-----"
)

func TestMaskAndRestore(t *testing.T) {
	m := New([]byte(strings.Repeat("k", 32)), Options{Emails: true, Words: []string{"Nightjar"}})
	req := map[string]any{
		"model": "sk-ant-not-masked-because-model-field-xxxxxxxx",
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": "key " + antKey + " token " + ghTok + " mail bob@example.com project Nightjar\n" + pem},
			map[string]any{"type": "image", "source": map[string]any{"type": "base64", "data": "AIza" + strings.Repeat("A", 40)}},
			map[string]any{"type": "text", "text": "curl -H 'Authorization: Bearer abcdefghijklmnopqrstuvwxyz012345' postgres://u:hunter22@db/x"},
		}}},
	}
	body, _ := json.Marshal(req)
	out, kinds, err := m.MaskJSON(body)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, secret := range []string{antKey, ghTok, "bob@example.com", "Nightjar", "BEGIN RSA", "abcdefghijklmnopqrstuvwxyz012345", "hunter22"} {
		if strings.Contains(s, secret) {
			t.Errorf("%q leaked: %s", secret, s)
		}
	}
	if !strings.Contains(s, `"model":"sk-ant-not-masked`) || !strings.Contains(s, "AIza"+strings.Repeat("A", 40)) {
		t.Errorf("opaque fields changed: %s", s)
	}
	want := map[string]int{"API_KEY": 1, "GITHUB_TOKEN": 1, "EMAIL": 1, "WORD": 1, "PRIVATE_KEY": 1, "TOKEN": 1, "PASSWORD": 1}
	for k, n := range want {
		if kinds[k] != n {
			t.Errorf("kind %s: %d want %d (all %v)", k, kinds[k], n, kinds)
		}
	}
	// Deterministic: the same value gets the same placeholder.
	again, _, _ := m.MaskJSON(body)
	if string(again) != s {
		t.Error("masking is not deterministic")
	}
	// Restore every placeholder in the vendor's echo.
	var back map[string]any
	_ = json.Unmarshal(out, &back)
	text := back["messages"].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if got := m.Restore(text, false); !strings.Contains(got, antKey) || !strings.Contains(got, pem) {
		t.Errorf("restore: %q", got)
	}
	// In JSON text, the private key's newlines come back escaped.
	if got := m.Restore(text, true); !strings.Contains(got, `-----BEGIN RSA PRIVATE KEY-----\nMIIE`) {
		t.Errorf("json restore: %q", got)
	}
	rec := m.Record()
	if rec.Requests != 2 || rec.Found["API_KEY"] != 2 || len(rec.Recent) != 2 || rec.Restored == 0 {
		t.Errorf("record %+v", rec)
	}
	if b, _ := json.Marshal(rec); strings.Contains(string(b), antKey) || strings.Contains(string(b), "{{") {
		t.Errorf("record holds a value or placeholder: %s", b)
	}
}

func TestNothingToMaskLeavesBody(t *testing.T) {
	m := New(nil, Options{})
	body := []byte(`{"b":1,  "a":"plain <text>"}`)
	out, kinds, err := m.MaskJSON(body)
	if err != nil || string(out) != string(body) || len(kinds) != 0 {
		t.Fatalf("%s %v %v", out, kinds, err)
	}
}

func TestStreamHoldsSplitPlaceholder(t *testing.T) {
	m := New(nil, Options{})
	out, _, _ := m.MaskJSON([]byte(`{"t":"` + antKey + `"}`))
	var v map[string]string
	_ = json.Unmarshal(out, &v)
	ph := v["t"]
	st := m.NewStream()
	var got strings.Builder
	// Split the placeholder at every position across two deltas.
	for cut := 1; cut < len(ph); cut++ {
		got.Reset()
		got.WriteString(st.Delta(0, "use "+ph[:cut], false))
		got.WriteString(st.Delta(0, ph[cut:]+" {{.Go}} x{", false))
		got.WriteString(st.Flush(0, false))
		if got.String() != "use "+antKey+" {{.Go}} x{" {
			t.Fatalf("cut %d: %q", cut, got.String())
		}
	}
	// Another block's pending text is kept apart.
	if s := st.Delta(1, "{{", false) + st.Delta(2, "a", false); s != "a" {
		t.Fatalf("blocks mixed: %q", s)
	}
}

func TestLoadKeyPersists(t *testing.T) {
	p := filepath.Join(t.TempDir(), "mask.key")
	k1, err := LoadKey(p)
	if err != nil {
		t.Fatal(err)
	}
	k2, _ := LoadKey(p)
	if string(k1) != string(k2) || len(k1) != 32 {
		t.Fatal("key not kept")
	}
}
