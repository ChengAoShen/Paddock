package agentd

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// fakeTUIEnv makes the test binary a stand-in for an agent's interface
// (or a shell) in a pseudo-terminal: it prints its arguments and the
// terminal's size, again when the size changes, echoes each input line
// as "got:<line>", and exits with code 3 on "exit".
const fakeTUIEnv = "PADDOCK_FAKE_TUI"

func fakeTUI() {
	var args []string
	for _, a := range os.Args[1:] {
		if !strings.HasPrefix(a, "-test.") {
			args = append(args, a)
		}
	}
	cols, rows := termSize()
	fmt.Printf("FAKETUI args=%s size=%dx%d\r\n", strings.Join(args, " "), cols, rows)
	watchSize(func(c, r int) { fmt.Printf("size=%dx%d\r\n", c, r) })
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "exit" {
			os.Exit(3)
		}
		fmt.Printf("got:%s\r\n", line)
	}
}
