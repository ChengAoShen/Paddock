// Command soak runs the client's soak test against a built app (see
// package paddock/app/soak, and app/soak/run.sh which builds it first).
//
//	go run ./soak/cmd/soak -app dist/darwin-arm64/Paddock.app -stream 30m -rate 4
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"paddock/app/soak"
)

func main() {
	var c soak.Config
	flag.StringVar(&c.App, "app", "", "the built Paddock.app (or its executable)")
	flag.StringVar(&c.Out, "out", "soak-out", "directory for samples.csv, summary.json and app.log")
	flag.IntVar(&c.Agents, "agents", 20, "agents streaming at once")
	flag.Float64Var(&c.Rate, "rate", 4, "events per second per agent (1 is the normal pace)")
	flag.DurationVar(&c.Stream, "stream", 0, "how long the agents stream (default 30m)")
	flag.DurationVar(&c.Idle, "idle", 0, "how long the app is left idle afterwards (default 5m)")
	flag.DurationVar(&c.Every, "every", 0, "sampling interval (default 1m)")
	flag.DurationVar(&c.Warmup, "warmup", 0, "left out of the slope (default min(10m, stream/3))")
	flag.Float64Var(&c.MaxFootprintMB, "max-mb", 0, "footprint budget, app and helpers (default 300)")
	flag.Float64Var(&c.MaxSlopeMBh, "max-slope", 0, "growth budget after warm-up, MB/h (default 10)")
	flag.Float64Var(&c.MaxIdleWriteKB, "max-idle-kb", 0, "disk writes allowed over the idle phase, KB (default 64)")
	flag.BoolVar(&c.NoNav, "nonav", false, "stay on one session: no going round the pages")
	flag.StringVar(&c.Park, "park", "", "stay on this page the whole stream and sample it there, e.g. /settings")
	flag.StringVar(&c.HeapDir, "heapdir", "", "write the app's Go heap profiles here")
	routes := flag.String("routes", "", "comma-separated pages to go round instead of the default set, e.g. /board,/sessions")
	flag.DurationVar(&c.NavEvery, "navevery", 0, "move to the next page this often (default: several times a sample)")
	report := flag.String("report", "", "instead of running, sum up the finished run in this directory again (-warmup, -max-slope apply)")
	canvas := flag.Int("canvas", 0, "instead of the soak, measure the board canvas with about this many agents")
	flag.Parse()
	if *routes != "" {
		c.Routes = strings.Split(*routes, ",")
	}
	if *report != "" {
		res, err := soak.Resummarize(*report, c)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Print(res.Report())
		return
	}
	if c.App == "" {
		log.Fatal("soak: -app is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *canvas > 0 {
		r, err := soak.MeasureCanvas(ctx, c, *canvas, log.Printf)
		if err != nil {
			log.Fatal(err)
		}
		b, _ := json.MarshalIndent(r, "", "  ")
		fmt.Println(string(b))
		return
	}
	res, err := soak.Run(ctx, c, log.Printf)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Print(res.Report())
	if len(res.Failures) > 0 {
		os.Exit(1)
	}
	if len(res.Inconclusive) > 0 {
		os.Exit(2)
	}
}
