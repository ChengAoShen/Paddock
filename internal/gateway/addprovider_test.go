package gateway

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/config"
	"paddock/internal/providers"
)

// A preset with a key joins the running gateway and gateway.json.
func TestAddProvider(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.json")
	os.WriteFile(path, []byte(`{"listen":"127.0.0.1:1","providers":[{"id":"x","kind":"anthropic","base_url":"http://x","keys":["k"],"models":["m"]}]}`), 0o600)
	old := SettingsPath
	SettingsPath = func() string { return path }
	defer func() { SettingsPath = old }()
	f := false
	g, errs := New(&config.Config{Discover: &f}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	s := httptest.NewServer(g.Handler())
	defer s.Close()

	res, err := http.Get(s.URL + "/paddock/presets")
	if err != nil {
		t.Fatal(err)
	}
	var ps []providers.Preset
	json.NewDecoder(res.Body).Decode(&ps)
	res.Body.Close()
	var pick *providers.Preset
	for i := range ps {
		if ps[i].Subscription {
			t.Fatalf("subscription preset listed: %s", ps[i].ID)
		}
		if !ps[i].NoKey && pick == nil {
			pick = &ps[i]
		}
	}
	if pick == nil {
		t.Fatal("no keyed preset")
	}
	post := func(body string) (int, string) {
		res, err := http.Post(s.URL+"/paddock/providers", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if c, _ := post(`{"preset":"` + pick.ID + `"}`); c != 400 {
		t.Fatalf("no key: %d", c)
	}
	c, b := post(`{"preset":"` + pick.ID + `","key":"sk-test"}`)
	if c != 200 {
		t.Fatalf("%d %s", c, b)
	}
	var out struct{ ID string }
	json.Unmarshal([]byte(b), &out)
	if g.provider(out.ID) == nil {
		t.Fatalf("%s not in the running gateway", out.ID)
	}
	// Twice gets a second id.
	_, b2 := post(`{"preset":"` + pick.ID + `","key":"sk-2"}`)
	if !strings.Contains(b2, out.ID+"-2") {
		t.Fatalf("second: %s", b2)
	}
	// Its key changes; then it goes.
	req, _ := http.NewRequest("PUT", s.URL+"/paddock/providers/"+out.ID, strings.NewReader(`{"key":"sk-new"}`))
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 200 {
		t.Fatalf("put key: %v %v", err, res.Status)
	}
	if st := g.Snapshot(); !func() bool {
		for _, p := range st.Providers {
			if p.ID == out.ID {
				return p.Editable
			}
		}
		return false
	}() {
		t.Fatal("added provider not editable")
	}
	req, _ = http.NewRequest("DELETE", s.URL+"/paddock/providers/"+out.ID+"-2", nil)
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 200 {
		t.Fatalf("delete: %v %v", err, res.Status)
	}
	if g.provider(out.ID+"-2") != nil {
		t.Fatal("still running")
	}
	req, _ = http.NewRequest("DELETE", s.URL+"/paddock/providers/x", nil)
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 404 {
		t.Fatalf("a provider not added in the app is not removable here: %v", res.Status)
	}
	raw, _ := os.ReadFile(path)
	var file struct {
		Listen    string
		Providers []config.Provider
	}
	json.Unmarshal(raw, &file)
	if file.Listen != "127.0.0.1:1" || len(file.Providers) != 2 || file.Providers[1].Preset != pick.ID || file.Providers[1].Keys[0] != "sk-new" {
		t.Fatalf("gateway.json: %s", raw)
	}
}

// Who added, re-keyed or removed a provider is in the log, by device
// when a paired one asked; the key is in no answer and no log line.
func TestProviderChangesLoggedKeyNeverShown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.json")
	old := SettingsPath
	SettingsPath = func() string { return path }
	defer func() { SettingsPath = old }()
	f := false
	var logs strings.Builder
	g, errs := New(&config.Config{Discover: &f}, slog.New(slog.NewTextHandler(&logs, nil)))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	s := httptest.NewServer(g.Handler())
	defer s.Close()
	const key, key2 = "sk-test-SECRETSECRET-1234", "sk-test-OTHERSECRET-9876"
	var answers strings.Builder
	do := func(method, p, body string, device bool) string {
		req, _ := http.NewRequest(method, s.URL+p, strings.NewReader(body))
		if device {
			req.Header.Set("X-Paddock-Device", "DEV1")
			req.Header.Set("X-Paddock-Device-Name", "Desk+Mac")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		answers.Write(b)
		if res.StatusCode != 200 {
			t.Fatalf("%s %s: %d %s", method, p, res.StatusCode, b)
		}
		return string(b)
	}
	var out struct{ ID string }
	json.Unmarshal([]byte(do("POST", "/paddock/providers", `{"preset":"deepseek","plan":"api","key":"`+key+`"}`, true)), &out)
	do("GET", "/paddock/status", "", true)
	do("PUT", "/paddock/providers/"+out.ID, `{"key":"`+key2+`"}`, true)
	if st := do("GET", "/paddock/status", "", true); !strings.Contains(st, "…9876") {
		t.Fatalf("the key shows as its last 4: %s", st)
	}
	do("GET", "/paddock/routes", "", true)
	do("DELETE", "/paddock/providers/"+out.ID, "", false)
	for _, secret := range []string{key, key2, "SECRET"} {
		if strings.Contains(answers.String(), secret) || strings.Contains(logs.String(), secret) {
			t.Fatalf("%q shown:\nanswers %s\nlog %s", secret, answers.String(), logs.String())
		}
	}
	for _, want := range []string{
		`msg="provider added" id=` + out.ID + ` name=DeepSeek plan=api by="device DEV1 (Desk Mac)"`,
		`msg="provider key replaced" id=` + out.ID + ` by="device DEV1 (Desk Mac)"`,
		`msg="provider removed" id=` + out.ID + ` by="this machine"`,
	} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log lacks %s:\n%s", want, logs.String())
		}
	}
}
