# A machine as the Hub

The Hub is the one machine that keeps the agents, conversations and subscriptions. The desktop app is a Hub by itself; this page is for a server without a screen, and for making another machine the Hub from the app.

**A headless server as the Hub**, with the latest CLI from `https://dl.paddock.ing/latest/paddock-cli-<os>-<arch>` (`linux-amd64`, `linux-arm64`, `darwin-arm64`, `darwin-amd64`, `windows-amd64.exe`, `windows-arm64.exe`; Paddock's download mirror, the same files as [GitHub Releases](https://github.com/ChengAoShen/Paddock/releases/latest), where they are `paddock-cli-<version>-<os>-<arch>`, listed in `SHA256SUMS`):

```sh
curl -fLo paddock https://dl.paddock.ing/latest/paddock-cli-linux-amd64
chmod +x paddock
./paddock hub start &        # the whole Hub in one process (keep it running: nohup, tmux, a service)
./paddock devices pair --perm full   # prints a pairing link: paste it in the app's onboarding (Join a network) or Devices › Join
```

`paddock hub start` runs what the desktop app runs, from the same code (`internal/localhost`): the model gateway (:3535), the agent service with teams, rules and the planner (:3536), the Hub for paired devices (:3537, local network and encrypted relay), and the port where machines dial in as nodes (:3538, `--nodes-listen off` turns it off). A service that already runs on this machine is used as it is.

The three services still run one by one: `./paddock hub start --only gateway &`, `./paddock hub start --only agents --detach`, `./paddock hub start --only devices &` (the old names `gateway`, `agentd` and `hub` work too). Each one alone fails if its port is taken. `hub start --only agents` takes dial-in nodes on :3538 too (only when it serves on its default address). `hub start` refuses to start when the app or another Hub already runs on this data folder, unless you add `--force`; `paddock hub status` says who runs it and `paddock hub stop` stops it.

Or let the app do it: **Devices**, a machine's menu › **Set as Hub…** (or the button in **Add a machine**) puts Paddock on that machine over SSH (the CLI for that machine is downloaded from this version's release, checked against its `SHA256SUMS`, and kept in the Hub's `bin/` for the next machine; the app does not carry a copy), starts the Hub there (one `paddock hub start`; a CLI older than 0.0.22 gets the three services), pairs this machine with it and offers **Switch to it now**. On Linux and macOS the services run until that machine restarts (start them again as above). Nothing moves: conversations and subscriptions on the old Hub stay there. To switch back, **Settings › Data › Source › This machine**, or this machine's card on the Devices page › **Set as Hub**.

**A Windows machine as the Hub** (x64 or Arm64, with OpenSSH Server on; cmd.exe or PowerShell as its SSH shell) works the same way from the app. Paddock puts `paddock-<version>.exe` in `%USERPROFILE%\.paddock-node\bin`, writes a small launcher there (`hub-start.ps1`) and registers a per-user Scheduled Task named **Paddock Hub** (at logon, limited rights, no time limit; no administrator and no password needed) that starts `paddock hub start` hidden and starts it again if it exits. Windows OpenSSH ends everything a session started when it closes, which is why a task and not the session starts them. Limits and notes:

- The task runs while that user is logged on to Windows (at logon it starts again); it does not run while they are logged off or before they log on.
- The Hub accepts devices on the local network, which Windows Firewall blocks until allowed. If the SSH user is an administrator, Paddock adds a rule ("Paddock Hub", private and domain networks); otherwise it says so and you allow Paddock in Windows Security > Firewall > Allow an app, or devices use the relay.
- Logs are in `%USERPROFILE%\.paddock-node` (`hub-hub.err.log` and `hub-hub.log`; with a CLI older than 0.0.22 also `hub-gateway.*` and `hub-agentd.*`).
- Running it again on the same machine stops the services and the task, updates the exe, makes the task again and gives a fresh pairing link.
- To remove it, in cmd.exe or PowerShell on that machine: `schtasks /End /TN "Paddock Hub"`, `schtasks /Delete /TN "Paddock Hub" /F`, and (as an administrator, if the firewall rule was added) `netsh advfirewall firewall delete rule name="Paddock Hub"`; then delete `%USERPROFILE%\.paddock-node` if you like.
