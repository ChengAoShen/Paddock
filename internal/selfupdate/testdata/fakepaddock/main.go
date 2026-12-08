// Command fakepaddock stands in for the paddock CLI in selfupdate's tests:
//
//	fakepaddock version               paddock <version>
//	fakepaddock svc <name> <port>     a service: listens, records itself, runs until stopped
//	fakepaddock update --finish       the update's helper, as paddock's
//
// Built with -X main.version=… and, for a release that does not start,
// -X main.broken=1.
package main

import (
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"paddock/internal/selfupdate"
)

var (
	version = "dev"
	broken  = ""
)

func main() {
	if len(os.Args) < 2 {
		os.Exit(2)
	}
	switch os.Args[1] {
	case "version":
		fmt.Println("paddock", version)
	case "update":
		if err := selfupdate.Finish(os.Getenv(selfupdate.EnvFinish), nil); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "svc":
		if broken != "" {
			fmt.Fprintln(os.Stderr, "broken release")
			os.Exit(3)
		}
		port, _ := strconv.Atoi(os.Args[3])
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
		if err := selfupdate.RecordService(os.Getenv("PADDOCK_HOME"), os.Args[2], port, version); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, os.Interrupt)
		<-sig
	default:
		os.Exit(2)
	}
}
