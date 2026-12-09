# Install

The Download button on [paddock.ing](https://paddock.ing) picks the right file for your device. Every file is also on [GitHub Releases](https://github.com/ChengAoShen/Paddock/releases/latest). The desktop app is all you need: it runs its own services in the background.

## macOS {#macos}

1. Download the `.dmg`: Apple silicon or Intel.
2. Open it and drag Paddock to Applications.

Or from a terminal (it checks the download's signature and puts Paddock in /Applications, or in ~/Applications when it cannot write there):

```
curl -fsSL https://dl.paddock.ing/latest/install.sh | sh
```

## Windows {#windows}

- The installer, `paddock-setup-…-amd64.exe` (or `arm64`), or
- the portable `.zip`: unzip it and run `Paddock.exe`. Nothing to install.

Or in PowerShell:

```
irm https://dl.paddock.ing/latest/install.ps1 | iex
```

## Linux {#linux}

The `.deb` or `.rpm` for x64. ARM builds and a `.tar.gz` are on the release page. Or from a terminal, without root (the app goes in your home folder, with an entry in the applications menu):

```
curl -fsSL https://dl.paddock.ing/latest/install.sh | sh
```

## Phone {#phone}

- **Android**: the `.apk` from the download menu or the release page.
- **iOS**: a public beta on [TestFlight](https://testflight.apple.com/join/GeKbFY2k); the App Store is coming.

The phone app does not run agents. It pairs with your computer: see [Phone](phone).

## Command line only {#cli}

For a server without a screen there is a single `paddock` program (macOS, Linux and Windows, x64 and Arm64):

```
curl -fLo paddock https://dl.paddock.ing/latest/paddock-cli-linux-amd64
chmod +x paddock
```

Swap `linux-amd64` for `linux-arm64`, `darwin-arm64`, `darwin-amd64`, `windows-amd64.exe` or `windows-arm64.exe`. How to run it as a Hub: [Hub and machines](hub#headless). The commands: [Command line](cli).

## Updates {#updates}

The desktop app updates itself and checks every download's signature. **Check for Updates** is in the app menu (in **Help** on Windows and Linux). The command-line program updates with `paddock update`.

## From source {#source}

With Go 1.27 or later: `cd app && go tool mygo dev` in a clone of the [repository](https://github.com/ChengAoShen/Paddock).
