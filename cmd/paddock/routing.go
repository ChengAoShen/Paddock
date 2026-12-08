package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"paddock/internal/config"
	"paddock/internal/gateway"
)

func init() {
	register("routing", "paddock routing export [FILE] | import FILE [--apply] [--map OLD=NEW]… | undo: the routing setup (groups, failover, account order, aliases; no accounts or keys) of the running gateway",
		func(cfg *config.Config, _ *slog.Logger, args []string) { routingCmd(gatewayBase(cfg), args, os.Stdout) })
}

// routingCmd exports or imports the running gateway's routing setup, by
// the same endpoints the app uses.
func routingCmd(base string, args []string, out io.Writer) {
	if len(args) == 0 {
		fatal("usage: paddock routing export [FILE] | import FILE [--apply] [--map OLD=NEW]… | undo")
	}
	c := &http.Client{Timeout: 10 * time.Second}
	switch args[0] {
	case "export":
		resp, err := c.Get(base + "/paddock/routing/export")
		if err != nil {
			fatal("the gateway is not answering at %s: %v", base, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			fatal("export: HTTP %d: %s", resp.StatusCode, b)
		}
		if len(args) > 1 {
			if err := os.WriteFile(args[1], b, 0o600); err != nil {
				fatal("%v", err)
			}
			fmt.Fprintln(out, "wrote", args[1])
			return
		}
		out.Write(b)
	case "import":
		if len(args) < 2 {
			fatal("usage: paddock routing import FILE [--apply] [--map OLD=NEW]…")
		}
		b, err := os.ReadFile(args[1])
		if err != nil {
			fatal("%v", err)
		}
		var f gateway.RoutingFile
		if err := json.Unmarshal(b, &f); err != nil {
			fatal("not a Paddock routing file: %v", err)
		}
		req := map[string]any{"file": f, "map": map[string]string{}}
		for i := 2; i < len(args); i++ {
			switch {
			case args[i] == "--apply":
				req["apply"] = true
			case args[i] == "--map" && i+1 < len(args):
				old, nw, _ := strings.Cut(args[i+1], "=")
				req["map"].(map[string]string)[old] = nw
				i++
			default:
				fatal("unknown argument %q", args[i])
			}
		}
		body, _ := json.Marshal(req)
		resp, err := c.Post(base+"/paddock/routing/import", "application/json", bytes.NewReader(body))
		if err != nil {
			fatal("the gateway is not answering at %s: %v", base, err)
		}
		defer resp.Body.Close()
		rb, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			fatal("import: %s", strings.TrimSpace(string(rb)))
		}
		var pv gateway.ImportPreview
		_ = json.Unmarshal(rb, &pv)
		printPreview(out, pv)
	case "undo":
		resp, err := c.Post(base+"/paddock/routing/undo", "application/json", nil)
		if err != nil {
			fatal("the gateway is not answering at %s: %v", base, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			fatal("undo: HTTP %d", resp.StatusCode)
		}
		fmt.Fprintln(out, "the routing setup is back as it was before the import")
	default:
		fatal("unknown routing command %q (export | import | undo)", args[0])
	}
}

func printPreview(out io.Writer, pv gateway.ImportPreview) {
	list := func(what string, ids []string) {
		if len(ids) > 0 {
			fmt.Fprintf(out, "%s: %s\n", what, strings.Join(ids, ", "))
		}
	}
	list("adds", pv.Added)
	list("replaces", pv.Replaced)
	list("drops, no model left", pv.Dropped)
	for _, m := range pv.Missing {
		fmt.Fprintf(out, "not in this pool: %s (in %s): --map %s=PROVIDER/MODEL, else skipped\n", m.Ref, strings.Join(m.Groups, ", "), m.Ref)
	}
	if pv.Failover != "" {
		fmt.Fprintln(out, "failover:", pv.Failover)
	}
	if pv.Applied {
		fmt.Fprintln(out, "applied; `paddock routing undo` puts it back")
	} else {
		fmt.Fprintln(out, "nothing changed yet: add --apply")
	}
}
