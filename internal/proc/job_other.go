//go:build !windows

package proc

import "os"

// Job is a no-op on platforms without Windows job objects.
type Job struct{}

func TrackProcess(pid int) *Job { return nil }
func (j *Job) Close() error     { return nil }
func (j *Job) KillProcess(p *os.Process) {
	if p != nil {
		_ = p.Kill()
	}
}
