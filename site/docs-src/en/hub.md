# Hub and machines

Your network has one **Hub**: the machine that keeps the Agents, conversations, rules and the pool. The desktop app is a Hub by itself. Other **machines** run Agents for it; **devices** (phones, another laptop) pair with it to follow along and approve.

![Devices › Machines: the Hub and the machines that run Agents for it](/img/docs/devices-en.jpg)

## Add a machine over SSH {#ssh}

1. Open **Devices › Machines** and click **Add a machine** (or **＋ Add a machine over SSH** at the foot of the sidebar).
2. Pick a host from your SSH config, or type one.
3. The first time, check the host's fingerprint and click **Trust and add**. If the machine does not take your SSH key, enter its password once to install a key; the password is not saved.
4. Paddock connects, puts itself there and starts its agent service. It takes up to a minute the first time. Nothing has to be installed on that machine beforehand.

The machine then shows on the page and in the sidebar, and you can pick it when you start a team or send a worker. Its Agents use the Hub's pool: sign-ins and keys stay on the Hub, and the machine's model requests go back to the Hub through the link. If the link drops, those requests wait for it (up to 15 minutes) and Agents keep running.

## A machine's card {#card}

Each machine on **Devices › Machines** has a card in three lines: its name, tags and status; its system and how the Hub reaches it; what it does now (idle, or how many conversations run, and its CPU load). Under them, its agent programs are one row of marks; **Show details** unfolds their names and versions with the machine's address and its background service. A machine older than the Hub shows **Update available**.

Its actions (**Rename…**, **Set as Hub…**, **Terminal**, **Reconnect**, **Logs**, **Remove…**) are in one menu: the **⋯** at the top right, or a right click on the card. An offline machine shows **Reconnect** on the card itself. Errors say in plain words what happened and what to do; the original text is in the tooltip and the log.

## Invite a machine with a code {#invite}

For a machine the Hub cannot reach (behind a firewall, a cloud VM): **Add a machine › Invite it with a code**. Install Paddock there and run the command the page shows (`paddock node join …`). The machine then reaches the Hub by itself and runs Agents for it.

## A second computer {#second}

To work from another laptop with the same Agents: on that laptop choose **Join a network** when Paddock first opens, and paste the pairing link from the Hub's **Devices › Phones** (**Copy the link**). The laptop then shows the Hub's work. Its **Also run agents on this machine** switch lets the Hub run Agents on it too.

When an Agent on another machine starts a web server, a link to `localhost` in its conversation opens through the Hub on your computer.

## Make another machine the Hub {#set-hub}

On **Devices › Machines**, a machine's menu › **Set as Hub…**: Paddock puts itself on that machine over SSH (macOS, Linux or Windows), starts the services there, pairs this computer with it and offers **Switch to it now**. Nothing moves: conversations and subscriptions on the old Hub stay there. To switch back, use **Set as Hub** on this machine's card.

On Linux and macOS the services run until that machine restarts. On Windows, Paddock registers a per-user scheduled task named "Paddock Hub" that starts them at logon; no administrator rights or password needed.

## A Hub without a screen {#headless}

With the [command-line program](install#cli):

```
./paddock gateway &          # the model gateway (keep it running: nohup, tmux, a service)
./paddock agentd --detach    # the agent service, in the background
./paddock hub &              # serves paired devices (local network + encrypted relay)
./paddock pair --perm full   # prints a pairing link for the app
```

Paste the link into the app (**Join a network** when it first opens, or on the Devices page).

If the Hub stops, Agents on other machines that use its pool stop until it is back.
