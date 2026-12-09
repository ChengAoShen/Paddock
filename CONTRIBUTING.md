# Contributing

Thank you for helping. Bugs and ideas go to [Issues](https://github.com/ChengAoShen/Paddock/issues/new/choose); in the app, Settings › Diagnostics › Report a problem fills one in for you.

## Build

Go 1.27 or newer.

    go build ./...                 # the CLI, the Hub and its services
    cd app && go tool mygo dev     # the desktop app

The `paddock` binary started with no arguments runs a Hub on `~/.paddock` (or `PADDOCK_HOME`). If you already use Paddock on the same machine, give a development copy its own `PADDOCK_HOME` and ports, so it does not touch yours.

## Test

    go vet ./... && go test -short ./...
    cd app && go vet ./... && go test -short ./...

CI runs the same on every push and pull request. Tests use fake agents and fake upstreams: none needs an account.

## Where the code is

Five layers, each using only the ones before it: models and vendors, agent program adapters, Paddock's own features, the app's data layer (`app/client`), the interface (`app/nui`). [docs/CODE.md](docs/CODE.md) says which package is in which.

## Commits

One change per commit, message as `area: what changed (why)`, for example `gateway: every vendor's first usage read at start side by side (a slow one held back the others)`. Interface text has its Chinese next to it (`app/nui/zh_native_*.go`).
