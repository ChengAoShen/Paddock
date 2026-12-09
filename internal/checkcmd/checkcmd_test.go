package checkcmd

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh commands")
	}
	ctx := context.Background()
	dir := t.TempDir()
	ok, sum, err := Check(ctx, dir, "true", time.Minute)
	if err != nil || !ok || sum != "`true` passed" {
		t.Fatalf("true: %v %q %v", ok, sum, err)
	}
	ok, sum, err = Check(ctx, dir, "echo broken; exit 3", time.Minute)
	if err != nil || ok || !strings.Contains(sum, "exited 3") || !strings.Contains(sum, "broken") {
		t.Fatalf("exit 3: %v %q %v", ok, sum, err)
	}
	if _, _, err := Check(ctx, dir, "", time.Minute); err == nil {
		t.Fatal("no command and no tests found: want an error")
	}
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644)
	if got := DetectTests(dir); got != "go test ./..." {
		t.Fatalf("DetectTests = %q", got)
	}
	if _, _, err := Run(ctx, dir, "sleep 5", 50*time.Millisecond); err == nil {
		t.Fatal("want a timeout")
	}
}
