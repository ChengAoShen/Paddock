//go:build darwin

package soak

/*
#include <libproc.h>
#include <sys/resource.h>
#include <stdlib.h>

// The process a helper (WebKit's WebContent, GPU and Networking
// processes, launched by launchd as XPC services) works for. Private, but
// what Activity Monitor uses to file them under their app.
extern int responsibility_get_pid_responsible_for_pid(pid_t);

static int usage(pid_t pid, struct rusage_info_v4 *ri) {
	return proc_pid_rusage(pid, RUSAGE_INFO_V4, (rusage_info_t *)ri);
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// Usage is a process's memory and disk counters (proc_pid_rusage).
type Usage struct {
	PID int
	// Footprint is the physical footprint, what Activity Monitor shows as
	// Memory; Resident is the RSS.
	Footprint, Resident uint64
	// DiskWritten is bytes written to storage; LogicalWrites includes
	// writes still in the cache.
	DiskWritten, LogicalWrites uint64
	Name                       string
}

// ReadUsage reads one process's counters.
func ReadUsage(pid int) (Usage, error) {
	var ri C.struct_rusage_info_v4
	if r := C.usage(C.pid_t(pid), &ri); r != 0 {
		return Usage{}, fmt.Errorf("proc_pid_rusage %d: %d", pid, r)
	}
	u := Usage{PID: pid, Footprint: uint64(ri.ri_phys_footprint), Resident: uint64(ri.ri_resident_size),
		DiskWritten: uint64(ri.ri_diskio_byteswritten), LogicalWrites: uint64(ri.ri_logical_writes)}
	var name [256]C.char
	C.proc_name(C.int(pid), unsafe.Pointer(&name[0]), C.uint32_t(len(name)))
	u.Name = C.GoString(&name[0])
	return u, nil
}

// Family is the app's process and the helpers working for it.
func Family(app int) []int {
	n := C.proc_listallpids(nil, 0)
	if n <= 0 {
		return []int{app}
	}
	pids := make([]C.int, n+64)
	n = C.proc_listallpids(unsafe.Pointer(&pids[0]), C.int(len(pids))*C.int(unsafe.Sizeof(pids[0])))
	out := []int{app}
	for _, p := range pids[:max(n, 0)] {
		if int(p) != app && p > 0 && int(C.responsibility_get_pid_responsible_for_pid(C.pid_t(p))) == app {
			out = append(out, int(p))
		}
	}
	return out
}
