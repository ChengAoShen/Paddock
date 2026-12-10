package nodes

import (
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// The in-process read agrees with sysctl's (the load moves, so loosely).
func TestSysLoadAvg(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin only")
	}
	v, ok := sysLoadAvg()
	if !ok {
		t.Fatal("vm.loadavg not read")
	}
	out, err := exec.Command("sysctl", "-n", "vm.loadavg").Output()
	if err != nil {
		t.Skip(err)
	}
	want, _ := strconv.ParseFloat(strings.Fields(strings.Trim(strings.TrimSpace(string(out)), "{} "))[0], 64)
	if d := v - want; d > 1+want/4 || d < -1-want/4 {
		t.Errorf("load %.2f, sysctl says %.2f", v, want)
	}
}

func BenchmarkLoadAvg(b *testing.B) {
	for range b.N {
		_ = readLoadAvg()
	}
}
