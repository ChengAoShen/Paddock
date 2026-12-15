package main

import (
	"fmt"
	"log/slog"
	"os"

	"paddock/internal/config"
	"paddock/internal/native"
)

func init() {
	register(&command{name: "acp-native", usage: "paddock acp-native claude|codex: serve an agent's own protocol as ACP (agentd starts it)",
		run: func(cfg *config.Config, log *slog.Logger, args []string) {
			if len(args) == 0 {
				usageFail("paddock acp-native claude|codex")
			}
			if err := native.Main(args[0]); err != nil {
				fmt.Fprintln(os.Stderr, "paddock acp-native:", err)
				os.Exit(1)
			}
		}})
}
