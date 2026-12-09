# Code

Two Go modules: `paddock` at the root (the services, `cmd/paddock`, `internal/*`) and `paddock/app` in `app/` (the desktop and phone app on the MyGo toolkit). The relay is a Cloudflare Worker in `relay/`; the website and download mirror are in `deploy/` and `site/`.

## The five layers

A layer may use the layers before it, never the ones after.

| # | Layer | Packages |
|---|---|---|
| 1 | Models and vendors | `internal/modelinfo`, `providers`, `pool`, `gateway`, `claudebridge`, `codexcat`, `netproxy` |
| 2 | Agent program adapters | `internal/agentcfg`, `acp`, `native/*`, `agentd` (launch, wiring), `mcpbus`, `library`, `browser` |
| 3 | Paddock's own features | `internal/team` (teams, hand-off, goal's team side, review, reclaim, secretary), `workflow` (rules), `store` |
| 4 | The app's data layer | `app/client` |
| 5 | The interface | `app/nui/**`, `app/*.go` |

- The interface reads data only through `app/client`.
- Nothing about one program's format belongs in a layer that is not its adapter.
- Model facts live in one place: `internal/modelinfo`. It imports no program and no gateway.

Support packages under these layers know no feature: `config`, `translate` (the three request formats), `pricing`, `masking`, `worktree`, `checkcmd`, `shellenv`, `subagent`, and the device link (`mux`, `secure`, `relay`, `pairing`, `remote`). `nodes`, `hubserve`, `signin`, `poolshare`, `selfupdate` and `localhost` put the layers together into running services; `cmd/paddock` is the CLI over all of it.

## Where each program lives

- **Catalog and wiring**: one file per program in `internal/agentcfg`, named by its id (`claude.go`, `codex.go`, `kimi.go`, `opencode.go`…): how to find and install it, where its config is, how it speaks ACP, how its config is pointed at the gateway, what it alone is told, and its capability record (`Can`). `catalog.go` holds the types and the list; `wirings.go` the table of wirings and what they share. See [AGENTS.md](AGENTS.md).
- **Paddock's own drivers** of a program's protocol, served as ACP: `internal/native/claude` (Claude Code's stream-json) and `internal/native/codex` (Codex's app-server).
- **Codex's model catalog**: `internal/codexcat`. **Claude subscriptions**: `internal/claudebridge` (drives Claude Code) and `internal/providers/claude*.go`.
- **Vendors**: one file per subscription vendor in `internal/providers` (`claude.go`, `codex.go`, `copilot.go`, `google.go`, `grok.go`), presets for API keys in `presets.go`.

## Knowingly not separated yet

- **Program-specific spots in the gateway** (`internal/gateway`): the Claude sign-in passthrough (`passthrough.go`) and run-mode status (`claude_mode.go`); Codex's web search route (`search.go`) and its error words for "out of allowance" (`allowance.go`: `usage_limit_reached`, `x-codex-promo-message`); Gemini CLI's endpoint (`gemini.go`); the agents' own session headers (`request.go`) and housekeeping prompts and added blocks the difficulty score skips (`difficulty.go`).
- **Shared tables in agentcfg** that name programs: `settings.go` (`TakesPoolModels` and per-program settings), `route.go` (how a Claude Code or Codex session is held to the pool or to its own sign-in), `wirings.go`.
- **Per-program tables in the interface**: `app/nui/pages/newtask/members.go` (modes and efforts by program), `mcpbus.OwnWeb` (which programs search the web themselves).
- **Page-level globals** that hold state across frames instead of on the page or the App: `pages/board/timeline.go` (`tlFold`), `board/secretary.go` (`secState`), `board/toolbar.go` (`layoutOpen`), `board/prefs.go` (`prefsOf`), `board/approvals/approvals.go` (`leaving`, `cards`, `queueSel`, `phoneAll`), `board/graph` (`last`, `widths`), `newtask/newtask.go` (`presetSeq`).
- **The interface imports a few services directly**: `app/nui/versions.go` (`relver`), `pages/settings/network.go` (`netproxy`), `pages/newtask/advisor.go` (`agentcfg`), `pages/browser/browser.go` (`browser`, `config`). `app/*.go` hosts the Hub and imports the services by design.

## Tests

    go vet ./... && go test -short ./...                  # the services
    cd app && go vet ./... && go test -short ./...         # the app

CI (`.github/workflows/ci.yml`) runs exactly these on macOS for every push and pull request. Nightly (and by hand) it runs the full suite on Linux without the app's layout tests, the website demo's build and the relay's tests. `release.yml` runs no tests: look at CI before tagging.

The app's tests drive the real pages in MyGo's tester on sample data. **Picture tests** save PNGs to look at:

    cd app && NUI_SHOTS=<dir> go test ./nui -run TestPageShots   # every desktop page, zh at 1440 and 1000, en at 1440
    NUI_SHOTS_ONLY=<page> …                                     # one page

Other picture tests use the same variable (`TestTreeShots`, `TestConvOrgShots`, and per page under `app/nui/pages/*`); they skip when it is not set. Layout tests are written against macOS fonts.

## The development environment

The dev machine may also be someone's live Hub: an installed Paddock with its data in `~/.config/paddock` and ports 3535 (gateway), 3536 (agentd), 3537 (devices). Development never touches them:

- **Every development run has its own `PADDOCK_HOME` and its own ports.** A built `paddock` run without `PADDOCK_HOME` starts a gateway on the installed app's data and port: never do that.
- A dev script outside git (`release/scripts/dev.sh`) builds a checkout and starts its gateway and agentd on a data folder and three ports of their own (default `~/.config/paddock-dev`, 4535-4537; `PADDOCK_DEV_HOME`, `PADDOCK_DEV_PORT` and `PADDOCK_DEV_ROOT` for a second copy or a worktree), refuses the installed app's folder, and runs the desktop app on them (`PADDOCK_AGENTD` makes the app start no services of its own) or on the sample workspace.
- The dev gateway finds the same agent sign-ins as the installed one (they live in `~/.codex`, the keychain…): a real run spends real allowance. Prefer tests and fake upstreams.
- Toward the live Hub, read-only `GET`s for diagnosis only.
