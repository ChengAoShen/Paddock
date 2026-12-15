package team

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/store"
)

func TestProjectMemoryAndEventsHTTP(t *testing.T) {
	e := newEnv(t)
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git", "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	proj, err := e.h.db.ProjectFor(repo)
	if err != nil {
		t.Fatal(err)
	}

	// Empty memory initially
	res, err := e.h.ProjectMemory(proj.ID)
	if err != nil || res.Content != "" {
		t.Fatalf("initial memory: %+v %v", res, err)
	}
	// Save via HTTP PUT /v1/projects/{id}/memory
	req, _ := http.NewRequest(http.MethodPut, e.api.URL+"/v1/projects/"+proj.ID+"/memory",
		bytes.NewBufferString(`{"content":"# Decisions\n- Keep single source of truth\n"}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("PUT memory: %v %v", resp, err)
	}
	resp.Body.Close()

	// Verify file written and excluded in .git/info/exclude
	got, err := e.h.ProjectMemory(proj.ID)
	if err != nil || !strings.Contains(got.Content, "single source of truth") {
		t.Fatalf("read memory: %+v %v", got, err)
	}
	excl, err := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if err != nil || !strings.Contains(string(excl), ".paddock/MEMORY.md") {
		t.Fatalf("git exclude missing .paddock/MEMORY.md: %q %v", excl, err)
	}

	// Create and list Event via HTTP
	evBody, _ := json.Marshal(store.Deadline{
		ProjectID:  proj.ID,
		Title:      "Weekly demo",
		DeadlineAt: time.Now().UTC().Add(24 * time.Hour),
	})
	resp2, err := http.Post(e.api.URL+"/v1/events", "application/json", bytes.NewReader(evBody))
	if err != nil || resp2.StatusCode != 200 {
		t.Fatalf("POST /v1/events: %v %v", resp2, err)
	}
	var created store.Deadline
	_ = json.NewDecoder(resp2.Body).Decode(&created)
	resp2.Body.Close()
	if created.ID == "" || created.Title != "Weekly demo" {
		t.Fatalf("created event: %+v", created)
	}

	resp3, err := http.Get(e.api.URL + "/v1/events?project=" + proj.ID)
	if err != nil || resp3.StatusCode != 200 {
		t.Fatalf("GET /v1/events: %v %v", resp3, err)
	}
	var list []store.Deadline
	_ = json.NewDecoder(resp3.Body).Decode(&list)
	resp3.Body.Close()
	if len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("list events: %+v", list)
	}
}
