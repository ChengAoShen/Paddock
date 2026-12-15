package claudebridge

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"paddock/internal/translate"
)

// A run's folder carries the gateway's pid, and Close (the gateway
// stopping) ends the runs it keeps and removes their folders.
func TestCloseRemovesRunFolders(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		req := translate.MsgRequest{Model: "claude-haiku-5-5", Messages: []translate.Message{{Role: "user", Content: text("hi")}}}
		rep := b.Serve(context.Background(), Turn{Model: req.Model, Req: req})
		if rep.Status != 200 {
			t.Fatalf("status %d: %s", rep.Status, readAll(t, rep))
		}
		readAll(t, rep)
		b.mu.Lock()
		var tmps []string
		for r := range b.runs {
			tmps = append(tmps, r.tmp)
		}
		b.mu.Unlock()
		if len(tmps) != 1 {
			t.Fatalf("runs kept: %d", len(tmps))
		}
		if name := filepath.Base(tmps[0]); !strings.HasPrefix(name, tempPrefix+strconv.Itoa(os.Getpid())+"-") {
			t.Errorf("run folder %s carries no pid", name)
		}
		if _, err := os.Stat(tmps[0]); err != nil {
			t.Fatalf("the idle run's folder: %v", err)
		}
		b.Close()
		if _, err := os.Stat(tmps[0]); !os.IsNotExist(err) {
			t.Errorf("folder left after Close: %v", err)
		}
		b.mu.Lock()
		n := len(b.runs)
		b.mu.Unlock()
		if n != 0 {
			t.Errorf("%d runs left after Close", n)
		}
	})
}
