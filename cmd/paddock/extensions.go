package main

// paddock extensions: the Extensions catalog, through the running Hub's
// API (/v1/catalog, internal/library/catalogapi.go).

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"

	"paddock/internal/config"
	"paddock/internal/library"
)

const extensionsUsage = `paddock extensions: the Extensions catalog: skills and servers to install

Usage:
  paddock extensions [list] [--installed] [--json]   the catalog, what is installed marked
  paddock extensions search WORDS… [--json]
  paddock extensions install ID [--skill A,B] [--secret K=V]… [--param K=V]…
  paddock extensions update ID                       what changes, then the update
  paddock extensions remove ID
  paddock extensions source [URL|default]            the catalog's address (self-hosting)

They need the Hub's agent service (paddock hub start).`

func init() {
	register(&command{name: "extensions", group: groupSetup, usage: extensionsUsage,
		summary: "the Extensions catalog: skills and servers to install", run: runExtensions})
}

func runExtensions(_ *config.Config, _ *slog.Logger, args []string) {
	secrets, args := takeRepeated(args, "secret")
	params, args := takeRepeated(args, "param")
	pos, flags := parseArgs(args, []string{"skill"}, "installed", "json")
	cmd := "list"
	if len(pos) > 0 {
		cmd, pos = pos[0], pos[1:]
	}
	base := agentdBase() + "/v1/catalog"
	switch cmd {
	case "list", "ls", "search":
		var s library.Served
		apiDo("GET", base, nil, &s)
		if s.Catalog == nil {
			s.Catalog = &library.Catalog{}
		}
		words := strings.ToLower(strings.Join(pos, " "))
		_, installedOnly := flags["installed"]
		type row struct {
			library.CatalogItem
			Installed string `json:"installed,omitempty"`
		}
		rows := []row{}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		for _, it := range s.Catalog.Items {
			inst := s.Installed[it.ID]
			hay := strings.ToLower(it.ID + " " + it.Name + " " + it.Summary.En + " " + it.Summary.Zh)
			if installedOnly && inst == "" || words != "" && !strings.Contains(hay, words) {
				continue
			}
			rows = append(rows, row{it, inst})
			if has(flags, "json") {
				continue
			}
			mark := ""
			switch {
			case inst != "" && inst != "installed" && inst != it.Install.Commit:
				mark = "update"
			case inst != "":
				mark = "installed"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", it.ID, it.Name, mark, clip(it.Summary.En, 70))
		}
		if has(flags, "json") {
			printJSON(rows)
			return
		}
		w.Flush()
		if s.Offline {
			fmt.Printf("offline: the catalog kept on %s\n", s.Fetched.Local().Format("2006-01-02 15:04"))
		}
	case "install", "update":
		if len(pos) != 1 {
			usageFail("paddock extensions %s ID", cmd)
		}
		id := pos[0]
		if cmd == "update" {
			var p library.CatalogPlan
			apiDo("GET", base+"/plan?id="+url.QueryEscape(id), nil, &p)
			if p.Was != "" {
				fmt.Printf("  %s\n→ %s\n", p.Was, p.Now)
			}
			for _, c := range p.Changes {
				for _, f := range c.Added {
					fmt.Printf("  + %s/%s\n", c.Skill, f)
				}
				for _, f := range c.Removed {
					fmt.Printf("  − %s/%s\n", c.Skill, f)
				}
				for _, f := range c.Changed {
					fmt.Printf("  ~ %s/%s\n", c.Skill, f)
				}
			}
		}
		o := library.CatalogOptions{Secrets: pairs(secrets), Params: pairs(params)}
		if s := flags["skill"]; s != "" {
			o.Skills = splitList(s)
		}
		var p library.Plan
		apiDo("POST", base+"/install", map[string]any{"id": id, "skills": o.Skills, "secrets": o.Secrets, "params": o.Params}, &p)
		printPlan(&p)
	case "remove", "rm", "delete":
		if len(pos) != 1 {
			usageFail("paddock extensions remove ID")
		}
		apiDo("POST", base+"/remove", map[string]string{"id": pos[0]}, nil)
		fmt.Println("removed", pos[0])
	case "source":
		var out struct {
			URL string `json:"url"`
		}
		if len(pos) == 0 {
			apiDo("GET", base+"/source", nil, &out)
		} else {
			u := pos[0]
			if u == "default" {
				u = ""
			}
			apiDo("PUT", base+"/source", map[string]string{"url": u}, &out)
		}
		fmt.Println(out.URL)
	default:
		unknownSub("extensions", cmd)
	}
}

// pairs reads K=V values.
func pairs(vals []string) map[string]string {
	if len(vals) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, v := range vals {
		k, val, ok := strings.Cut(v, "=")
		if !ok {
			fatal("%q: want NAME=value", v)
		}
		out[strings.TrimSpace(k)] = val
	}
	return out
}
