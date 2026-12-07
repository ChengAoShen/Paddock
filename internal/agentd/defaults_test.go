package agentd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDefaults(t *testing.T) {
	m := newManager(t)
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	req, _ := http.NewRequest("PUT", srv.URL+"/v1/defaults/fake", strings.NewReader(`{"model":"fake-large","mode":"plan","effort":"high","direct":true}`))
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("put: %v %v", err, res.Status)
	}
	res.Body.Close()
	var agents []Agent
	res, _ = http.Get(srv.URL + "/v1/agents")
	json.NewDecoder(res.Body).Decode(&agents)
	res.Body.Close()
	if len(agents) != 1 || agents[0].Defaults == nil || agents[0].Defaults.Model != "fake-large" {
		t.Fatalf("agents %+v", agents)
	}
	meta, err := m.Create(context.Background(), CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if meta.Model != "fake-large" || meta.PermissionMode != "plan" || meta.Effort != "high" || meta.Gateway {
		t.Fatalf("defaults not applied: %+v", meta)
	}
	meta, _ = m.Create(context.Background(), CreateRequest{Agent: "fake", Dir: t.TempDir(), Model: "fake-small"})
	if meta.Model != "fake-small" {
		t.Fatalf("an explicit model must win: %+v", meta)
	}
	var d map[string]map[string]any
	res, _ = http.Get(srv.URL + "/v1/defaults")
	json.NewDecoder(res.Body).Decode(&d)
	res.Body.Close()
	if d["fake"]["effort"] != "high" {
		t.Fatalf("defaults %+v", d)
	}
}
