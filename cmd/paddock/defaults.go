package main

// paddock default                        list every agent's defaults
// paddock default AGENT                  show one agent's defaults
// paddock default AGENT MODEL [--mode M] [--effort E] [--direct] [--device D] [--no-wire]
// paddock default AGENT --clear          forget them

import (
	"fmt"
	"log/slog"

	"paddock/internal/agentcfg"
	"paddock/internal/config"
)

func init() {
	register("default", "default [AGENT [MODEL] [--mode M] [--effort E] [--direct] [--device D] [--no-wire] | AGENT --clear]", runDefault)
}

func runDefault(cfg *config.Config, _ *slog.Logger, args []string) {
	pos, flags := parseArgs(args, "mode", "effort", "device")
	e := agentcfg.System()
	d, err := agentcfg.LoadDefaults(e)
	if err != nil {
		fatal("defaults: %v", err)
	}
	if len(pos) == 0 {
		if len(d) == 0 {
			fmt.Println("No agent defaults yet: `paddock default claude opus` sets one.")
		}
		for _, id := range d.IDs() {
			printDefault(id, d[id])
		}
		return
	}
	a := agentArg(pos[0])
	if has(flags, "clear") {
		delete(d, a.ID)
		if err := d.Save(e); err != nil {
			fatal("%v", err)
		}
		fmt.Printf("%s has no defaults now.\n", a.Name)
		return
	}
	v := d[a.ID]
	changed := false
	if len(pos) > 1 {
		v.Model, changed = pos[1], true
	}
	for _, k := range []string{"mode", "effort", "device"} {
		if x, ok := flags[k]; ok {
			changed = true
			switch k {
			case "mode":
				v.Mode = x
			case "effort":
				v.Effort = x
			case "device":
				v.Device = x
			}
		}
	}
	if has(flags, "direct") {
		if a.ID != "claude" {
			fatal("--direct is only for Claude Code; every other agent goes through the gateway")
		}
		v.Direct, changed = true, true
	} else if len(pos) > 1 {
		v.Direct = false
	}
	if !changed {
		printDefault(a.ID, v)
		return
	}
	d[a.ID] = v
	if err := d.Save(e); err != nil {
		fatal("%v", err)
	}
	printDefault(a.ID, v)
	// Also point the agent's own config at the model, so running it outside
	// Paddock gives the same model; --no-wire keeps the default Paddock-only.
	if len(pos) > 1 && !has(flags, "no-wire") {
		t := agentcfg.Target{Model: v.Model, Gateway: !v.Direct, Base: gatewayBase(cfg), Key: gatewayKey}
		if t.Gateway {
			t.Info = agentcfg.FactsAt(t.Base, t.Model) // its window, told in the agent's config
			t.Pool = agentcfg.PoolAt(t.Base)
		}
		ch, err := agentcfg.Use(e, a, t, false)
		if err != nil {
			fmt.Printf("The default is saved, but %s's own config was left alone: %v\n", a.Name, err)
			return
		}
		if len(ch) > 0 {
			fmt.Printf("%s's own config now uses %s too; `paddock restore %s` undoes that.\n", a.Name, v.Model, a.ID)
		}
	}
}

func printDefault(id string, v agentcfg.Default) {
	name := id
	if a := agentcfg.Find(id); a != nil {
		name = a.Name
	}
	line := fmt.Sprintf("%-16s model=%s", name, orDash(v.Model))
	if v.Mode != "" {
		line += " mode=" + v.Mode
	}
	if v.Effort != "" {
		line += " effort=" + v.Effort
	}
	if v.Device != "" {
		line += " device=" + v.Device
	}
	if v.Direct {
		line += " direct"
	}
	fmt.Println(line)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
