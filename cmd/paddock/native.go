package main

import (
	"fmt"
	"log/slog"
	"os"

	"paddock/internal/config"
	"paddock/internal/native"
)

func init() {
	register("acp-native", "serve an agent's own protocol as ACP: acp-native claude|codex (started by agentd)", func(cfg *config.Config, log *slog.Logger, args []string) {
		if len(args) == 0 {
			fatal("usage: paddock acp-native claude|codex")
		}
		if err := native.Main(args[0]); err != nil {
			fmt.Fprintln(os.Stderr, "paddock acp-native:", err)
			os.Exit(1)
		}
	})
}
