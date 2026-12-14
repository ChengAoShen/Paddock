# Network proxy

Paddock reaches the internet through one setting: **Settings › Network & privacy › Network proxy**.

| Choice | What happens |
|---|---|
| Follow the system | The default: the system's proxy, or none (PAC files are not supported) |
| None | Direct connections |
| Custom | Your own `http://`, `https://` or `socks5://` address, with a list of addresses that skip it |

**Test the connection** checks it and says how long a request took, or why it failed.

## What uses it {#scope}

- Paddock's own requests to the vendors, and its updates.
- The agent programs Paddock starts: they get the matching proxy variables, with the gateway's address in `NO_PROXY`.
- Never this machine or the local network, and never Paddock's own links (Hub, machines, devices, SSH).

**Claude Code does not support SOCKS proxies**: give it an `http://` address if you use Claude.

The setting is this machine's. The Hub's proxy, which the pool's requests use, is set on the Hub.
