package checkcmd

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func TestRunTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh commands")
	}
	if _, _, err := Run(context.Background(), t.TempDir(), "sleep 5", 50*time.Millisecond); err == nil {
		t.Fatal("want a timeout")
	}
}
