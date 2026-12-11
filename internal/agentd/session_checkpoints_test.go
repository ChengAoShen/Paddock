package agentd

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"paddock/internal/worktree"
)

func TestRewindPreviewAPI(t *testing.T) {
	m := newManager(t)
	dir := gitRepo(t)
	session, err := m.Create(context.Background(), CreateRequest{Agent: "fake", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := worktree.Snapshot(dir, session.ID, "before"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	handler := m.Handler()
	for _, tc := range []struct {
		id, query string
		status    int
	}{
		{session.ID, "?n=1", 200}, {session.ID, "", 400}, {session.ID, "?n=no", 400}, {session.ID, "?n=0", 400}, {session.ID, "?n=2", 404}, {"missing", "?n=1", 404},
	} {
		url := "/v1/sessions/" + tc.id + "/rewind/preview" + tc.query
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "http://localhost"+url, nil)
		req.RemoteAddr = "127.0.0.1:1234"
		handler.ServeHTTP(rr, req)
		if rr.Code != tc.status {
			t.Fatalf("%s: %d %s", url, rr.Code, rr.Body)
		}
		if rr.Code == 200 {
			var out worktree.RewindPreview
			if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || out.Checkpoint != 1 || len(out.Files) != 1 || out.Files[0].Status != "deleted" {
				t.Fatalf("unexpected preview %s: %v", rr.Body, err)
			}
		}
	}
}
