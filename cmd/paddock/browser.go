package main

import (
	"log/slog"
	"os"

	"paddock/internal/browser"
	"paddock/internal/config"
)

func init() {
	register("mcp-browser", "the browser MCP server: Playwright MCP on Paddock's own browser (started by agentd)", func(cfg *config.Config, log *slog.Logger, args []string) {
		home := os.Getenv(browser.EnvHome)
		if home == "" {
			home = config.Home()
		}
		if err := browser.MCPMain(home); err != nil {
			fatal("%v", err)
		}
	})
}
