# Library

**Library** keeps instructions, skills and MCP servers in one place and writes them into every agent program's own files, so you set them up once for all of them.

## What goes where {#where}

- **Instructions** go in a marked part of each program's instruction file (`CLAUDE.md`, `AGENTS.md`, `QWEN.md`…).
- **MCP servers** go in each program's MCP settings, in that program's format. `${VAR}` references are written the way that program reads them.
- **Skills** are linked into each program's skills folder (on Windows, a marked copy).

## Adding things {#add}

**Import** reads MCP servers and skills from where you already have them: the programs' own settings on the Hub, a file, a pasted config, a URL, a folder, a zip or a git repository. Before an MCP server that runs as a local command is saved, Paddock starts it once and lists its tools, so a server that does not start shows up at once. Secrets in a config can become `${VAR}` references (**Move secrets to variables**); set those in each program's environment.

## Syncing {#sync}

- The library syncs by itself when you add, change or remove an item, and when a new program is installed. **Sync now** does it at once.
- Paddock changes and removes only what it wrote itself. A server or skill of the same name that a program already had stays as it is, and the page says so.
- Before every sync, each program file it will change is copied to `backups/library/<time>/` in Paddock's data folder, with a list of what changed. The last 20 are kept.
- Each server and skill says which programs it reached, and why not the others (the program keeps its own by that name, the program has no place for it, not synced yet).

Keys in a server's environment and headers are shown masked; `${VAR}` references are shown as they are.

From the command line: `paddock library` (see [Command line](cli#setup)).
