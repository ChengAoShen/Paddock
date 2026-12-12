package proc

import (
	"os"
	osexec "os/exec"
	"strconv"
	"sync"
	"syscall"
	"unsafe"
)

var (
	jobKernel         = syscall.NewLazyDLL("kernel32.dll")
	createJobObject   = jobKernel.NewProc("CreateJobObjectW")
	setJobInformation = jobKernel.NewProc("SetInformationJobObject")
	assignJobProcess  = jobKernel.NewProc("AssignProcessToJobObject")
)

// extendedJobLimits mirrors JOBOBJECT_EXTENDED_LIMIT_INFORMATION.
type extendedJobLimits struct {
	perProcessUserTime, perJobUserTime                         int64
	flags                                                      uint32
	minWorkingSet, maxWorkingSet                               uintptr
	activeProcessLimit                                         uint32
	affinity                                                   uintptr
	priorityClass, schedulingClass                             uint32
	_                                                          [8 - unsafe.Sizeof(uintptr(0))]byte // basic limits end on an 8-byte boundary
	ioCounters                                                 [6]uint64
	processMemory, jobMemory, peakProcessMemory, peakJobMemory uintptr
}

const (
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose      = 0x2000
	processSetQuota                   = 0x0100
	processTerminate                  = 0x0001
)

// Job owns a Windows process tree. Close is safe to call concurrently.
type Job struct {
	mu     sync.Mutex
	handle syscall.Handle
}

func NewJob() (*Job, error) {
	handle, _, err := createJobObject.Call(0, 0)
	if handle == 0 {
		return nil, err
	}
	j := &Job{handle: syscall.Handle(handle)}
	limits := extendedJobLimits{flags: jobObjectLimitKillOnJobClose}
	ok, _, err := setJobInformation.Call(handle, jobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits))
	if ok == 0 {
		_ = j.Close()
		return nil, err
	}
	return j, nil
}

// Attach enrolls a newly started process so its future children inherit the job.
func (j *Job) Attach(pid int) error {
	if pid <= 0 {
		return os.ErrInvalid
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.handle == 0 {
		return os.ErrClosed
	}
	process, err := syscall.OpenProcess(processSetQuota|processTerminate, false, uint32(pid))
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(process)
	ok, _, err := assignJobProcess.Call(uintptr(j.handle), uintptr(process))
	if ok == 0 {
		return err
	}
	return nil
}

// Close releases the job and terminates all processes in it.
func (j *Job) Close() error {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.handle == 0 {
		return nil
	}
	if err := syscall.CloseHandle(j.handle); err != nil {
		return err
	}
	j.handle = 0
	return nil
}

// TrackProcess enrolls a newly started process, falling back to KillTree
// on explicit stop when Windows does not allow assignment.
func TrackProcess(pid int) *Job {
	j, err := NewJob()
	if err == nil {
		if err := j.Attach(pid); err == nil {
			return j
		}
		_ = j.Close()
	}
	return nil
}

// KillProcess stops a tracked tree or falls back to the process ID.
func (j *Job) KillProcess(p *os.Process) {
	if j != nil && j.Close() == nil {
		return
	}
	if p == nil {
		return
	}
	if KillTree(p.Pid) != nil {
		_ = p.Kill()
	}
}

// KillTree terminates a Windows process and its descendants when no job
// handle is available.
func KillTree(pid int) error {
	if pid <= 0 {
		return os.ErrInvalid
	}
	return Hide(osexec.Command("taskkill.exe", "/T", "/F", "/PID", strconv.Itoa(pid))).Run()
}
