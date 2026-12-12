package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestLiveExternalImporter(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /paddock/import/external/scan", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(ExternalScanResult{Candidates: []ExternalCandidate{{ID: "one", Status: "new", Source: "Codex", KeyHint: "…1234"}}})
	})
	mux.HandleFunc("POST /paddock/import/external/apply", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !slices.Equal(body.IDs, []string{"one"}) {
			t.Errorf("apply selection: %v, %v", body, err)
		}
		_ = json.NewEncoder(w).Encode(ExternalApplyResult{Added: body.IDs})
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	changes := make(chan Change, 1)
	l := &Live{gateway: &Gateway{Base: server.URL}, subs: map[chan Change]struct{}{changes: {}}}
	ctx := context.Background()
	scan, err := l.ScanExternalConfigs(ctx)
	if err != nil || len(scan.Candidates) != 1 || scan.Candidates[0].KeyHint != "…1234" {
		t.Fatalf("scan: %+v %v", scan, err)
	}
	got, err := l.ApplyExternalConfigs(ctx, []string{"one"})
	if err != nil || !slices.Equal(got.Added, []string{"one"}) {
		t.Fatalf("apply: %+v %v", got, err)
	}
	select {
	case ch := <-changes:
		if ch.Kind != "workspace" {
			t.Fatalf("notification: %+v", ch)
		}
	default:
		t.Fatal("missing workspace notification")
	}
	old := httptest.NewServer(http.NotFoundHandler())
	defer old.Close()
	l.gateway.Base = old.URL
	if _, err := l.ScanExternalConfigs(ctx); !errors.Is(err, ErrOldHub) {
		t.Fatalf("old scan: %v", err)
	}
	if _, err := l.ApplyExternalConfigs(ctx, nil); !errors.Is(err, ErrOldHub) {
		t.Fatalf("old apply: %v", err)
	}
}
func TestMockExternalImporter(t *testing.T) {
	m := NewMock(false)
	defer m.Close()
	ctx := context.Background()
	scan, err := m.ScanExternalConfigs(ctx)
	if err != nil || len(scan.Candidates) != 2 {
		t.Fatalf("scan: %+v %v", scan, err)
	}
	fresh, existing := scan.Candidates[0], scan.Candidates[1]
	if fresh.Status != "new" || existing.Status != "exists" {
		t.Fatalf("scan: %+v", scan)
	}
	out, err := m.ApplyExternalConfigs(ctx, []string{existing.ID, fresh.ID, fresh.ID, "missing"})
	if err != nil || !slices.Equal(out.Added, []string{fresh.ID}) || !slices.Equal(out.Skipped, []string{existing.ID, fresh.ID, "missing"}) {
		t.Fatalf("apply: %+v %v", out, err)
	}
	scan, err = m.ScanExternalConfigs(ctx)
	if err != nil || scan.Candidates[0].Status != "exists" {
		t.Fatalf("second scan: %+v %v", scan, err)
	}
}
