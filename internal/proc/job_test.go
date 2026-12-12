//go:build windows

package proc

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestJobClosesProcessTree(t *testing.T) {
	switch os.Getenv("PADDOCK_TEST_JOB_PROCESS") {
	case "leaf":
		time.Sleep(time.Minute)
		return
	case "parent":
		// Wait until the test enrolls the parent before spawning a child.
		if _, err := bufio.NewReader(os.Stdin).ReadByte(); err != nil {
			t.Fatal(err)
		}
		child := Hide(exec.Command(os.Args[0], "-test.run=^TestJobClosesProcessTree$"))
		child.Env = append(os.Environ(), "PADDOCK_TEST_JOB_PROCESS=leaf")
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		fmt.Println(child.Process.Pid)
		if err := child.Wait(); err != nil {
			t.Fatal(err)
		}
		return
	}

	job, err := NewJob()
	if err != nil {
		t.Fatal(err)
	}
	defer job.Close()
	parent := Hide(exec.Command(os.Args[0], "-test.run=^TestJobClosesProcessTree$"))
	parent.Env = append(os.Environ(), "PADDOCK_TEST_JOB_PROCESS=parent")
	parent.Stderr = os.Stderr
	stdin, err := parent.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	stdout, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = parent.Process.Kill()
		_ = parent.Wait()
	}()
	if err := job.Attach(parent.Process.Pid); err != nil {
		t.Fatal(err)
	}
	if _, err := stdin.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() {
		t.Fatalf("parent did not report its child PID: %v", scanner.Err())
	}
	pid, err := strconv.Atoi(scanner.Text())
	if err != nil {
		t.Fatal(err)
	}
	const synchronize = 0x00100000
	child, err := syscall.OpenProcess(synchronize|processTerminate, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(child)
	defer syscall.TerminateProcess(child, 1)
	if err := job.Close(); err != nil {
		t.Fatal(err)
	}
	if status, err := syscall.WaitForSingleObject(child, 5000); err != nil || status != syscall.WAIT_OBJECT_0 {
		t.Fatalf("grandchild did not exit after closing the job: status %d, error %v", status, err)
	}
	if err := job.Close(); err != nil {
		t.Fatalf("closing the job again: %v", err)
	}
}
