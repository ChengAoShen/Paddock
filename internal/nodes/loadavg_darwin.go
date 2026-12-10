package nodes

import (
	"encoding/binary"

	"golang.org/x/sys/unix"
)

// sysLoadAvg reads vm.loadavg in process (struct loadavg: three fixpt_t
// then the long fscale), instead of forking sysctl each time.
func sysLoadAvg() (float64, bool) {
	b, err := unix.SysctlRaw("vm.loadavg")
	if err != nil || len(b) < 24 {
		return 0, false
	}
	ld := binary.LittleEndian.Uint32(b[0:4])
	scale := binary.LittleEndian.Uint64(b[16:24])
	if scale == 0 {
		return 0, false
	}
	return float64(ld) / float64(scale), true
}
